import SwiftUI
import UIKit

struct TrackpadSurface: UIViewRepresentable {
    var sensitivity: Double
    var onMove: (Double, Double) -> Void
    var onScroll: (Double, Double) -> Void
    var onButton: (String, String) -> Void

    func makeUIView(context: Context) -> TouchPadUIView {
        let view = TouchPadUIView()
        view.backgroundColor = .clear
        view.isMultipleTouchEnabled = true
        view.isExclusiveTouch = true
        view.sensitivity = sensitivity
        view.onMove = onMove
        view.onScroll = onScroll
        view.onButton = onButton
        return view
    }

    func updateUIView(_ uiView: TouchPadUIView, context: Context) {
        uiView.sensitivity = sensitivity
        uiView.onMove = onMove
        uiView.onScroll = onScroll
        uiView.onButton = onButton
    }

    final class TouchPadUIView: UIView {
        var sensitivity: Double = 1.65
        var onMove: ((Double, Double) -> Void)?
        var onScroll: ((Double, Double) -> Void)?
        var onButton: ((String, String) -> Void)?

        private var activeTouches = Set<UITouch>()
        private var startTime: TimeInterval = 0
        private var maxTouchCount = 0
        private var totalMove: CGFloat = 0
        private var lastCentroid: CGPoint = .zero
        private var lastTapEndTime: TimeInterval = 0
        private var draggingFromDoubleTap = false
        private let lightHaptic = UIImpactFeedbackGenerator(style: .light)
        private let medHaptic = UIImpactFeedbackGenerator(style: .medium)

        private var dotLayer: CALayer = {
            let l = CALayer()
            l.bounds = CGRect(x: 0, y: 0, width: 64, height: 64)
            l.cornerRadius = 32
            l.backgroundColor = UIColor(red: 0.26, green: 0.56, blue: 1.0, alpha: 0.22).cgColor
            l.borderColor = UIColor(red: 0.45, green: 0.72, blue: 1.0, alpha: 0.45).cgColor
            l.borderWidth = 1.5
            l.isHidden = true
            return l
        }()

        override init(frame: CGRect) {
            super.init(frame: frame)
            layer.addSublayer(dotLayer)
        }

        required init?(coder: NSCoder) {
            super.init(coder: coder)
            layer.addSublayer(dotLayer)
        }

        private func centroid(of touches: Set<UITouch>) -> CGPoint {
            guard !touches.isEmpty else { return .zero }
            var sx: CGFloat = 0
            var sy: CGFloat = 0
            for t in touches {
                let p = t.location(in: self)
                sx += p.x
                sy += p.y
            }
            return CGPoint(x: sx / CGFloat(touches.count), y: sy / CGFloat(touches.count))
        }

        private func moveDot(to point: CGPoint, visible: Bool) {
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            dotLayer.isHidden = !visible
            dotLayer.position = point
            CATransaction.commit()
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            let wasEmpty = activeTouches.isEmpty
            activeTouches.formUnion(touches)
            if wasEmpty {
                startTime = ProcessInfo.processInfo.systemUptime
                maxTouchCount = activeTouches.count
                totalMove = 0
                if activeTouches.count == 1 && (startTime - lastTapEndTime) < 0.26 {
                    draggingFromDoubleTap = true
                    onButton?("left", "down")
                    lightHaptic.impactOccurred()
                }
            } else {
                maxTouchCount = max(maxTouchCount, activeTouches.count)
                if draggingFromDoubleTap && activeTouches.count > 1 {
                    draggingFromDoubleTap = false
                    onButton?("left", "up")
                }
            }
            lastCentroid = centroid(of: activeTouches)
            moveDot(to: lastCentroid, visible: true)
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
            guard !activeTouches.isEmpty else { return }
            let cur = centroid(of: activeTouches)
            let dx = cur.x - lastCentroid.x
            let dy = cur.y - lastCentroid.y
            lastCentroid = cur
            totalMove += hypot(dx, dy)
            moveDot(to: cur, visible: true)

            if activeTouches.count == 1 {
                let speed = Double(hypot(dx, dy))
                let boost = 1.0 + min(speed, 18.0) * 0.045
                onMove?(Double(dx) * sensitivity * boost, Double(dy) * sensitivity * boost)
            } else if activeTouches.count >= 2 {
                onScroll?(Double(dx) * 4.5, Double(dy) * 5.5)
            }
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            activeTouches.subtract(touches)
            if !activeTouches.isEmpty {
                lastCentroid = centroid(of: activeTouches)
                moveDot(to: lastCentroid, visible: true)
                return
            }
            moveDot(to: lastCentroid, visible: false)
            let elapsed = ProcessInfo.processInfo.systemUptime - startTime
            if draggingFromDoubleTap {
                draggingFromDoubleTap = false
                onButton?("left", "up")
                lastTapEndTime = 0
                return
            }
            if maxTouchCount == 1 && elapsed < 0.24 && totalMove < 9 {
                onButton?("left", "click")
                lightHaptic.impactOccurred()
                lastTapEndTime = ProcessInfo.processInfo.systemUptime
            } else if maxTouchCount == 2 && elapsed < 0.28 && totalMove < 14 {
                onButton?("right", "click")
                medHaptic.impactOccurred()
                lastTapEndTime = 0
            } else {
                lastTapEndTime = 0
            }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            activeTouches.subtract(touches)
            if activeTouches.isEmpty {
                moveDot(to: lastCentroid, visible: false)
                if draggingFromDoubleTap {
                    draggingFromDoubleTap = false
                    onButton?("left", "up")
                }
                lastTapEndTime = 0
            }
        }
    }
}
