import AppKit

@main
struct MenuTests {
    @MainActor static func main() {
        for screen in [CGRect(x: 0, y: 0, width: 1470, height: 956),
                       CGRect(x: -1024, y: 100, width: 1024, height: 480),
                       CGRect(x: 0, y: -900, width: 1440, height: 900)] {
            for inset in [CGFloat(24), 33] {
                let visible = screen
                    .intersection(CGRect(x: screen.minX, y: screen.minY + 60,
                                         width: screen.width, height: screen.height - 60 - inset))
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
            let deadline = ContinuousClock.now + .seconds(5)
            while menu.connection.status.state == "loading" && ContinuousClock.now < deadline {
                await Task.yield()
            }
            precondition(menu.connection.status.regions?.count == 9)
            let actual = menu.connection.status
            let flags = ["eu-north-1": "🇸🇪", "eu-west-2": "🇬🇧", "eu-west-3": "🇫🇷",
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
            menu.connection.status = actual
            menu.render()
            print("Nine flags, inactive states and exit checks passed")
            var times = [Double]()
            for _ in 0..<20 {
                let start = ProcessInfo.processInfo.systemUptime
                menu.togglePanel()
                menu.panel.displayIfNeeded()
                times.append((ProcessInfo.processInfo.systemUptime - start) * 1000)
                precondition(menu.panel.isVisible)
                precondition(menu.panel.screen!.visibleFrame.contains(menu.panel.frame))
                menu.togglePanel()
                precondition(!menu.panel.isVisible)
            }
            print("Open through displayIfNeeded (ms), first", times[0], "median", times.sorted()[10], "max", times.max()!)
            menu.togglePanel()
            let original = menu.panel.frame
            menu.connection.status = Status(state: "error", region: nil,
                message: String(repeating: "Connection failed. ", count: 50), regions: menu.connection.status.regions)
            menu.panel.contentView?.layoutSubtreeIfNeeded()
            precondition(menu.panel.frame == original)
            menu.panel.cancelOperation(nil)
            precondition(!menu.panel.isVisible)
            app.terminate(nil)
        }
        app.run()
    }
}
