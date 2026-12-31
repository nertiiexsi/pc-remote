import SwiftUI

struct ContentView: View {
    @EnvironmentObject var profileStore: ProfileStore
    @EnvironmentObject var client: RemoteClient
    @State private var selectedTab = 0
    @State private var showPairing = false

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            if profileStore.activeProfile == nil {
                emptyOnboarding
            } else {
                VStack(spacing: 0) {
                    statusHeader
                    TabView(selection: $selectedTab) {
                        ScreenView(isTabActive: selectedTab == 0)
                            .tabItem {
                                Label("Ekran", systemImage: "display")
                            }
                            .tag(0)

                        TrackpadView()
                            .tabItem {
                                Label("Gładzik", systemImage: "hand.point.up.left.fill")
                            }
                            .tag(1)

                        ShortcutsView()
                            .tabItem {
                                Label("Skróty", systemImage: "square.grid.2x2.fill")
                            }
                            .tag(2)

                        SystemView(isTabActive: selectedTab == 3)
                            .tabItem {
                                Label("System", systemImage: "cpu")
                            }
                            .tag(3)

                        FilesView()
                            .tabItem {
                                Label("Pliki", systemImage: "folder.fill")
                            }
                            .tag(4)
                    }
                }
            }
        }
        .sheet(isPresented: $showPairing) {
            PairingSheet()
        }
    }

    private var statusHeader: some View {
        HStack(spacing: 10) {
            Circle()
                .fill(statusColor)
                .frame(width: 9, height: 9)
            Text(client.deviceName.isEmpty ? (profileStore.activeProfile?.name ?? "PC") : client.deviceName)
                .font(.subheadline.weight(.semibold))
                .lineLimit(1)
            if !client.routeBadge.isEmpty {
                Text(client.routeBadge)
                    .font(.caption2.weight(.bold))
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(client.routeBadge == "LAN" ? Color.green.opacity(0.22) : Theme.accentSoft)
                    .foregroundColor(client.routeBadge == "LAN" ? .green : Theme.accent)
                    .cornerRadius(6)
            }
            if let ms = client.latencyMs, client.state == .connected {
                Text("\(ms) ms")
                    .font(.caption2.monospacedDigit())
                    .foregroundColor(.secondary)
            }
            Spacer()
            if case .error = client.state, let prof = profileStore.activeProfile {
                Button {
                    client.connect(to: prof)
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.subheadline.weight(.semibold))
                        .padding(6)
                        .background(Theme.cardAlt)
                        .cornerRadius(8)
                }
            }
            Button {
                showPairing = true
            } label: {
                Image(systemName: "link")
                    .font(.subheadline.weight(.semibold))
                    .padding(6)
                    .background(Theme.cardAlt)
                    .cornerRadius(8)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(Theme.card.opacity(0.95))
        .overlay(Rectangle().frame(height: 1).foregroundColor(Theme.border), alignment: .bottom)
    }

    private var statusColor: Color {
        switch client.state {
        case .connected: return .green
        case .connecting: return .orange
        case .disconnected: return .gray
        case .error: return .red
        }
    }

    private var emptyOnboarding: some View {
        VStack(spacing: 20) {
            Image(systemName: "desktopcomputer")
                .font(.system(size: 62))
                .foregroundColor(Theme.accent)
                .padding(24)
                .background(Theme.accentSoft)
                .clipShape(Circle())
            Text("PCRemote")
                .font(.largeTitle.bold())
            Text("Połącz iPhone'a z komputerem przez internet lub Wi-Fi, skanując kod QR z aplikacji na PC.")
                .font(.subheadline)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 28)
            Button {
                showPairing = true
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: "qrcode.viewfinder")
                    Text("Połącz komputer")
                        .fontWeight(.semibold)
                }
                .padding(.horizontal, 26)
                .padding(.vertical, 14)
                .background(Theme.accent)
                .foregroundColor(.white)
                .cornerRadius(14)
            }
        }
        .padding()
    }
}
