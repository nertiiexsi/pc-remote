import SwiftUI
import UIKit

struct PairingSheet: View {
    @EnvironmentObject var profileStore: ProfileStore
    @EnvironmentObject var client: RemoteClient
    @Environment(\.dismiss) var dismiss

    @State private var showScanner = false
    @State private var editingProfile = ServerProfile(name: "", internetURL: "", lanURL: "", token: "")
    @State private var showEditor = false
    @State private var alertMsg: String?
    @State private var showToken = false

    var body: some View {
        NavigationStack {
            ZStack {
                Theme.bg.ignoresSafeArea()
                ScrollView {
                    VStack(spacing: 16) {
                        actionButtonsCard
                        if !profileStore.profiles.isEmpty {
                            savedProfilesCard
                        }
                        if showEditor || profileStore.profiles.isEmpty {
                            manualEditorCard
                        }
                    }
                    .padding(16)
                }
            }
            .navigationTitle("Komputery i parowanie")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    if profileStore.activeProfile != nil {
                        Button("Gotowe") { dismiss() }
                    }
                }
                ToolbarItem(placement: .primaryAction) {
                    Button {
                        editingProfile = ServerProfile(name: "", internetURL: "", lanURL: "", token: "")
                        showEditor = true
                    } label: {
                        Image(systemName: "plus")
                    }
                }
            }
            .sheet(isPresented: $showScanner) {
                QRScannerView(
                    onScan: { code in
                        showScanner = false
                        handleScanned(code)
                    },
                    onCancel: {
                        showScanner = false
                    }
                )
            }
            .alert("Informacja", isPresented: Binding(get: { alertMsg != nil }, set: { if !$0 { alertMsg = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(alertMsg ?? "")
            }
        }
    }

    private var actionButtonsCard: some View {
        VStack(spacing: 10) {
            Button {
                showScanner = true
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "qrcode.viewfinder")
                        .font(.title3)
                    Text("Skanuj kod QR z PC")
                        .fontWeight(.semibold)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
                .background(Theme.accent)
                .foregroundColor(.white)
                .cornerRadius(14)
            }

            Button {
                let pasted = UIPasteboard.general.string ?? ""
                if let prof = ProfileStore.parsePairingString(pasted) {
                    profileStore.upsert(prof, setActive: true)
                    client.connect(to: prof)
                    dismiss()
                } else {
                    alertMsg = "Schowek nie zawiera poprawnego kodu parowania (PCR:... lub JSON)."
                }
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "doc.on.clipboard")
                    Text("Wklej kod parowania ze schowka")
                        .fontWeight(.semibold)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                .background(Theme.cardAlt)
                .foregroundColor(.white)
                .cornerRadius(14)
            }
        }
        .padding(16)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 18).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(18)
    }

    private var savedProfilesCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Zapisane komputery")
                .font(.headline)
            ForEach(profileStore.profiles) { prof in
                let isActive = profileStore.activeProfileID == prof.id
                HStack(spacing: 12) {
                    Image(systemName: isActive ? "desktopcomputer.and.arrow.down" : "desktopcomputer")
                        .foregroundColor(isActive ? Theme.accent : .secondary)
                        .font(.title3)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(prof.name)
                            .fontWeight(.semibold)
                        Text(prof.cleanInternetURL.isEmpty ? prof.cleanLANURL : prof.cleanInternetURL)
                            .font(.caption)
                            .foregroundColor(.secondary)
                            .lineLimit(1)
                    }
                    Spacer()
                    Button {
                        editingProfile = prof
                        showEditor = true
                    } label: {
                        Image(systemName: "pencil")
                            .padding(8)
                            .background(Theme.cardAlt)
                            .cornerRadius(8)
                    }
                    Button {
                        profileStore.select(prof)
                        client.connect(to: prof)
                        dismiss()
                    } label: {
                        Text(isActive ? "Połącz" : "Użyj")
                            .font(.caption.weight(.semibold))
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .background(isActive ? Theme.accent : Theme.cardAlt)
                            .foregroundColor(.white)
                            .cornerRadius(8)
                    }
                }
                .padding(12)
                .background(Theme.bg.opacity(0.6))
                .cornerRadius(12)
                .contextMenu {
                    Button(role: .destructive) {
                        profileStore.remove(prof)
                    } label: {
                        Label("Usuń", systemImage: "trash")
                    }
                }
            }
        }
        .padding(16)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 18).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(18)
    }

    private var manualEditorCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(editingProfile.name.isEmpty ? "Dodaj ręcznie" : "Edytuj komputer")
                .font(.headline)

            fieldBox("Nazwa", text: $editingProfile.name, placeholder: "Mój PC")
            fieldBox("Adres internetowy (Cloudflare Tunnel)", text: $editingProfile.internetURL, placeholder: "https://xxx.trycloudflare.com", url: true)
            fieldBox("Adres Wi-Fi / LAN (opcjonalnie)", text: $editingProfile.lanURL, placeholder: "http://192.168.1.50:8787", url: true)

            VStack(alignment: .leading, spacing: 4) {
                Text("Token dostępu")
                    .font(.caption)
                    .foregroundColor(.secondary)
                HStack {
                    if showToken {
                        TextField("Token z panelu /pair", text: $editingProfile.token)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled(true)
                            .font(.system(.footnote, design: .monospaced))
                    } else {
                        SecureField("Token z panelu /pair", text: $editingProfile.token)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled(true)
                            .font(.system(.footnote, design: .monospaced))
                    }
                    Button { showToken.toggle() } label: {
                        Image(systemName: showToken ? "eye.slash" : "eye")
                            .foregroundColor(.secondary)
                    }
                }
                .padding(12)
                .background(Theme.bg)
                .cornerRadius(10)
            }

            Picker("Preferowane połączenie", selection: $editingProfile.preferMode) {
                Text("Auto").tag("auto")
                Text("Internet").tag("internet")
                Text("LAN").tag("lan")
            }
            .pickerStyle(.segmented)

            Button {
                saveManual()
            } label: {
                Text("Zapisz i połącz")
                    .fontWeight(.semibold)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 13)
                    .background(Theme.accent)
                    .foregroundColor(.white)
                    .cornerRadius(12)
            }
        }
        .padding(16)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 18).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(18)
    }

    private func fieldBox(_ title: String, text: Binding<String>, placeholder: String, url: Bool = false) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.caption)
                .foregroundColor(.secondary)
            TextField(placeholder, text: text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
                .keyboardType(url ? .URL : .default)
                .padding(12)
                .background(Theme.bg)
                .cornerRadius(10)
        }
    }

    private func handleScanned(_ raw: String) {
        guard let prof = ProfileStore.parsePairingString(raw) else {
            alertMsg = "Nie rozpoznano kodu QR PCRemote."
            return
        }
        profileStore.upsert(prof, setActive: true)
        client.connect(to: prof)
        dismiss()
    }

    private func saveManual() {
        let name = editingProfile.name.trimmingCharacters(in: .whitespacesAndNewlines)
        editingProfile.name = name.isEmpty ? "Windows PC" : name
        editingProfile.internetURL = editingProfile.cleanInternetURL
        editingProfile.lanURL = editingProfile.cleanLANURL
        editingProfile.token = editingProfile.token.trimmingCharacters(in: .whitespacesAndNewlines)
        if editingProfile.internetURL.isEmpty && editingProfile.lanURL.isEmpty {
            alertMsg = "Wpisz przynajmniej adres internetowy albo LAN."
            return
        }
        if editingProfile.token.isEmpty {
            alertMsg = "Wpisz token dostępu."
            return
        }
        profileStore.upsert(editingProfile, setActive: true)
        client.connect(to: editingProfile)
        showEditor = false
        dismiss()
    }
}
