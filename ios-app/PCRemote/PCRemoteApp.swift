import SwiftUI

@main
struct PCRemoteApp: App {
    @StateObject private var profileStore = ProfileStore()
    @StateObject private var client = RemoteClient()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environmentObject(profileStore)
                .environmentObject(client)
                .preferredColorScheme(.dark)
                .tint(Theme.accent)
                .onAppear {
                    if let prof = profileStore.activeProfile {
                        client.connect(to: prof)
                    }
                }
                .onChange(of: scenePhase) { phase in
                    if phase == .background {
                        client.releaseAllInputs()
                        client.setStreamActive(false)
                    } else if phase == .active {
                        if let prof = profileStore.activeProfile, client.state != .connected && client.state != .connecting {
                            client.connect(to: prof)
                        }
                    }
                }
        }
    }
}
