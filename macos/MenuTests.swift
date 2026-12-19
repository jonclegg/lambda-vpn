import AppKit
import Network

@main
struct MenuTests {
    @MainActor static func testProviders() throws {
        let suite = "LambdaVPN-tests-" + UUID().uuidString
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let connection = Connection(defaults: defaults)
        let previous = try JSONDecoder().decode(Status.self, from: Data("""
        {"state":"off","regions":{"eu-north-1":"Sweden","eu-west-2":"United Kingdom"}}
        """.utf8))
        connection.apply(previous)
        precondition(connection.providers == ["AWS"] && connection.visibleRegions.count == 2)
        let current = try JSONDecoder().decode(Status.self, from: Data("""
        {"state":"off","regions":{"eu-north-1":"Sweden","eu-west-2":"United Kingdom",
        "europe-north2":"Sweden","europe-west3":"Germany"},
        "providers":{"eu-north-1":"AWS","eu-west-2":"AWS",
        "europe-north2":"Google Cloud","europe-west3":"Google Cloud"}}
        """.utf8))
        connection.apply(current)
        precondition(connection.providers == ["AWS", "Google Cloud"])
        connection.selectProvider("Google Cloud")
        precondition(connection.selection == "europe-north2")
        precondition(connection.visibleRegions.map(\.key) == ["europe-west3", "europe-north2"])
        connection.select("eu-west-2")
        precondition(connection.selection == "europe-north2")
        connection.select("europe-west3")
        let restored = Connection(defaults: defaults)
        restored.apply(current)
        precondition(restored.provider == "Google Cloud" && restored.country == "Germany")
        restored.selectProvider("AWS")
        precondition(restored.selection == "eu-north-1")
        restored.command = "connect"
        restored.selectProvider("Google Cloud")
        precondition(restored.selection == "eu-north-1")
        restored.command = nil
        for state in ["connecting", "on", "blocked"] {
            restored.apply(Status(state: state, region: "europe-north2", message: nil,
                                  regions: current.regions, providers: current.providers))
            restored.selectProvider("AWS")
            restored.select("europe-west3")
            precondition(restored.provider == "Google Cloud" && restored.country == "Sweden")
            precondition(restored.flag == (state == "on" ? "🇸🇪" : nil))
        }
        restored.apply(current)
        precondition(restored.provider == "Google Cloud" && restored.selection == "europe-north2")
        restored.apply(previous)
        precondition(restored.provider == "AWS" && restored.selection == "eu-north-1")
        print("Provider selection, filtering, persistence and live status passed")
    }

    @MainActor static func testLatency() async throws {
        precondition(Connection.fastestRegion(in: [:]) == nil)
        precondition(Connection.fastestRegion(in: ["a": 120, "b": 40, "c": 61]) == "b")
        precondition(Connection.fastestRegion(in: ["c": 40, "b": 40]) == "b")
        let suite = "LambdaVPN-tests-" + UUID().uuidString
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let connection = Connection(defaults: defaults)
        let status = try JSONDecoder().decode(Status.self, from: Data("""
        {"state":"off","regions":{"eu-north-1":"Sweden","eu-west-2":"United Kingdom","europe-north2":"Sweden"},
         "providers":{"europe-north2":"Google Cloud"},
         "hosts":{"eu-west-2":"127.0.0.1","europe-north2":"127.0.0.1"}}
        """.utf8))
        connection.apply(status)
        precondition(connection.canMeasure && connection.latency == nil)
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        let listener = try NWListener(using: parameters)
        listener.newConnectionHandler = { accepted in
            accepted.start(queue: .main)
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) { accepted.cancel() }
        }
        listener.start(queue: .main)
        defer { listener.cancel() }
        let deadline = ContinuousClock.now + .seconds(6)
        while (listener.port?.rawValue ?? 0) == 0 && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        guard let port = listener.port, port.rawValue > 0 else { fatalError("Loopback listener failed") }
        connection.testLatency(port: port)
        precondition(connection.measuring && connection.fastest == nil)
        connection.selectProvider("Google Cloud")
        precondition(!connection.measuring && connection.latency == nil)
        connection.selectProvider("AWS")
        connection.testLatency(port: port)
        while connection.measuring && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        precondition(connection.latency?.count == 1 && connection.fastest == "eu-west-2")
        precondition(connection.selection == "eu-north-1" && !connection.active)
        connection.select(connection.fastest!)
        precondition(connection.selection == "eu-west-2" && !connection.active)
        connection.apply(Status(state: "on", region: "eu-west-2", message: nil, regions: status.regions,
                                providers: status.providers, hosts: status.hosts))
        connection.testLatency(port: port)
        precondition(!connection.canMeasure && !connection.measuring && connection.latency == nil)
        print("Loopback latency, explicit selection, cancellation and connected state passed")
    }

    @MainActor static func main() throws {
        try testProviders()
        for screen in [CGRect(x: 0, y: 0, width: 1470, height: 956),
                       CGRect(x: -1024, y: 100, width: 1024, height: 480),
                       CGRect(x: 0, y: -900, width: 1440, height: 900)] {
            for inset in [CGFloat(24), 33] {
                let visible = screen
                    .intersection(CGRect(x: screen.minX, y: screen.minY + 60,
                                         width: screen.width, height: screen.height - 60 - inset))
                let unplaced = menuFrame(anchor: CGRect(x: screen.minX, y: screen.minY, width: 42, height: 24),
                                         screen: screen, visible: visible, topInset: inset)
                precondition(visible.contains(unplaced) && unplaced.height > 250)
                for x in [screen.minX, screen.midX, screen.maxX - 10] {
                    let anchor = CGRect(x: x, y: screen.maxY - 24, width: 42, height: 24)
                    for workArea in [visible, screen] {
                        let frame = menuFrame(anchor: anchor, screen: screen, visible: workArea, topInset: inset)
                        precondition(workArea.contains(frame))
                        precondition(frame.maxY <= screen.maxY - inset - 6)
                        precondition(frame.maxY <= anchor.minY - 6)
                    }
                }
            }
        }
        print("36 menu positions passed")
        let app = NSApplication.shared
        let menu = Menu()
        app.setActivationPolicy(.accessory)
        app.delegate = menu
        Task { @MainActor in
            do { try await testLatency() } catch { fatalError("Latency test failed: \(error)") }
            let deadline = ContinuousClock.now + .seconds(5)
            while menu.connection.status.state == "loading" && ContinuousClock.now < deadline {
                await Task.yield()
            }
            let actual = menu.connection.status
            precondition(actual.regions?.isEmpty == false)
            precondition(!menu.connection.visibleRegions.isEmpty)
            let flags = ["eu-north-1": "🇸🇪", "europe-north2": "🇸🇪", "eu-west-2": "🇬🇧", "eu-west-3": "🇫🇷",
                         "eu-central-1": "🇩🇪", "ca-central-1": "🇨🇦", "us-east-1": "🇺🇸",
                         "ap-northeast-1": "🇯🇵", "ap-southeast-1": "🇸🇬", "ap-southeast-2": "🇦🇺"]
            for (region, flag) in flags {
                menu.connection.status = Status(state: "on", region: region, message: nil, regions: actual.regions)
                menu.render()
                precondition(menu.item.button?.title == "VPN " + flag)
                precondition(menu.item.button?.image == nil)
            }
            menu.connection.command = "disconnect"
            precondition(menu.connection.flag == nil)
            menu.connection.command = nil
            for state in ["off", "connecting", "error", "blocked", "unavailable"] {
                menu.connection.status = Status(state: state, region: "eu-north-1", message: nil, regions: actual.regions)
                menu.render()
                precondition(menu.connection.flag == nil && menu.item.button?.title == " VPN")
            }
            precondition(Connection.describeExit("ip=ignored\nloc=SE\n", region: "eu-north-1").hasPrefix("HTTPS exit"))
            precondition(Connection.describeExit("loc=US", region: "eu-north-1").hasPrefix("Unexpected"))
            precondition(Connection.describeExit("loc=?", region: "eu-north-1").hasPrefix("Couldn’t"))
            var combined = actual.regions!
            combined["europe-north2"] = "Sweden"
            var providers = actual.providers ?? [:]
            providers["europe-north2"] = "Google Cloud"
            menu.connection.status = Status(state: "off", region: nil, message: nil,
                                            regions: combined, providers: providers)
            menu.render()
            print("Ten flags, inactive states and exit checks passed")
            var times = [Double]()
            for _ in 0..<20 {
                let start = ProcessInfo.processInfo.systemUptime
                menu.togglePanel()
                menu.panel.displayIfNeeded()
                times.append((ProcessInfo.processInfo.systemUptime - start) * 1000)
                precondition(menu.panel.isVisible)
                guard let screen = menu.panel.screen, screen.visibleFrame.contains(menu.panel.frame) else { fatalError("Unexpected panel frame \(menu.panel.frame), visible screens \(NSScreen.screens.map { $0.visibleFrame })") }
                menu.togglePanel()
                precondition(!menu.panel.isVisible)
            }
            print("Open through displayIfNeeded (ms), first", times[0], "median", times.sorted()[10], "max", times.max()!)
            menu.togglePanel()
            if menu.connection.providers.count > 1 {
                let top = menu.panel.frame.maxY
                menu.connection.selectProvider("Google Cloud")
                precondition(menu.panel.frame.height <= min(484, 228 + CGFloat(menu.connection.visibleRegions.count) * 35) && menu.panel.frame.maxY == top)
                menu.connection.selectProvider("AWS")
                precondition(menu.panel.frame.maxY == top)
            }
            let original = menu.panel.frame
            menu.connection.status = Status(state: "error", region: nil,
                message: String(repeating: "Connection failed. ", count: 50), regions: menu.connection.status.regions)
            menu.panel.contentView?.layoutSubtreeIfNeeded()
            precondition(menu.panel.frame == original)
            menu.panel.cancelOperation(nil)
            precondition(!menu.panel.isVisible)
            for _ in 0..<2 {
                menu.togglePanel()
                precondition(menu.panel.isVisible)
                menu.showAbout()
                let limit = ContinuousClock.now + .seconds(3)
                while (app.keyWindow?.isVisible != true || app.keyWindow === menu.panel || !app.isActive || menu.panel.isVisible) && ContinuousClock.now < limit {
                    try? await Task.sleep(for: .milliseconds(20))
                }
                guard let about = app.keyWindow, about !== menu.panel, about.isVisible,
                      app.isActive, !menu.panel.isVisible else {
                    fatalError("About window did not take focus")
                }
                about.close()
            }
            print("About opened in front, closed and reopened")
            app.terminate(nil)
        }
        app.run()
    }
}
