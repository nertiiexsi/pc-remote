import SwiftUI
import UIKit

struct ScreenView: View {
    @EnvironmentObject var client: RemoteClient
    var isTabActive: Bool

    @State private var directTouchMode = true
    @State private var keyboardOpen = false
    @State private var controlsExpanded = true
    @State private var dragLocked = false

    @State private var zoom: CGFloat = 1.0
    @State private var baseZoom: CGFloat = 1.0
    @State private var pan: CGSize = .zero
    @State private var basePan: CGSize = .zero
    @State private var lastDrag: CGPoint?

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            HiddenKeyboardView(
                isActive: $keyboardOpen,
                onText: { client.sendText($0) },
                onKey: { client.sendKey($0) }
            )
            .frame(width: 1, height: 1)

            GeometryReader { geo in
                ZStack {
                    if let img = client.screenImage {
                        let fit = aspectFitSize(imageSize: img.size, container: geo.size)
                        Image(uiImage: img)
                            .resizable()
                            .interpolation(.high)
                            .frame(width: fit.width, height: fit.height)
                            .scaleEffect(zoom)
                            .offset(pan)
                            .position(x: geo.size.width / 2, y: geo.size.height / 2)
                            .allowsHitTesting(false)

                        Color.clear
                            .contentShape(Rectangle())
                            .gesture(screenDragGesture(fit: fit, container: geo.size))
                            .simultaneousGesture(pinchGesture(fit: fit, container: geo.size))
                            .onTapGesture(count: 2, coordinateSpace: .named("screenArea")) { location in
                                if directTouchMode {
                                    let norm = normalize(point: location, fit: fit, container: geo.size)
                                    client.sendMouseAbsolute(nx: norm.x, ny: norm.y)
                                    client.sendMouseButton("left", action: "dblclick")
                                } else {
                                    withAnimation(.easeOut(duration: 0.2)) {
                                        zoom = zoom > 1.5 ? 1.0 : 2.2
                                        pan = .zero
                                        basePan = .zero
                                        baseZoom = zoom
                                    }
                                }
                            }
                            .onTapGesture(count: 1, coordinateSpace: .named("screenArea")) { location in
                                if directTouchMode {
                                    let norm = normalize(point: location, fit: fit, container: geo.size)
                                    client.sendMouseAbsolute(nx: norm.x, ny: norm.y)
                                    client.sendMouseButton("left", action: "click")
                                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                } else {
                                    client.sendMouseButton("left", action: "click")
                                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                }
                            }
                            .onLongPressGesture(minimumDuration: 0.45) {
                                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                                client.sendMouseButton("right", action: "click")
                            }
                    } else {
                        VStack(spacing: 12) {
                            ProgressView()
                                .tint(Theme.accent)
                            Text(client.state == .connected ? "Pobieranie obrazu z komputera..." : "Brak połączenia z komputerem")
                                .font(.subheadline)
                                .foregroundColor(.secondary)
                        }
                    }

                    VStack {
                        Spacer()
                        if controlsExpanded {
                            floatingToolbar
                        } else {
                            HStack {
                                Spacer()
                                Button {
                                    withAnimation(.spring(response: 0.25)) {
                                        controlsExpanded = true
                                    }
                                } label: {
                                    Image(systemName: "slider.horizontal.3")
                                        .padding(12)
                                        .background(Color.black.opacity(0.68))
                                        .foregroundColor(.white)
                                        .clipShape(Circle())
                                }
                                .padding(.trailing, 14)
                                .padding(.bottom, 12)
                            }
                        }
                    }
                }
                .coordinateSpace(name: "screenArea")
                .clipped()
            }
        }
        .onAppear {
            if isTabActive {
                client.setStreamActive(true)
            }
        }
        .onChange(of: isTabActive) { active in
            client.setStreamActive(active)
            if !active && dragLocked {
                dragLocked = false
                client.sendMouseButton("left", action: "up")
            }
        }
        .onDisappear {
            client.setStreamActive(false)
            if dragLocked {
                dragLocked = false
                client.sendMouseButton("left", action: "up")
            }
        }
    }

    private func aspectFitSize(imageSize: CGSize, container: CGSize) -> CGSize {
        guard imageSize.width > 0, imageSize.height > 0, container.width > 0, container.height > 0 else {
            return container
        }
        let scale = min(container.width / imageSize.width, container.height / imageSize.height)
        return CGSize(width: imageSize.width * scale, height: imageSize.height * scale)
    }

    private func normalize(point: CGPoint, fit: CGSize, container: CGSize) -> CGPoint {
        let cx = container.width / 2
        let cy = container.height / 2
        let nx = ((point.x - cx - pan.width) / max(1, fit.width * zoom)) + 0.5
        let ny = ((point.y - cy - pan.height) / max(1, fit.height * zoom)) + 0.5
        return CGPoint(x: max(0, min(1, nx)), y: max(0, min(1, ny)))
    }

    private func clampPan(_ value: CGSize, fit: CGSize, container: CGSize, scale: CGFloat) -> CGSize {
        let maxX = max(0, (fit.width * scale - container.width) / 2)
        let maxY = max(0, (fit.height * scale - container.height) / 2)
        return CGSize(
            width: max(-maxX, min(maxX, value.width)),
            height: max(-maxY, min(maxY, value.height))
        )
    }

    private func pinchGesture(fit: CGSize, container: CGSize) -> some Gesture {
        MagnificationGesture()
            .onChanged { value in
                let next = max(1.0, min(5.0, baseZoom * value))
                zoom = next
                pan = clampPan(pan, fit: fit, container: container, scale: next)
            }
            .onEnded { _ in
                baseZoom = zoom
                if zoom <= 1.02 {
                    withAnimation(.easeOut(duration: 0.15)) {
                        zoom = 1.0
                        baseZoom = 1.0
                        pan = .zero
                        basePan = .zero
                    }
                } else {
                    basePan = pan
                }
            }
    }

    private func screenDragGesture(fit: CGSize, container: CGSize) -> some Gesture {
        DragGesture(minimumDistance: 6)
            .onChanged { value in
                if !directTouchMode {
                    if let prev = lastDrag {
                        let dx = Double(value.location.x - prev.x) * client.sensitivity * 1.15
                        let dy = Double(value.location.y - prev.y) * client.sensitivity * 1.15
                        client.queueMouseMove(dx: dx, dy: dy)
                    }
                    lastDrag = value.location
                } else if dragLocked {
                    let norm = normalize(point: value.location, fit: fit, container: container)
                    client.sendMouseAbsolute(nx: norm.x, ny: norm.y)
                } else if zoom > 1.01 {
                    let next = CGSize(width: basePan.width + value.translation.width, height: basePan.height + value.translation.height)
                    pan = clampPan(next, fit: fit, container: container, scale: zoom)
                }
            }
            .onEnded { _ in
                lastDrag = nil
                basePan = pan
            }
    }

    private var floatingToolbar: some View {
        VStack(spacing: 8) {
            if keyboardOpen {
                HStack(spacing: 6) {
                    miniKey("Esc", "esc")
                    miniKey("Tab", "tab")
                    miniKey("⌫", "backspace")
                    miniKey("↵", "enter")
                    miniKey("Del", "delete")
                    miniCombo("Ctrl+C", ["ctrl", "c"])
                    miniCombo("Ctrl+V", ["ctrl", "v"])
                    miniCombo("Alt+Tab", ["alt", "tab"])
                }
                .padding(.horizontal, 10)
            }

            HStack(spacing: 8) {
                Button {
                    directTouchMode.toggle()
                } label: {
                    Image(systemName: directTouchMode ? "hand.tap.fill" : "cursorarrow.motionlines")
                        .font(.subheadline)
                        .padding(9)
                        .background(directTouchMode ? Theme.accent : Color.white.opacity(0.14))
                        .foregroundColor(.white)
                        .clipShape(Circle())
                }

                Button {
                    client.sendMouseButton("right", action: "click")
                    UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                } label: {
                    Text("PPM")
                        .font(.caption.weight(.bold))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 8)
                        .background(Color.white.opacity(0.14))
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }

                Button {
                    dragLocked.toggle()
                    client.sendMouseButton("left", action: dragLocked ? "down" : "up")
                } label: {
                    Image(systemName: dragLocked ? "lock.fill" : "hand.draw")
                        .font(.subheadline)
                        .padding(9)
                        .background(dragLocked ? Theme.accent : Color.white.opacity(0.14))
                        .foregroundColor(.white)
                        .clipShape(Circle())
                }

                Button {
                    keyboardOpen.toggle()
                } label: {
                    Image(systemName: keyboardOpen ? "keyboard.chevron.compact.down" : "keyboard")
                        .font(.subheadline)
                        .padding(9)
                        .background(keyboardOpen ? Theme.accent : Color.white.opacity(0.14))
                        .foregroundColor(.white)
                        .clipShape(Circle())
                }

                Menu {
                    if client.monitors.count > 1 {
                        Section("Monitor") {
                            ForEach(client.monitors) { mon in
                                Button {
                                    client.selectedMonitor = mon.index
                                    client.sendStreamConfig()
                                } label: {
                                    Label(mon.label, systemImage: client.selectedMonitor == mon.index ? "checkmark" : "display")
                                }
                            }
                            Button {
                                client.selectedMonitor = -1
                                client.sendStreamConfig()
                            } label: {
                                Label("Wszystkie ekrany", systemImage: client.selectedMonitor == -1 ? "checkmark" : "rectangle.split.2x1")
                            }
                        }
                    }
                    Section("Jakość obrazu") {
                        ForEach(StreamPreset.allCases) { preset in
                            Button {
                                client.streamPreset = preset
                                client.sendStreamConfig()
                            } label: {
                                Label("\(preset.rawValue) (\(preset.fps) fps)", systemImage: client.streamPreset == preset ? "checkmark" : "speedometer")
                            }
                        }
                    }
                    if zoom > 1.05 {
                        Button("Resetuj zoom") {
                            withAnimation(.easeOut(duration: 0.2)) {
                                zoom = 1.0
                                baseZoom = 1.0
                                pan = .zero
                                basePan = .zero
                            }
                        }
                    }
                } label: {
                    Image(systemName: "gearshape.fill")
                        .font(.subheadline)
                        .padding(9)
                        .background(Color.white.opacity(0.14))
                        .foregroundColor(.white)
                        .clipShape(Circle())
                }

                Button {
                    withAnimation(.spring(response: 0.25)) {
                        controlsExpanded = false
                    }
                } label: {
                    Image(systemName: "chevron.down")
                        .font(.caption.weight(.bold))
                        .padding(9)
                        .background(Color.white.opacity(0.14))
                        .foregroundColor(.white)
                        .clipShape(Circle())
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(Color.black.opacity(0.72))
            .overlay(RoundedRectangle(cornerRadius: 22).stroke(Color.white.opacity(0.14), lineWidth: 1))
            .cornerRadius(22)
        }
        .padding(.bottom, 10)
    }

    private func miniKey(_ label: String, _ key: String) -> some View {
        Button {
            client.sendKey(key)
        } label: {
            Text(label)
                .font(.caption2.weight(.bold))
                .padding(.horizontal, 8)
                .padding(.vertical, 6)
                .background(Color.black.opacity(0.74))
                .foregroundColor(.white)
                .cornerRadius(7)
        }
    }

    private func miniCombo(_ label: String, _ keys: [String]) -> some View {
        Button {
            client.sendCombo(keys)
        } label: {
            Text(label)
                .font(.caption2.weight(.bold))
                .padding(.horizontal, 8)
                .padding(.vertical, 6)
                .background(Theme.accent.opacity(0.82))
                .foregroundColor(.white)
                .cornerRadius(7)
        }
    }
}
