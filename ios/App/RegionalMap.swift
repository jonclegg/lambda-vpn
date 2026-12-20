import SwiftUI

struct ExitRegion: Equatable {
    let name: String
    let longitude: Double
    let latitude: Double

    init(_ name: String, _ longitude: Double, _ latitude: Double) {
        self.name = name
        self.longitude = longitude
        self.latitude = latitude
    }

    // Representative regional centers, not individual server addresses.
    static let centers: [String: ExitRegion] = [
        "ap-southeast-2": .init("Sydney", 151.2, -33.87),
        "australia-southeast1": .init("Sydney", 151.2, -33.87),
        "ca-central-1": .init("Montréal", -73.57, 45.5),
        "northamerica-northeast1": .init("Montréal", -73.57, 45.5),
        "eu-west-3": .init("Paris", 2.35, 48.86),
        "europe-west9": .init("Paris", 2.35, 48.86),
        "eu-central-1": .init("Frankfurt", 8.68, 50.11),
        "europe-west3": .init("Frankfurt", 8.68, 50.11),
        "ap-northeast-1": .init("Tokyo", 139.69, 35.68),
        "asia-northeast1": .init("Tokyo", 139.69, 35.68),
        "ap-southeast-1": .init("Singapore", 103.82, 1.35),
        "asia-southeast1": .init("Singapore", 103.82, 1.35),
        "eu-north-1": .init("Stockholm", 18.07, 59.33),
        "europe-north2": .init("Stockholm", 18.07, 59.33),
        "eu-west-2": .init("London", -0.13, 51.51),
        "europe-west2": .init("London", -0.13, 51.51),
        "us-east-1": .init("Northern Virginia", -77.49, 39.04),
        "us-east4": .init("Northern Virginia", -77.49, 39.04)
    ]

    func point(for other: ExitRegion, in size: CGSize) -> CGPoint {
        let scale = min(20, max(13, size.width / 31))
        return CGPoint(x: size.width / 2 + (other.longitude - longitude) * scale * cos(latitude * .pi / 180),
                       y: size.height / 2 - (other.latitude - latitude) * scale)
    }
}

struct RegionalMap: View {
    let region: String
    let choices: [String]
    let connected: Bool
    let locked: Bool
    let select: (String) -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme

    static let coastline: Path = {
        guard let file = Bundle.main.url(forResource: "Coastlines", withExtension: "json"),
              let data = try? Data(contentsOf: file),
              let rings = try? JSONDecoder().decode([[CGPoint]].self, from: data) else {
            preconditionFailure("Missing or invalid bundled coastlines")
        }
        return Path { path in
            for ring in rings {
                path.addLines(ring)
                path.closeSubpath()
            }
        }
    }()

    var body: some View {
        GeometryReader { geometry in
            if let center = ExitRegion.centers[region] {
                let size = geometry.size
                ZStack {
                    Canvas { context, size in
                        let origin = center.point(for: ExitRegion("", 0, 0), in: size)
                        let unit = center.point(for: ExitRegion("", 1, 1), in: size)
                        let transform = CGAffineTransform(a: unit.x - origin.x, b: 0, c: 0,
                                                         d: unit.y - origin.y, tx: origin.x, ty: origin.y)
                        let land = Self.coastline.applying(transform)
                        context.fill(land, with: .color(scheme == .dark ? Color(red: 0.16, green: 0.26, blue: 0.32) :
                            Color(red: 1, green: 0.99, blue: 0.95)))
                        context.stroke(land, with: .color(.secondary.opacity(0.35)), lineWidth: 1)
                        var grid = Path()
                        for step in stride(from: 0.0, through: max(size.width, size.height), by: 48) {
                            grid.move(to: CGPoint(x: step, y: 0))
                            grid.addLine(to: CGPoint(x: step, y: size.height))
                            grid.move(to: CGPoint(x: 0, y: step))
                            grid.addLine(to: CGPoint(x: size.width, y: step))
                        }
                        context.stroke(grid, with: .color(.secondary.opacity(0.12)), lineWidth: 0.7)
                    }
                    ForEach(choices, id: \.self) { key in
                        if key != region, let destination = ExitRegion.centers[key] {
                            let point = center.point(for: destination, in: size)
                            if point.x > 15 && point.x < size.width - 15 && point.y > 80 && point.y < size.height - 55 {
                                Button { select(key) } label: {
                                    Circle().fill(Color(red: 0.12, green: 0.26, blue: 0.39))
                                        .overlay(Circle().stroke(.white, lineWidth: 2))
                                        .frame(width: 13, height: 13)
                                        .shadow(color: .black.opacity(0.2), radius: 3, y: 2)
                                        .frame(width: 44, height: 44).contentShape(Circle())
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel(destination.name)
                                .disabled(locked)
                                .position(point)
                            }
                        }
                    }
                    let accent = connected ? Color(red: 0.05, green: 0.62, blue: 0.42) :
                        Color(red: 0.96, green: 0.3, blue: 0.13)
                    Circle().fill(accent.opacity(0.20)).frame(width: 46, height: 46)
                        .overlay(Circle().fill(accent).frame(width: 21, height: 21)
                            .overlay(Circle().stroke(.white, lineWidth: 2.5)))
                        .animation(reduceMotion ? nil : .easeInOut(duration: 0.25), value: connected)
                        .allowsHitTesting(false)
                    Text(center.name).font(.headline)
                        .shadow(color: scheme == .dark ? .black : .white, radius: 2)
                        .offset(y: center.name == "London" ? -42 : 42)
                        .allowsHitTesting(false)
                }
                .id(center.name)
                .transition(reduceMotion ? .identity : .opacity)
                .animation(reduceMotion ? nil : .easeInOut(duration: 0.27), value: region)
            } else {
                Text(region).font(.headline).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .clipped()
        .allowsHitTesting(!locked)
    }
}
