import Foundation
import Combine

@MainActor
final class ProfileStore: ObservableObject {
    @Published var profiles: [ServerProfile] = []
    @Published var activeProfileID: UUID?

    private let profilesKey = "pcremote.profiles.v1"
    private let activeKey = "pcremote.active.v1"

    init() {
        load()
    }

    var activeProfile: ServerProfile? {
        if let id = activeProfileID, let match = profiles.first(where: { $0.id == id }) {
            return match
        }
        return profiles.first
    }

    private func load() {
        if let data = UserDefaults.standard.data(forKey: profilesKey),
           let decoded = try? JSONDecoder().decode([ServerProfile].self, from: data) {
            profiles = decoded
        }
        if let idStr = UserDefaults.standard.string(forKey: activeKey),
           let id = UUID(uuidString: idStr) {
            activeProfileID = id
        } else {
            activeProfileID = profiles.first?.id
        }
    }

    private func save() {
        if let data = try? JSONEncoder().encode(profiles) {
            UserDefaults.standard.set(data, forKey: profilesKey)
        }
        if let id = activeProfileID {
            UserDefaults.standard.set(id.uuidString, forKey: activeKey)
        } else {
            UserDefaults.standard.removeObject(forKey: activeKey)
        }
    }

    func upsert(_ profile: ServerProfile, setActive: Bool = true) {
        if let idx = profiles.firstIndex(where: { $0.id == profile.id }) {
            profiles[idx] = profile
        } else {
            profiles.append(profile)
        }
        if setActive {
            activeProfileID = profile.id
        }
        save()
    }

    func select(_ profile: ServerProfile) {
        activeProfileID = profile.id
        save()
    }

    func remove(_ profile: ServerProfile) {
        profiles.removeAll { $0.id == profile.id }
        if activeProfileID == profile.id {
            activeProfileID = profiles.first?.id
        }
        save()
    }

    static func parsePairingString(_ raw: String) -> ServerProfile? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        var jsonData: Data?
        if trimmed.hasPrefix("PCR:") {
            var b64 = String(trimmed.dropFirst(4))
            b64 = b64.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
            let rem = b64.count % 4
            if rem > 0 {
                b64 += String(repeating: "=", count: 4 - rem)
            }
            jsonData = Data(base64Encoded: b64)
        } else {
            jsonData = trimmed.data(using: .utf8)
        }
        guard let data = jsonData,
              let payload = try? JSONDecoder().decode(PairingPayload.self, from: data),
              !payload.t.isEmpty else {
            return nil
        }
        let name = (payload.n?.isEmpty == false) ? payload.n! : "Windows PC"
        return ServerProfile(
            name: name,
            internetURL: payload.u ?? "",
            lanURL: payload.l ?? "",
            token: payload.t,
            preferMode: "auto"
        )
    }
}
