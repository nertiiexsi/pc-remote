import SwiftUI
import UIKit

struct TrackpadView: View {
    @EnvironmentObject var client: RemoteClient
    @State private var keyboardOpen = false
    @State private var dragLocked = false
    @State private var showTextSender = false
    @State private var showSettings = false
    @State private var textBuffer = ""
    @State private var activeMods = Set<String>()

    private let quickKeys: [(String, String)] = [
        ("Esc", "esc"),
        ("Tab", "tab"),
        ("⌫", "backspace"),
        ("↵", "enter"),
        ("Del", "delete"),
        ("↑", "up"),
        ("↓", "down"),
        ("←", "left"),
        ("→", "right"),
        ("Home", "home"),
        ("End", "end"),
        ("PgUp", "pgup"),
        ("PgDn", "pgdn"),
        ("PrtSc", "printscreen"),
        ("F1", "f1"),
        ("F2", "f2"),
        ("F3", "f3"),
        ("F4", "f4"),
        ("F5", "f5"),
        ("F6", "f6"),
        ("F7", "f7"),
        ("F8", "f8"),
        ("F9", "f9"),
        ("F10", "f10"),
        ("F11", "f11"),
        ("F12", "f12")
    ]

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            HiddenKeyboardView(
                isActive: $keyboardOpen,
                onText: { txt in
                    if activeMods.isEmpty {
                        client.sendText(txt)
                    } else {
                        var combo = Array(activeMods)
                        combo.append(txt.lowercased())
                        client.sendCombo(combo)
                        clearMods()
                    }
                },
                onKey: { k in
                    if activeMods.isEmpty {
                        client.sendKey(k)
                    } else {
                        var combo = Array(activeMods)
                        combo.append(k)
                        client.sendCombo(combo)
                        clearMods()
                    }
                }
            )
            .frame(width: 1, height: 1)

            VStack(spacing: 10) {
                if showTextSender {
                    textSenderBar
                }
                trackpadArea
                mouseButtonsBar
                modifierAndKeyboardBar
                specialKeysStrip
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
        }
        .sheet(isPresented: $showSettings) {
            trackpadSettingsSheet
        }
        .onDisappear {
            if !activeMods.isEmpty {
                clearMods()
            }
            if dragLocked {
                dragLocked = false
                client.sendMouseButton("left", action: "up")
            }
        }
    }

    private var textSenderBar: some View {
        HStack(spacing: 8) {
            TextField("Wpisz tekst do wysłania na PC...", text: $textBuffer)
                .padding(10)
                .background(Theme.card)
                .cornerRadius(10)
                .onSubmit {
                    sendBufferedText()
                }
            Button {
                sendBufferedText()
            } label: {
                Text("Wyślij")
                    .font(.subheadline.weight(.semibold))
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(Theme.accent)
                    .foregroundColor(.white)
                    .cornerRadius(10)
            }
        }
    }

    private var trackpadArea: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 22)
                .fill(
                    LinearGradient(
                        colors: [Theme.card, Color(red: 0.06, green: 0.09, blue: 0.16)],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 22)
                        .stroke(dragLocked ? Theme.accent : Theme.border, lineWidth: dragLocked ? 2 : 1)
                )

            VStack(spacing: 6) {
                Image(systemName: dragLocked ? "hand.draw.fill" : "hand.point.up.left")
                    .font(.system(size: 30))
                    .foregroundColor(.white.opacity(0.16))
                Text(dragLocked ? "Tryb przeciągania aktywny" : "1 palec: ruch / klik · 2 palce: scroll / PPM")
                    .font(.caption)
                    .foregroundColor(.white.opacity(0.28))
            }
            .allowsHitTesting(false)

            VStack {
                HStack {
                    Spacer()
                    Button {
                        showSettings = true
                    } label: {
                        Image(systemName: "slider.horizontal.3")
                            .font(.subheadline)
                            .foregroundColor(.white.opacity(0.7))
                            .padding(10)
                            .background(Color.black.opacity(0.28))
                            .clipShape(Circle())
                    }
                    .padding(12)
                }
                Spacer()
            }

            TrackpadSurface(
                sensitivity: client.sensitivity,
                onMove: { dx, dy in
                    client.queueMouseMove(dx: dx, dy: dy)
                },
                onScroll: { dx, dy in
                    client.sendScroll(dx: dx, dy: dy)
                },
                onButton: { btn, act in
                    client.sendMouseButton(btn, action: act)
                }
            )
            .clipShape(RoundedRectangle(cornerRadius: 22))
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var mouseButtonsBar: some View {
        HStack(spacing: 8) {
            Button {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                client.sendMouseButton("left", action: "click")
            } label: {
                Text("LPM")
                    .font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 13)
                    .background(Theme.card)
                    .overlay(RoundedRectangle(cornerRadius: 12).stroke(Theme.border, lineWidth: 1))
                    .cornerRadius(12)
            }

            Button {
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                dragLocked.toggle()
                client.sendMouseButton("left", action: dragLocked ? "down" : "up")
            } label: {
                Image(systemName: dragLocked ? "lock.fill" : "hand.draw")
                    .frame(width: 52)
                    .padding(.vertical, 13)
                    .background(dragLocked ? Theme.accent : Theme.card)
                    .foregroundColor(.white)
                    .overlay(RoundedRectangle(cornerRadius: 12).stroke(Theme.border, lineWidth: 1))
                    .cornerRadius(12)
            }

            Button {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                client.sendMouseButton("middle", action: "click")
            } label: {
                Text("Środkowy")
                    .font(.caption.weight(.semibold))
                    .frame(width: 78)
                    .padding(.vertical, 14)
                    .background(Theme.card)
                    .overlay(RoundedRectangle(cornerRadius: 12).stroke(Theme.border, lineWidth: 1))
                    .cornerRadius(12)
            }

            Button {
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                client.sendMouseButton("right", action: "click")
            } label: {
                Text("PPM")
                    .font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 13)
                    .background(Theme.card)
                    .overlay(RoundedRectangle(cornerRadius: 12).stroke(Theme.border, lineWidth: 1))
                    .cornerRadius(12)
            }
        }
        .foregroundColor(.white)
    }

    private var modifierAndKeyboardBar: some View {
        HStack(spacing: 6) {
            modButton("Ctrl", key: "ctrl")
            modButton("Alt", key: "alt")
            modButton("Shift", key: "shift")
            modButton("Win", key: "win")

            Spacer()

            Button {
                showTextSender.toggle()
            } label: {
                Image(systemName: "text.bubble")
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .background(showTextSender ? Theme.accent : Theme.cardAlt)
                    .foregroundColor(.white)
                    .cornerRadius(10)
            }

            Button {
                keyboardOpen.toggle()
            } label: {
                Image(systemName: keyboardOpen ? "keyboard.chevron.compact.down" : "keyboard")
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(keyboardOpen ? Theme.accent : Theme.accentSoft)
                    .foregroundColor(keyboardOpen ? .white : Theme.accent)
                    .cornerRadius(10)
            }
        }
    }

    private func modButton(_ title: String, key: String) -> some View {
        let on = activeMods.contains(key)
        return Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            if on {
                activeMods.remove(key)
                client.sendKey(key, action: "up")
            } else {
                activeMods.insert(key)
                client.sendKey(key, action: "down")
            }
        } label: {
            Text(title)
                .font(.caption.weight(.bold))
                .padding(.horizontal, 11)
                .padding(.vertical, 10)
                .background(on ? Theme.accent : Theme.card)
                .foregroundColor(.white)
                .overlay(RoundedRectangle(cornerRadius: 10).stroke(on ? Theme.accent : Theme.border, lineWidth: 1))
                .cornerRadius(10)
        }
    }

    private var specialKeysStrip: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(quickKeys, id: \.1) { item in
                    Button {
                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        if activeMods.isEmpty {
                            client.sendKey(item.1)
                        } else {
                            var combo = Array(activeMods)
                            combo.append(item.1)
                            client.sendCombo(combo)
                            clearMods()
                        }
                    } label: {
                        Text(item.0)
                            .font(.caption.weight(.semibold))
                            .padding(.horizontal, 12)
                            .padding(.vertical, 9)
                            .background(Theme.cardAlt)
                            .foregroundColor(.white)
                            .cornerRadius(9)
                    }
                }
            }
        }
    }

    private var trackpadSettingsSheet: some View {
        NavigationStack {
            Form {
                Section("Gładzik") {
                    VStack(alignment: .leading) {
                        Text("Czułość kursora: \(String(format: "%.2f", client.sensitivity))x")
                        Slider(value: $client.sensitivity, in: 0.5...4.0, step: 0.05)
                    }
                    VStack(alignment: .leading) {
                        Text("Prędkość przewijania: \(String(format: "%.2f", client.scrollSpeed))x")
                        Slider(value: $client.scrollSpeed, in: 0.3...2.5, step: 0.05)
                    }
                    Toggle("Naturalne przewijanie", isOn: $client.naturalScroll)
                }
                Section {
                    Button("Zwolnij zablokowane klawisze/mysz") {
                        clearMods()
                        dragLocked = false
                        client.releaseAllInputs()
                    }
                }
            }
            .navigationTitle("Ustawienia gładzika")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Gotowe") { showSettings = false }
                }
            }
        }
    }

    private func sendBufferedText() {
        guard !textBuffer.isEmpty else { return }
        client.sendText(textBuffer)
        textBuffer = ""
    }

    private func clearMods() {
        for mod in activeMods {
            client.sendKey(mod, action: "up")
        }
        activeMods.removeAll()
    }
}
