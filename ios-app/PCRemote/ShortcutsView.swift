import SwiftUI
import UIKit

struct ShortcutsView: View {
    @EnvironmentObject var client: RemoteClient

    @State private var clipText = ""
    @State private var urlText = ""
    @State private var toastMsg: String?
    @State private var showEditor = false
    @State private var editingShortcut: ShortcutItem?
    @State private var pendingConfirmShortcut: ShortcutItem?

    private let columns = [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)]

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            ScrollView {
                VStack(spacing: 16) {
                    mediaCard
                    clipboardCard
                    shortcutsGridCard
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
                .transition(.opacity)
            }
        }
        .onAppear {
            Task { await client.loadShortcuts() }
        }
        .sheet(isPresented: $showEditor) {
            ShortcutEditorSheet(existing: editingShortcut) { item in
                saveShortcut(item)
            }
        }
        .alert(
            "Uruchomić skrót?",
            isPresented: Binding(get: { pendingConfirmShortcut != nil }, set: { if !$0 { pendingConfirmShortcut = nil } })
        ) {
            Button("Anuluj", role: .cancel) {}
            Button("Uruchom") {
                if let sc = pendingConfirmShortcut {
                    executeShortcut(sc)
                }
            }
        } message: {
            Text(pendingConfirmShortcut?.name ?? "")
        }
    }

    private var mediaCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Multimedia")
                .font(.headline)
            HStack(spacing: 8) {
                mediaBtn("speaker.slash.fill", key: "mute")
                mediaBtn("speaker.minus.fill", key: "voldown")
                mediaBtn("speaker.plus.fill", key: "volup")
                mediaBtn("backward.fill", key: "prev")
                mediaBtn("playpause.fill", key: "playpause")
                mediaBtn("forward.fill", key: "next")
            }
        }
        .padding(14)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(16)
    }

    private func mediaBtn(_ icon: String, key: String) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            client.sendKey(key)
        } label: {
            Image(systemName: icon)
                .font(.subheadline.weight(.semibold))
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                .background(Theme.cardAlt)
                .foregroundColor(.white)
                .cornerRadius(10)
        }
    }

    private var clipboardCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Schowek i linki")
                .font(.headline)

            TextField("Tekst do schowka PC...", text: $clipText, axis: .vertical)
                .lineLimit(1...4)
                .padding(10)
                .background(Theme.bg)
                .cornerRadius(10)

            HStack(spacing: 8) {
                Button {
                    let text = clipText.isEmpty ? (UIPasteboard.general.string ?? "") : clipText
                    guard !text.isEmpty else {
                        showToast("Schowek pusty")
                        return
                    }
                    Task {
                        do {
                            try await client.setClipboard(text, paste: false)
                            showToast("Skopiowano do schowka PC")
                        } catch {
                            showToast(error.localizedDescription)
                        }
                    }
                } label: {
                    Label("Na PC", systemImage: "arrow.up.doc")
                        .font(.caption.weight(.semibold))
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 10)
                        .background(Theme.cardAlt)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }

                Button {
                    let text = clipText.isEmpty ? (UIPasteboard.general.string ?? "") : clipText
                    guard !text.isEmpty else {
                        showToast("Schowek pusty")
                        return
                    }
                    Task {
                        do {
                            try await client.setClipboard(text, paste: true)
                            showToast("Wklejono na PC (Ctrl+V)")
                        } catch {
                            showToast(error.localizedDescription)
                        }
                    }
                } label: {
                    Label("Wklej na PC", systemImage: "doc.on.clipboard.fill")
                        .font(.caption.weight(.semibold))
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 10)
                        .background(Theme.accent)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }

                Button {
                    Task {
                        do {
                            let pcText = try await client.getClipboard()
                            clipText = pcText
                            UIPasteboard.general.string = pcText
                            showToast(pcText.isEmpty ? "Schowek PC jest pusty" : "Pobrano z PC do schowka iPhone'a")
                        } catch {
                            showToast(error.localizedDescription)
                        }
                    }
                } label: {
                    Label("Z PC", systemImage: "arrow.down.doc")
                        .font(.caption.weight(.semibold))
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 10)
                        .background(Theme.cardAlt)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }
            }

            HStack(spacing: 8) {
                TextField("https://... otwórz link na PC", text: $urlText)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled(true)
                    .keyboardType(.URL)
                    .padding(10)
                    .background(Theme.bg)
                    .cornerRadius(10)

                Button {
                    let target = urlText.isEmpty ? (UIPasteboard.general.string ?? "") : urlText
                    guard !target.isEmpty else {
                        showToast("Wpisz adres URL")
                        return
                    }
                    Task {
                        do {
                            try await client.openURLOnPC(target)
                            urlText = ""
                            showToast("Otwarto link na PC")
                        } catch {
                            showToast(error.localizedDescription)
                        }
                    }
                } label: {
                    Image(systemName: "safari.fill")
                        .padding(12)
                        .background(Theme.accent)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }
            }
        }
        .padding(14)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(16)
    }

    private var shortcutsGridCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Własne skróty i makra")
                    .font(.headline)
                Spacer()
                Button {
                    editingShortcut = nil
                    showEditor = true
                } label: {
                    Label("Dodaj", systemImage: "plus")
                        .font(.caption.weight(.bold))
                        .padding(.horizontal, 12)
                        .padding(.vertical, 7)
                        .background(Theme.accent)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }
            }

            LazyVGrid(columns: columns, spacing: 10) {
                ForEach(client.shortcuts) { sc in
                    let tint = Theme.shortcutColor(sc.color)
                    Button {
                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        if sc.confirm == true {
                            pendingConfirmShortcut = sc
                        } else {
                            executeShortcut(sc)
                        }
                    } label: {
                        HStack(spacing: 10) {
                            Image(systemName: sc.icon)
                                .font(.title3)
                                .foregroundColor(tint)
                                .frame(width: 34, height: 34)
                                .background(tint.opacity(0.18))
                                .cornerRadius(10)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(sc.name)
                                    .font(.subheadline.weight(.semibold))
                                    .foregroundColor(.white)
                                    .lineLimit(1)
                                Text(typeLabel(sc))
                                    .font(.caption2)
                                    .foregroundColor(.secondary)
                                    .lineLimit(1)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(12)
                        .background(Theme.bg.opacity(0.75))
                        .overlay(RoundedRectangle(cornerRadius: 14).stroke(Theme.border, lineWidth: 1))
                        .cornerRadius(14)
                    }
                    .contextMenu {
                        Button {
                            executeShortcut(sc)
                        } label: {
                            Label("Uruchom", systemImage: "play.fill")
                        }
                        Button {
                            editingShortcut = sc
                            showEditor = true
                        } label: {
                            Label("Edytuj", systemImage: "pencil")
                        }
                        Button(role: .destructive) {
                            deleteShortcut(sc)
                        } label: {
                            Label("Usuń", systemImage: "trash")
                        }
                    }
                }
            }
        }
        .padding(14)
        .background(Theme.card)
        .overlay(RoundedRectangle(cornerRadius: 16).stroke(Theme.border, lineWidth: 1))
        .cornerRadius(16)
    }

    private func typeLabel(_ sc: ShortcutItem) -> String {
        switch sc.type {
        case "combo": return (sc.keys ?? []).joined(separator: "+").uppercased()
        case "url": return "Link"
        case "launch": return "Program"
        case "text": return "Tekst"
        case "cmd": return "Komenda"
        default: return sc.type
        }
    }

    private func executeShortcut(_ sc: ShortcutItem) {
        Task {
            do {
                try await client.runShortcut(id: sc.id)
                showToast("Wykonano: \(sc.name)")
            } catch {
                showToast(error.localizedDescription)
            }
        }
    }

    private func saveShortcut(_ item: ShortcutItem) {
        var list = client.shortcuts
        if let idx = list.firstIndex(where: { $0.id == item.id }) {
            list[idx] = item
        } else {
            list.append(item)
        }
        Task {
            do {
                try await client.saveShortcuts(list)
                showToast("Zapisano skrót")
            } catch {
                showToast(error.localizedDescription)
            }
        }
    }

    private func deleteShortcut(_ item: ShortcutItem) {
        let list = client.shortcuts.filter { $0.id != item.id }
        Task {
            do {
                try await client.saveShortcuts(list)
                showToast("Usunięto skrót")
            } catch {
                showToast(error.localizedDescription)
            }
        }
    }

    private func showToast(_ msg: String) {
        withAnimation { toastMsg = msg }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.0) {
            if toastMsg == msg {
                withAnimation { toastMsg = nil }
            }
        }
    }
}

struct ShortcutEditorSheet: View {
    var existing: ShortcutItem?
    var onSave: (ShortcutItem) -> Void
    @Environment(\.dismiss) var dismiss

    @State private var name = ""
    @State private var type = "launch"
    @State private var value = ""
    @State private var keysText = ""
    @State private var icon = "bolt.fill"
    @State private var color = "blue"
    @State private var confirm = false

    private let iconOptions = ["bolt.fill", "gamecontroller.fill", "folder.fill", "play.rectangle.fill", "chevron.left.forwardslash.chevron.right", "message.fill", "globe", "note.text", "camera.viewfinder", "sparkles", "gearshape.fill", "keyboard"]
    private let colorOptions = ["blue", "indigo", "cyan", "teal", "green", "orange", "red", "purple", "pink", "yellow", "gray"]

    var body: some View {
        NavigationStack {
            Form {
                Section("Podstawowe") {
                    TextField("Nazwa (np. Discord)", text: $name)
                    Picker("Typ", selection: $type) {
                        Text("Uruchom program / grę").tag("launch")
                        Text("Skrót klawiszowy").tag("combo")
                        Text("Otwórz link").tag("url")
                        Text("Wpisz tekst").tag("text")
                        Text("Komenda cmd").tag("cmd")
                    }
                    if type == "combo" {
                        TextField("np. ctrl+shift+esc", text: $keysText)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled(true)
                    } else {
                        TextField(valuePlaceholder, text: $value)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled(true)
                    }
                    Toggle("Pytaj o potwierdzenie", isOn: $confirm)
                }
                Section("Wygląd") {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 10) {
                            ForEach(iconOptions, id: \.self) { ic in
                                Button {
                                    icon = ic
                                } label: {
                                    Image(systemName: ic)
                                        .font(.title3)
                                        .frame(width: 42, height: 42)
                                        .background(icon == ic ? Theme.accent : Theme.cardAlt)
                                        .foregroundColor(.white)
                                        .cornerRadius(10)
                                }
                            }
                        }
                    }
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 10) {
                            ForEach(colorOptions, id: \.self) { c in
                                Button {
                                    color = c
                                } label: {
                                    Circle()
                                        .fill(Theme.shortcutColor(c))
                                        .frame(width: 30, height: 30)
                                        .overlay(Circle().stroke(Color.white, lineWidth: color == c ? 3 : 0))
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle(existing == nil ? "Nowy skrót" : "Edytuj skrót")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Anuluj") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Zapisz") {
                        let keys = keysText.split(separator: "+").map { $0.trimmingCharacters(in: .whitespaces).lowercased() }.filter { !$0.isEmpty }
                        let item = ShortcutItem(
                            id: existing?.id ?? UUID().uuidString,
                            name: name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "Skrót" : name.trimmingCharacters(in: .whitespacesAndNewlines),
                            icon: icon,
                            color: color,
                            type: type,
                            value: value.trimmingCharacters(in: .whitespacesAndNewlines),
                            keys: type == "combo" ? keys : nil,
                            confirm: confirm
                        )
                        onSave(item)
                        dismiss()
                    }
                }
            }
            .onAppear {
                if let e = existing {
                    name = e.name
                    type = e.type
                    value = e.value
                    keysText = (e.keys ?? []).joined(separator: "+")
                    icon = e.icon
                    color = e.color
                    confirm = e.confirm ?? false
                }
            }
        }
    }

    private var valuePlaceholder: String {
        switch type {
        case "launch": return "np. notepad.exe lub C:\\Gry\\gra.exe"
        case "url": return "https://..."
        case "text": return "Tekst do wpisania"
        case "cmd": return "np. ipconfig /flushdns"
        default: return ""
        }
    }
}
