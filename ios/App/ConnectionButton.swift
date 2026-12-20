import SwiftUI

struct ConnectionButton: View {
    let connected: Bool
    let working: Bool
    let actionTitle: String
    let region: String
    let action: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var phase

    @Environment(\.dynamicTypeSize) private var textSize
    private var diameter: CGFloat { textSize.isAccessibilitySize ? 156 : 122 }
    private var glow: Color { connected ? .mint : .cyan }

    var body: some View {
        let animating = working && !reduceMotion && phase == .active
        TimelineView(.animation(minimumInterval: 1.0 / 30, paused: !animating)) { clock in
            let time = animating ? clock.date.timeIntervalSinceReferenceDate : 0
            ZStack {
                waves(time: time)
                    .accessibilityHidden(true)
                if !reduceMotion {
                    Circle().stroke(glow, lineWidth: 1.5)
                        .frame(width: diameter + 20, height: diameter + 20)
                        .keyframeAnimator(initialValue: 1.0, trigger: region + (connected ? "-on" : "-off")) { ring, progress in
                            ring.scaleEffect(1 + progress * 0.48).opacity(1 - progress)
                        } keyframes: { _ in
                            MoveKeyframe(0)
                            CubicKeyframe(1, duration: 0.65)
                        }
                        .allowsHitTesting(false)
                }
                Button(action: action) {
                    VStack(spacing: 7) {
                        Image(systemName: connected ? "checkmark.shield.fill" : "power")
                            .font(.system(size: 42, weight: .medium))
                            .contentTransition(reduceMotion ? .identity : .symbolEffect(.replace))
                            .accessibilityHidden(true)
                        Text(actionTitle).font(.subheadline.bold())
                            .dynamicTypeSize(...DynamicTypeSize.accessibility1)
                            .minimumScaleFactor(0.6).lineLimit(1)
                            .frame(maxWidth: diameter * 0.78)
                    }
                    .foregroundStyle(.white)
                    .frame(width: diameter, height: diameter)
                    .background {
                        Circle()
                            .fill(LinearGradient(colors: connected
                                ? [Color(red: 0, green: 0.65, blue: 0.53), Color(red: 0, green: 0.35, blue: 0.38)]
                                : [Color(red: 0.12, green: 0.57, blue: 1), Color(red: 0.12, green: 0.24, blue: 0.83)],
                                startPoint: .topLeading, endPoint: .bottomTrailing))
                            .overlay(Circle().strokeBorder(.white.opacity(0.38), lineWidth: 1.5))
                            .shadow(color: glow.opacity(0.45), radius: 24)
                    }
                    .contentShape(Circle())
                }
                .buttonStyle(PowerPress())
                .background {
                    ZStack {
                        Circle().fill(glow.opacity(0.10))
                        Circle().stroke(glow.opacity(0.28))
                        Circle().stroke(.white.opacity(0.35), style: StrokeStyle(lineWidth: 3, dash: [1, 7]))
                            .padding(-9)
                        if working {
                            Circle().trim(from: 0, to: 0.28)
                                .stroke(.white, style: StrokeStyle(lineWidth: 3, lineCap: .round))
                                .rotationEffect(.degrees(time.truncatingRemainder(dividingBy: 1.2) * 300))
                        }
                    }
                    .padding(-10)
                }
            }
        }
        .frame(height: diameter + 62)
        .animation(reduceMotion ? nil : .smooth(duration: 0.35), value: connected)
    }

    private func waves(time: TimeInterval) -> some View {
        Canvas { context, size in
            let offset = time.truncatingRemainder(dividingBy: 4) * .pi / 2
            for strand in 0..<32 {
                let fraction = Double(strand) / 31
                var path = Path()
                for column in 0...120 {
                    let x = Double(column) / 120
                    let angle = 2 * Double.pi * x + 1.9 * fraction + offset
                    let y = size.height / 2 + 38 * sin(angle) + (fraction - 0.5) * 64 * cos(x * 8 + offset)
                    let point = CGPoint(x: x * size.width, y: y)
                    if column == 0 { path.move(to: point) } else { path.addLine(to: point) }
                }
                let opacity = 0.08 + 0.28 * pow(1 - fraction, 3)
                context.stroke(path, with: .color(glow.opacity(opacity)), lineWidth: 0.8)
            }
        }
    }
}

private struct PowerPress: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .saturation(enabled ? 1 : 0.35)
            .opacity(enabled ? 1 : 0.72)
            .scaleEffect(configuration.isPressed && !reduceMotion ? 0.94 : 1)
            .brightness(configuration.isPressed ? 0.1 : 0)
            .animation(reduceMotion ? nil : .snappy(duration: 0.22), value: configuration.isPressed)
    }
}
