import Foundation
import UIKit
import Combine

enum ConnectionState: Equatable {
    case disconnected
    case connecting
    case connected
    case error(String)
}

@MainActor
final class RemoteClient: ObservableObject {
    @Published var state: ConnectionState = .disconnected
    @Published var activeBaseURL: String = ""
    @Published var routeBadge: String = ""
    @Published var latencyMs: Int?
    @Published var deviceName: String = ""
    @Published var monitors: [MonitorInfo] = []
    @Published var selectedMonitor: Int = 0
    @Published var streamPreset: StreamPreset = .balanced
    @Published var screenImage: UIImage?
    @Published var screenSize: CGSize = .zero
    @Published var stats: SystemStats?
    @Published var shortcuts: [ShortcutItem] = []

    @Published var sensitivity: Double = UserDefaults.standard.object(forKey: "pcremote.sens") as? Double ?? 1.65 {
        didSet { UserDefaults.standard.set(sensitivity, forKey: "pcremote.sens") }
    }
    @Published var scrollSpeed: Double = UserDefaults.standard.object(forKey: "pcremote.scroll") as? Double ?? 1.0 {
        didSet { UserDefaults.standard.set(scrollSpeed, forKey: "pcremote.scroll") }
    }
    @Published var naturalScroll: Bool = UserDefaults.standard.object(forKey: "pcremote.natscroll") as? Bool ?? true {
        didSet { UserDefaults.standard.set(naturalScroll, forKey: "pcremote.natscroll") }
    }

    private var profile: ServerProfile?
    private var wsTask: URLSessionWebSocketTask?
    private var wsSession: URLSession?
    private var reconnectTask: Task<Void, Never>?
    private var pingTimer: Timer?
    private var connectAttempt: Int = 0
    private var shouldStayConnected = false
    private var streamActive = false

    private var pendingDX: Double = 0
    private var pendingDY: Double = 0
    private var moveScheduled = false

    private let decodeQueue = DispatchQueue(label: "pcremote.frame.decode", qos: .userInteractive)
    private var lastFrameID: UInt32 = 0

    private let httpSession: URLSession = {
        let cfg = URLSessionConfiguration.default
        cfg.timeoutIntervalForRequest = 12
        cfg.timeoutIntervalForResource = 300
        return URLSession(configuration: cfg)
    }()

    func connect(to profile: ServerProfile) {
        self.profile = profile
        self.shouldStayConnected = true
        self.connectAttempt = 0
        disconnectSocketOnly()
        reconnectTask?.cancel()
        reconnectTask = Task {
            await performConnect(profile: profile)
        }
    }

    func disconnect() {
        shouldStayConnected = false
        reconnectTask?.cancel()
        reconnectTask = nil
        disconnectSocketOnly()
        state = .disconnected
        routeBadge = ""
        latencyMs = nil
    }

    private func disconnectSocketOnly() {
        pingTimer?.invalidate()
        pingTimer = nil
        if let task = wsTask {
            task.cancel(with: .goingAway, reason: nil)
            wsTask = nil
        }
        wsSession?.invalidateAndCancel()
        wsSession = nil
        pendingDX = 0
        pendingDY = 0
        moveScheduled = false
    }

    private func scheduleReconnect() {
        guard shouldStayConnected, let prof = profile else { return }
        reconnectTask?.cancel()
        let delay = min(6.0, pow(1.6, Double(min(connectAttempt, 5))) * 0.5)
        connectAttempt += 1
        reconnectTask = Task {
            try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000))
            guard !Task.isCancelled, shouldStayConnected else { return }
            await performConnect(profile: prof)
        }
    }

    private func performConnect(profile: ServerProfile) async {
        state = .connecting
        let chosen = await resolveBestEndpoint(for: profile)
        guard !Task.isCancelled, shouldStayConnected else { return }
        guard let target = chosen else {
            state = .error("Brak adresu serwera")
            return
        }
        activeBaseURL = target.baseURL
        routeBadge = target.badge

        guard let wsURL = makeWebSocketURL(from: target.baseURL) else {
            state = .error("Nieprawidłowy adres URL")
            return
        }

        var req = URLRequest(url: wsURL)
        req.setValue("Bearer \(profile.token)", forHTTPHeaderField: "Authorization")
        req.timeoutInterval = 10

        let session = URLSession(configuration: .default)
        let task = session.webSocketTask(with: req)
        self.wsSession = session
        self.wsTask = task
        task.resume()

        state = .connected
        connectAttempt = 0
        receiveNext(task: task)
        startPingLoop()

        if streamActive {
            sendStreamConfig(on: true)
        }
        Task {
            await loadShortcuts()
        }
    }

    private func resolveBestEndpoint(for profile: ServerProfile) async -> (baseURL: String, badge: String)? {
        let lan = profile.cleanLANURL
        let net = profile.cleanInternetURL
        if profile.preferMode == "lan", !lan.isEmpty {
            return (lan, "LAN")
        }
        if profile.preferMode == "internet", !net.isEmpty {
            return (net, "NET")
        }
        if !lan.isEmpty {
            if await probeHealth(baseURL: lan) {
                return (lan, "LAN")
            }
        }
        if !net.isEmpty {
            return (net, "NET")
        }
        if !lan.isEmpty {
            return (lan, "LAN")
        }
        return nil
    }

    private func probeHealth(baseURL: String) async -> Bool {
        guard let url = URL(string: baseURL + "/health") else { return false }
        var req = URLRequest(url: url)
        req.timeoutInterval = 1.2
        do {
            let (data, resp) = try await httpSession.data(for: req)
            guard let http = resp as? HTTPURLResponse, http.statusCode == 200 else { return false }
            let text = String(data: data, encoding: .utf8) ?? ""
            return text.contains("pcremote")
        } catch {
            return false
        }
    }

    private func makeWebSocketURL(from base: String) -> URL? {
        guard var comps = URLComponents(string: base) else { return nil }
        if comps.scheme == "https" {
            comps.scheme = "wss"
        } else if comps.scheme == "http" {
            comps.scheme = "ws"
        } else if comps.scheme != "wss" && comps.scheme != "ws" {
            return nil
        }
        comps.path = (comps.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))) + "/ws"
        if !comps.path.hasPrefix("/") {
            comps.path = "/" + comps.path
        }
        return comps.url
    }

    private func startPingLoop() {
        pingTimer?.invalidate()
        pingTimer = Timer.scheduledTimer(withTimeInterval: 4.0, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.sendPing()
            }
        }
        sendPing()
    }

    private func sendPing() {
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        sendJSON(["t": "ping", "ts": now])
    }

    private func receiveNext(task: URLSessionWebSocketTask) {
        task.receive { [weak self] result in
            guard let self = self else { return }
            switch result {
            case .failure(let err):
                Task { @MainActor in
                    guard self.wsTask === task else { return }
                    self.disconnectSocketOnly()
                    self.state = .error(err.localizedDescription)
                    self.scheduleReconnect()
                }
            case .success(let message):
                Task { @MainActor in
                    guard self.wsTask === task else { return }
                    switch message {
                    case .string(let text):
                        self.handleTextMessage(text)
                    case .data(let data):
                        self.handleBinaryFrame(data)
                    @unknown default:
                        break
                    }
                    self.receiveNext(task: task)
                }
            }
        }
    }

    private func handleTextMessage(_ text: String) {
        guard let data = text.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let type = obj["t"] as? String else { return }
        switch type {
        case "pong":
            if let ts = obj["ts"] as? Int64 {
                let now = Int64(Date().timeIntervalSince1970 * 1000)
                latencyMs = max(0, Int(now - ts))
            } else if let ts = obj["ts"] as? Double {
                let now = Date().timeIntervalSince1970 * 1000
                latencyMs = max(0, Int(now - ts))
            }
        case "hello":
            if let name = obj["name"] as? String {
                deviceName = name
            }
            if let monObj = obj["monitors"],
               let monData = try? JSONSerialization.data(withJSONObject: monObj),
               let decoded = try? JSONDecoder().decode([MonitorInfo].self, from: monData) {
                monitors = decoded
                if selectedMonitor >= monitors.count && selectedMonitor != -1 {
                    selectedMonitor = 0
                }
            }
            if let stObj = obj["stats"],
               let stData = try? JSONSerialization.data(withJSONObject: stObj),
               let decoded = try? JSONDecoder().decode(SystemStats.self, from: stData) {
                stats = decoded
            }
        default:
            break
        }
    }

    private func handleBinaryFrame(_ data: Data) {
        guard data.count > 12 else { return }
        let header = [UInt8](data.prefix(12))
        let frameID = (UInt32(header[0]) << 24) | (UInt32(header[1]) << 16) | (UInt32(header[2]) << 8) | UInt32(header[3])
        let w = Int((UInt16(header[4]) << 8) | UInt16(header[5]))
        let h = Int((UInt16(header[6]) << 8) | UInt16(header[7]))
        let jpeg = data.subdata(in: 12..<data.count)
        lastFrameID = frameID

        decodeQueue.async { [weak self] in
            let image = UIImage(data: jpeg)
            Task { @MainActor in
                guard let self = self else { return }
                if let img = image {
                    self.screenImage = img
                    if w > 0 && h > 0 {
                        self.screenSize = CGSize(width: w, height: h)
                    } else {
                        self.screenSize = img.size
                    }
                }
                self.sendJSON(["t": "ack", "id": frameID])
            }
        }
    }

    func sendJSON(_ dict: [String: Any]) {
        guard let task = wsTask,
              let data = try? JSONSerialization.data(withJSONObject: dict),
              let str = String(data: data, encoding: .utf8) else { return }
        task.send(.string(str)) { _ in }
    }

    func queueMouseMove(dx: Double, dy: Double) {
        pendingDX += dx
        pendingDY += dy
        if !moveScheduled {
            moveScheduled = true
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.012) { [weak self] in
                self?.flushMouseMove()
            }
        }
    }

    private func flushMouseMove() {
        moveScheduled = false
        let dx = pendingDX
        let dy = pendingDY
        pendingDX = 0
        pendingDY = 0
        guard abs(dx) >= 0.4 || abs(dy) >= 0.4 else { return }
        sendJSON(["t": "mm", "dx": dx, "dy": dy])
    }

    func sendMouseAbsolute(nx: Double, ny: Double) {
        let cx = max(0, min(1, nx))
        let cy = max(0, min(1, ny))
        sendJSON(["t": "ma", "nx": cx, "ny": cy, "m": selectedMonitor])
    }

    func sendMouseButton(_ button: String, action: String = "click") {
        sendJSON(["t": "mb", "b": button, "a": action])
    }

    func sendScroll(dx: Double, dy: Double) {
        let sdx = (naturalScroll ? dx : -dx) * scrollSpeed
        let sdy = (naturalScroll ? dy : -dy) * scrollSpeed
        sendJSON(["t": "sc", "dx": sdx, "dy": sdy])
    }

    func sendText(_ text: String) {
        guard !text.isEmpty else { return }
        sendJSON(["t": "text", "s": text])
    }

    func sendKey(_ key: String, action: String = "tap") {
        sendJSON(["t": "key", "k": key, "a": action])
    }

    func sendCombo(_ keys: [String]) {
        guard !keys.isEmpty else { return }
        sendJSON(["t": "combo", "keys": keys])
    }

    func releaseAllInputs() {
        sendJSON(["t": "rel"])
    }

    func setStreamActive(_ on: Bool) {
        streamActive = on
        sendStreamConfig(on: on)
    }

    func sendStreamConfig(on: Bool? = nil) {
        let active = on ?? streamActive
        sendJSON([
            "t": "stream",
            "on": active,
            "m": selectedMonitor,
            "fps": streamPreset.fps,
            "q": streamPreset.quality,
            "scale": streamPreset.scale
        ])
    }

    private func authorizedRequest(path: String, method: String = "GET", body: Data? = nil, contentType: String = "application/json") throws -> URLRequest {
        guard let prof = profile else {
            throw NSError(domain: "PCRemote", code: -1, userInfo: [NSLocalizedDescriptionKey: "Brak wybranego komputera"])
        }
        let base = activeBaseURL.isEmpty ? (prof.cleanInternetURL.isEmpty ? prof.cleanLANURL : prof.cleanInternetURL) : activeBaseURL
        guard let url = URL(string: base + path) else {
            throw NSError(domain: "PCRemote", code: -2, userInfo: [NSLocalizedDescriptionKey: "Nieprawidłowy adres"])
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("Bearer \(prof.token)", forHTTPHeaderField: "Authorization")
        if let body = body {
            req.httpBody = body
            req.setValue(contentType, forHTTPHeaderField: "Content-Type")
        }
        return req
    }

    private func requestJSON<T: Decodable>(_ path: String, method: String = "GET", bodyDict: [String: Any]? = nil, as type: T.Type) async throws -> T {
        var bodyData: Data?
        if let dict = bodyDict {
            bodyData = try JSONSerialization.data(withJSONObject: dict)
        }
        let req = try authorizedRequest(path: path, method: method, body: bodyData)
        let (data, resp) = try await httpSession.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode >= 400 {
            if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               let msg = obj["error"] as? String {
                throw NSError(domain: "PCRemote", code: http.statusCode, userInfo: [NSLocalizedDescriptionKey: msg])
            }
            throw NSError(domain: "PCRemote", code: http.statusCode, userInfo: [NSLocalizedDescriptionKey: "HTTP \(http.statusCode)"])
        }
        return try JSONDecoder().decode(T.self, from: data)
    }

    func fetchStats() async {
        if let s = try? await requestJSON("/api/stats", as: SystemStats.self) {
            stats = s
        }
    }

    func fetchMonitors() async {
        struct Resp: Codable { var monitors: [MonitorInfo] }
        if let r = try? await requestJSON("/api/monitors", as: Resp.self) {
            monitors = r.monitors
        }
    }

    func fetchWindows() async throws -> [WindowInfo] {
        struct Resp: Codable { var windows: [WindowInfo] }
        return try await requestJSON("/api/windows", as: Resp.self).windows
    }

    func windowAction(hwnd: UInt64, action: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/windows/action", method: "POST", bodyDict: ["hwnd": hwnd, "action": action], as: Resp.self)
    }

    func fetchProcesses() async throws -> [PCProcessInfo] {
        struct Resp: Codable { var processes: [PCProcessInfo] }
        return try await requestJSON("/api/processes", as: Resp.self).processes
    }

    func killProcess(pid: UInt32) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/processes/kill", method: "POST", bodyDict: ["pid": pid], as: Resp.self)
    }

    func powerAction(_ action: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/power", method: "POST", bodyDict: ["action": action], as: Resp.self)
    }

    func getClipboard() async throws -> String {
        struct Resp: Codable { var text: String }
        return try await requestJSON("/api/clipboard", as: Resp.self).text
    }

    func setClipboard(_ text: String, paste: Bool = false) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/clipboard", method: "POST", bodyDict: ["text": text, "paste": paste], as: Resp.self)
    }

    func openURLOnPC(_ url: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/open-url", method: "POST", bodyDict: ["url": url], as: Resp.self)
    }

    func loadShortcuts() async {
        struct Resp: Codable { var shortcuts: [ShortcutItem] }
        if let r = try? await requestJSON("/api/shortcuts", as: Resp.self) {
            shortcuts = r.shortcuts
        }
    }

    func saveShortcuts(_ items: [ShortcutItem]) async throws {
        struct Wrap: Codable { var shortcuts: [ShortcutItem] }
        struct Resp: Codable { var ok: Bool; var shortcuts: [ShortcutItem] }
        let body = try JSONEncoder().encode(Wrap(shortcuts: items))
        let req = try authorizedRequest(path: "/api/shortcuts", method: "PUT", body: body)
        let (data, resp) = try await httpSession.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode >= 400 {
            throw NSError(domain: "PCRemote", code: http.statusCode, userInfo: [NSLocalizedDescriptionKey: "Błąd zapisu skrótów"])
        }
        let decoded = try JSONDecoder().decode(Resp.self, from: data)
        shortcuts = decoded.shortcuts
    }

    func runShortcut(id: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/shortcuts/run", method: "POST", bodyDict: ["id": id], as: Resp.self)
    }

    func fetchFileRoots() async throws -> [FileRoot] {
        struct Resp: Codable { var roots: [FileRoot] }
        return try await requestJSON("/api/files/roots", as: Resp.self).roots
    }

    private func queryEncode(_ value: String) -> String {
        let allowed = CharacterSet.urlQueryAllowed.subtracting(CharacterSet(charactersIn: "&+=#"))
        return value.addingPercentEncoding(withAllowedCharacters: allowed) ?? ""
    }

    func listFiles(path: String) async throws -> FileListResponse {
        let encoded = queryEncode(path)
        return try await requestJSON("/api/files/list?path=\(encoded)", as: FileListResponse.self)
    }

    func createFolder(dir: String, name: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/files/mkdir", method: "POST", bodyDict: ["dir": dir, "name": name], as: Resp.self)
    }

    func deleteFile(path: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/files/delete", method: "POST", bodyDict: ["path": path], as: Resp.self)
    }

    func openFileOnPC(path: String) async throws {
        struct Resp: Codable { var ok: Bool }
        _ = try await requestJSON("/api/files/open", method: "POST", bodyDict: ["path": path], as: Resp.self)
    }

    func downloadFile(path: String, fileName: String) async throws -> URL {
        let encoded = queryEncode(path)
        let req = try authorizedRequest(path: "/api/files/download?path=\(encoded)")
        let (tmpURL, resp) = try await httpSession.download(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode >= 400 {
            throw NSError(domain: "PCRemote", code: http.statusCode, userInfo: [NSLocalizedDescriptionKey: "Błąd pobierania (\(http.statusCode))"])
        }
        let dest = FileManager.default.temporaryDirectory.appendingPathComponent(fileName)
        try? FileManager.default.removeItem(at: dest)
        try FileManager.default.moveItem(at: tmpURL, to: dest)
        return dest
    }

    func uploadFile(data: Data, fileName: String, dir: String) async throws -> String {
        let dirEnc = queryEncode(dir)
        let nameEnc = fileName.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? "upload.bin"
        var req = try authorizedRequest(path: "/api/files/upload?dir=\(dirEnc)", method: "POST", body: nil, contentType: "application/octet-stream")
        req.setValue(nameEnc, forHTTPHeaderField: "X-Filename")
        req.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        let (respData, resp) = try await httpSession.upload(for: req, from: data)
        if let http = resp as? HTTPURLResponse, http.statusCode >= 400 {
            throw NSError(domain: "PCRemote", code: http.statusCode, userInfo: [NSLocalizedDescriptionKey: "Błąd wysyłania (\(http.statusCode))"])
        }
        struct Resp: Codable { var ok: Bool; var name: String }
        return try JSONDecoder().decode(Resp.self, from: respData).name
    }
}
