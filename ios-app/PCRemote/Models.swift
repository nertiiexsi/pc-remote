import Foundation
import SwiftUI

struct ServerProfile: Codable, Identifiable, Equatable {
    var id: UUID = UUID()
    var name: String
    var internetURL: String
    var lanURL: String
    var token: String
    var preferMode: String = "auto"

    var cleanInternetURL: String {
        internetURL.trimmingCharacters(in: .whitespacesAndNewlines).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    var cleanLANURL: String {
        lanURL.trimmingCharacters(in: .whitespacesAndNewlines).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }
}

struct PairingPayload: Codable {
    var v: Int?
    var n: String?
    var u: String?
    var l: String?
    var t: String
}

struct MonitorInfo: Codable, Identifiable, Equatable {
    var index: Int
    var x: Int
    var y: Int
    var width: Int
    var height: Int
    var primary: Bool
    var name: String

    var id: Int { index }

    var label: String {
        if primary {
            return "Ekran \(index + 1) (\(width)x\(height))"
        }
        return "\(name) \(index + 1) (\(width)x\(height))"
    }
}

struct SystemStats: Codable, Equatable {
    var cpuPercent: Double
    var ramUsedBytes: UInt64
    var ramTotalBytes: UInt64
    var ramPercent: Double
    var diskFreeBytes: UInt64
    var diskTotalBytes: UInt64
    var uptimeSeconds: UInt64
    var hasBattery: Bool
    var batteryPercent: Int
    var charging: Bool

    enum CodingKeys: String, CodingKey {
        case cpuPercent = "cpu_percent"
        case ramUsedBytes = "ram_used_bytes"
        case ramTotalBytes = "ram_total_bytes"
        case ramPercent = "ram_percent"
        case diskFreeBytes = "disk_free_bytes"
        case diskTotalBytes = "disk_total_bytes"
        case uptimeSeconds = "uptime_seconds"
        case hasBattery = "has_battery"
        case batteryPercent = "battery_percent"
        case charging
    }
}

struct WindowInfo: Codable, Identifiable, Equatable {
    var hwnd: UInt64
    var pid: UInt32
    var title: String
    var process: String
    var foreground: Bool
    var minimized: Bool

    var id: UInt64 { hwnd }
}

struct PCProcessInfo: Codable, Identifiable, Equatable {
    var pid: UInt32
    var name: String
    var ramMB: Double

    var id: UInt32 { pid }

    enum CodingKeys: String, CodingKey {
        case pid
        case name
        case ramMB = "ram_mb"
    }
}

struct ShortcutItem: Codable, Identifiable, Equatable {
    var id: String
    var name: String
    var icon: String
    var color: String
    var type: String
    var value: String
    var keys: [String]?
    var confirm: Bool?

    init(id: String = UUID().uuidString, name: String, icon: String, color: String, type: String, value: String = "", keys: [String]? = nil, confirm: Bool = false) {
        self.id = id
        self.name = name
        self.icon = icon
        self.color = color
        self.type = type
        self.value = value
        self.keys = keys
        self.confirm = confirm
    }
}

struct FileRoot: Codable, Identifiable, Equatable {
    var name: String
    var path: String
    var kind: String

    var id: String { path }
}

struct FileItem: Codable, Identifiable, Equatable {
    var name: String
    var path: String
    var isDir: Bool
    var size: Int64
    var modUnix: Int64

    var id: String { path }

    enum CodingKeys: String, CodingKey {
        case name
        case path
        case isDir = "is_dir"
        case size
        case modUnix = "mod_unix"
    }
}

struct FileListResponse: Codable {
    var path: String
    var parent: String
    var items: [FileItem]
}

enum StreamPreset: String, CaseIterable, Identifiable {
    case smooth = "Płynny"
    case balanced = "Zbalansowany"
    case sharp = "Ostry"
    case eco = "Oszczędny"

    var id: String { rawValue }

    var fps: Int {
        switch self {
        case .smooth: return 24
        case .balanced: return 18
        case .sharp: return 12
        case .eco: return 8
        }
    }

    var quality: Int {
        switch self {
        case .smooth: return 48
        case .balanced: return 62
        case .sharp: return 80
        case .eco: return 40
        }
    }

    var scale: Double {
        switch self {
        case .smooth: return 0.55
        case .balanced: return 0.68
        case .sharp: return 0.88
        case .eco: return 0.45
        }
    }
}

enum Theme {
    static let bg = Color(red: 0.04, green: 0.06, blue: 0.12)
    static let card = Color(red: 0.08, green: 0.11, blue: 0.20)
    static let cardAlt = Color(red: 0.11, green: 0.16, blue: 0.28)
    static let border = Color.white.opacity(0.09)
    static let accent = Color(red: 0.26, green: 0.56, blue: 1.0)
    static let accentSoft = Color(red: 0.26, green: 0.56, blue: 1.0).opacity(0.18)

    static func shortcutColor(_ name: String) -> Color {
        switch name.lowercased() {
        case "blue": return .blue
        case "indigo": return .indigo
        case "cyan": return .cyan
        case "orange": return .orange
        case "teal": return .teal
        case "green": return .green
        case "purple": return .purple
        case "red": return .red
        case "yellow": return .yellow
        case "mint": return .mint
        case "pink": return .pink
        default: return .gray
        }
    }
}

func formatBytes(_ bytes: UInt64) -> String {
    let f = ByteCountFormatter()
    f.countStyle = .file
    return f.string(fromByteCount: Int64(min(bytes, UInt64(Int64.max))))
}

func formatBytesSigned(_ bytes: Int64) -> String {
    let f = ByteCountFormatter()
    f.countStyle = .file
    return f.string(fromByteCount: max(0, bytes))
}

func formatUptime(_ seconds: UInt64) -> String {
    let days = seconds / 86400
    let hours = (seconds % 86400) / 3600
    let mins = (seconds % 3600) / 60
    if days > 0 {
        return "\(days)d \(hours)g \(mins)m"
    }
    if hours > 0 {
        return "\(hours)g \(mins)m"
    }
    return "\(mins)m"
}
