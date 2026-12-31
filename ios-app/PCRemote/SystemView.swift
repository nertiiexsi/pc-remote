import SwiftUI

struct SystemView: View {
    @EnvironmentObject var client: RemoteClient
    var isTabActive: Bool

    @State private var section = 0
    @State private var windows: [WindowInfo] = []
    @State private var processes: [PCProcessInfo] = []
    @State private var search = ""
    @State private var pendingPower: (String, String)?
    @State private var pendingKill: PCProcessInfo?
    @State private var toastMsg: String?
    @State private var refreshTimer: Timer?

    var filteredProcesses: [PCProcessInfo] {
        let q = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if q.isEmpty { return processes }
        return processes.filter { $0.name.lowercased().contains(q) || String($0.pid).contains(q) }
    }

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            ScrollView {
                VStack(spacing: 14) {
                    statsCard
                    powerCard
                    managerCard
                }
                .padding(14)
            }
            if let msg = toastMsg {
                VStack {
                    Spacer()
                    Text(msg)
                        .font(.footnote.weight(.semibold))
                        .padding(.horizontal, 16)
                        .padding(.vertical, 10)
                        .background(Color.black.opacity(0.84))
                        .foregroundColor(.white)
                        .cornerRadius(999)
                        .padding(.bottom, 16)
                }
            }
        }
        .onAppear {
            startPolling()
            Task { await reloadAll() }
        }
        .onChange(of: isTabActive) { active in
            if active {
                startPolling()
                Task { await reloadAll() }
            } else {
                stopPolling()
            }
        }
        .onDisappear {
            stopPolling()
        }
        .alert(
            pendingPower?.0 ?? "Potwierdzenie",
            isPresented: Binding(get: { pendingPower != nil }, set: { if !$0 { pendingPower = nil } })
        ) {
            Button("Anuluj", role: .cancel) {}
            Button("Wykonaj", role: .destructive) {
                if let action = pendingPower?.1 {
                    runPower(action)
                }
            }
        } message: {
            Text("Czy na pewno chcesz wykonać tę akcję na komputerze?")
        }
        .alert(
            "Zakończyć proces?",
            isPresented: Binding(get: { pendingKill != nil }, set: { if !$0 { pendingKill = nil } })
        ) {
            Button("Anuluj", role: .cancel) {}
            Button("Zakończ", role: .destructive) {
                if let p = pendingKill {
                    kill(p)
                }
            }
        } message: {
            Text("\(pendingKill?.name ?? "") (PID \(pendingKill?.pid ?? 0))")
        }
    }

    private var statsCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Zasoby PC")
                    .font(.headline)
                Spacer()
                if let s = client.stats {
                    Text("Uptime: \(formatUptime(s.uptimeSeconds))")
                        .font(.caption)
                        .foregroundColor(.secondary)
                }
            }
            if let s = client.stats {
                HStack(spacing: 10) {
                    metricBox("CPU", String(format: "%.0f%%", s.cpuPercent), value: s.cpuPercent / 100.0, tint: .blue)
                    metricBox("RAM", String(format: "%.0f%%", s.ramPercent), sub: "\(formatBytes(s.ramUsedBytes)) / \(formatBytes(s.ramTotalBytes))", value: s.ramPercent / 100.0, tint: .purple)
                }
                let diskUsed = s.diskTotalBytes > s.diskFreeBytes ? s.diskTotalBytes - s.diskFreeBytes : 0
                let diskPct = s.diskTotalBytes > 0 ? Double(diskUsed) / Double(s.diskTotalBytes) : 0
                HStack(spacing: 10) {
                    metricBox("Dysk C:", "\(formatBytes(s.diskFreeBytes)) wolne", value: diskPct, tint: .teal)
                    if s.hasBattery {
                        metricBox(s.charging ? "Bateria ⚡" : "Bateria", "\(s.batteryPercent)%", value: Double(s.batteryPercent) / 100.0, tint: .green)
                    }
                }
            } else {
                Text("Ładowanie danych systemowych...")
                    .font(.caption)
                    .foregroundColor(.secondary)
            }
        }
        .padding(14)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(16)
    }

    private func metricBox(_ title: String, _ main: String, sub: String? = nil, value: Double, tint: Color) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title)
                .font(.caption)
                .foregroundColor(.secondary)
            Text(main)
                .font(.subheadline.weight(.bold))
                .lineLimit(1)
            if let sub = sub {
                Text(sub)
                    .font(.caption2)
                    .foregroundColor(.secondary)
                    .lineLimit(1)
            }
            ProgressView(value: max(0, min(1, value)))
                .tint(tint)
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.bg.opacity(0.65))
        .cornerRadius(12)
    }

    private var powerCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Zasilanie")
                .font(.headline)
            HStack(spacing: 8) {
                powerBtn("Zablokuj", icon: "lock.fill", tint: .blue, confirm: false, action: "lock")
                powerBtn("Uśpij", icon: "moon.fill", tint: .indigo, confirm: true, action: "sleep")
                powerBtn("Restart", icon: "arrow.clockwise", tint: .orange, confirm: true, action: "restart")
                powerBtn("Wyłącz", icon: "power", tint: .red, confirm: true, action: "shutdown")
            }
        }
        .padding(14)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(16)
    }

    private func powerBtn(_ label: String, icon: String, tint: Color, confirm: Bool, action: String) -> some View {
        Button {
            if confirm {
                pendingPower = (label, action)
            } else {
                runPower(action)
            }
        } label: {
            VStack(spacing: 6) {
                Image(systemName: icon)
                    .font(.headline)
                    .foregroundColor(tint)
                Text(label)
                    .font(.caption2.weight(.semibold))
                    .foregroundColor(.white)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 12)
            .background(Theme.bg.opacity(0.75))
            .overlay(RoundedRectangle(cornerRadius: 12).stroke(Theme.border, lineWidth: 1))
            .cornerRadius(12)
        }
    }

    private var managerCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Picker("Sekcja", selection: $section) {
                    Text("Okna (\(windows.count))").tag(0)
                    Text("Procesy (\(processes.count))").tag(1)
                }
                .pickerStyle(.segmented)
                Button {
                    Task { await reloadLists() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .padding(8)
                        .background(Theme.cardAlt)
                        .cornerRadius(8)
                }
            }

            if section == 0 {
                if windows.isEmpty {
                    Text("Brak otwartych okien")
                        .font(.caption)
                        .foregroundColor(.secondary)
                        .padding(.vertical, 8)
                } else {
                    ForEach(windows) { win in
                        VStack(alignment: .leading, spacing: 8) {
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(win.title)
                                        .font(.subheadline.weight(.semibold))
                                        .lineLimit(1)
                                    Text(win.process.isEmpty ? "PID \(win.pid)" : "\(win.process) · PID \(win.pid)")
                                        .font(.caption2)
                                        .foregroundColor(.secondary)
                                }
                                Spacer()
                                if win.foreground {
                                    Text("Aktywne")
                                        .font(.caption2.weight(.bold))
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 2)
                                        .background(Color.green.opacity(0.2))
                                        .foregroundColor(.green)
                                        .cornerRadius(5)
                                }
                            }
                            HStack(spacing: 6) {
                                winBtn("Pokaż", hwnd: win.hwnd, action: "focus", tint: Theme.accent)
                                winBtn("Min.", hwnd: win.hwnd, action: "minimize", tint: Theme.cardAlt)
                                winBtn("Maks.", hwnd: win.hwnd, action: "maximize", tint: Theme.cardAlt)
                                winBtn("Zamknij", hwnd: win.hwnd, action: "close", tint: Color.red.opacity(0.75))
                            }
                        }
                        .padding(10)
                        .background(Theme.bg.opacity(0.7))
                        .cornerRadius(12)
                    }
                }
            } else {
                TextField("Szukaj procesu...", text: $search)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled(true)
                    .padding(10)
                    .background(Theme.bg)
                    .cornerRadius(10)

                ForEach(filteredProcesses) { proc in
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(proc.name)
                                .font(.subheadline.weight(.semibold))
                                .lineLimit(1)
                            Text("PID \(proc.pid) · \(String(format: "%.1f MB", proc.ramMB))")
                                .font(.caption2)
                                .foregroundColor(.secondary)
                        }
                        Spacer()
                        Button {
                            pendingKill = proc
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.title3)
                                .foregroundColor(.red.opacity(0.85))
                        }
                    }
                    .padding(10)
                    .background(Theme.bg.opacity(0.7))
                    .cornerRadius(10)
                }
            }
        }
        .padding(14)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(16)
    }

    private func winBtn(_ title: String, hwnd: UInt64, action: String, tint: Color) -> some View {
        Button {
            Task {
                do {
                    try await client.windowAction(hwnd: hwnd, action: action)
                    try? await Task.sleep(nanoseconds: 250_000_000)
                    await reloadLists()
                } catch {
                    showToast(error.localizedDescription)
                }
            }
        } label: {
            Text(title)
                .font(.caption2.weight(.bold))
                .frame(maxWidth: .infinity)
                .padding(.vertical, 7)
                .background(tint)
                .foregroundColor(.white)
                .cornerRadius(8)
        }
    }

    private func runPower(_ action: String) {
        Task {
            do {
                try await client.powerAction(action)
                showToast("Wysłano: \(action)")
            } catch {
                showToast(error.localizedDescription)
            }
        }
    }

    private func kill(_ proc: PCProcessInfo) {
        Task {
            do {
                try await client.killProcess(pid: proc.pid)
                showToast("Zakończono \(proc.name)")
                await reloadLists()
            } catch {
                showToast(error.localizedDescription)
            }
        }
    }

    private func startPolling() {
        stopPolling()
        refreshTimer = Timer.scheduledTimer(withTimeInterval: 2.5, repeats: true) { _ in
            Task { @MainActor in
                if isTabActive && client.state == .connected {
                    await client.fetchStats()
                }
            }
        }
    }

    private func stopPolling() {
        refreshTimer?.invalidate()
        refreshTimer = nil
    }

    private func reloadAll() async {
        await client.fetchStats()
        await reloadLists()
    }

    private func reloadLists() async {
        if let w = try? await client.fetchWindows() {
            windows = w
        }
        if let p = try? await client.fetchProcesses() {
            processes = p
        }
    }

    private func showToast(_ msg: String) {
        withAnimation { toastMsg = msg }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.2) {
            if toastMsg == msg {
                withAnimation { toastMsg = nil }
            }
        }
    }
}
