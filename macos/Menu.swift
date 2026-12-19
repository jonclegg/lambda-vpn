import SwiftUI
import AppKit
import Darwin
import Network

struct Status: Decodable, Sendable, Equatable {
    let state: String
    let region: String?
    let message: String?
    let regions: [String: String]?
    var providers: [String: String]? = nil
    var hosts: [String: String]? = nil

    func provider(for region: String) -> String {
        providers?[region] ?? "AWS"
    }
}

func request(_ action: String, region: String) throws -> Status {
    let descriptor = socket(AF_UNIX, SOCK_STREAM, 0)
    guard descriptor >= 0 else { throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno)) }
    defer { close(descriptor) }
    var timeout = timeval(tv_sec: 10, tv_usec: 0)
    for option in [SO_RCVTIMEO, SO_SNDTIMEO] {
        guard setsockopt(descriptor, SOL_SOCKET, option, &timeout, socklen_t(MemoryLayout.size(ofValue: timeout))) == 0
        else { throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno)) }
    }
    var address = sockaddr_un()
    address.sun_family = sa_family_t(AF_UNIX)
    address.sun_len = UInt8(MemoryLayout.size(ofValue: address))
    withUnsafeMutableBytes(of: &address.sun_path) { path in
        path.copyBytes(from: "/var/run/lambda-vpn.sock".utf8CString.map { UInt8(bitPattern: $0) })
    }
    let result = withUnsafePointer(to: &address) {
        $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
            connect(descriptor, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
        }
    }
    guard result == 0 else { throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno)) }
    let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: false)
    var payload = try JSONEncoder().encode(["action": action, "region": region])
    payload.append(10)
    try handle.write(contentsOf: payload)
    var response = Data()
    while response.count < 65536 {
        guard let part = try handle.read(upToCount: 4096), !part.isEmpty else { break }
        response.append(part)
        if response.last == 10 { break }
    }
    return try JSONDecoder().decode(Status.self, from: response)
}

private struct Location {
    let code: String
    let city: String
    var flag: String {
        String(String.UnicodeScalarView(code.unicodeScalars.map { UnicodeScalar(0x1F1E6 + $0.value - 65)! }))
    }
}

private let locations = [
    "eu-north-1": Location(code: "SE", city: "Stockholm"),
    "eu-west-2": Location(code: "GB", city: "London"),
    "eu-west-3": Location(code: "FR", city: "Paris"),
    "eu-central-1": Location(code: "DE", city: "Frankfurt"),
    "ca-central-1": Location(code: "CA", city: "Central Canada"),
    "us-east-1": Location(code: "US", city: "Northern Virginia"),
    "ap-northeast-1": Location(code: "JP", city: "Tokyo"),
    "ap-southeast-1": Location(code: "SG", city: "Singapore"),
    "ap-southeast-2": Location(code: "AU", city: "Sydney"),
    "europe-north2": Location(code: "SE", city: "Stockholm"),
    "europe-west2": Location(code: "GB", city: "London"),
    "europe-west9": Location(code: "FR", city: "Paris"),
    "europe-west3": Location(code: "DE", city: "Frankfurt"),
    "northamerica-northeast1": Location(code: "CA", city: "Montréal"),
    "us-east4": Location(code: "US", city: "Northern Virginia"),
    "asia-northeast1": Location(code: "JP", city: "Tokyo"),
    "asia-southeast1": Location(code: "SG", city: "Singapore"),
    "australia-southeast1": Location(code: "AU", city: "Sydney")
]

@MainActor
final class Connection: ObservableObject {
    @Published var status = Status(state: "loading", region: nil, message: nil, regions: nil)
    @Published private(set) var selection: String
    private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        selection = defaults.string(forKey: "region") ?? "eu-north-1"
    }

    @Published var command: String? {
        didSet { refreshIcon?() }
    }
    @Published private(set) var checkResult: String?
    private var check: Task<Void, Never>?
    var connected: Bool { status.state == "on" && command == nil }
    var flag: String? { connected ? status.region.flatMap { locations[$0]?.flag } : nil }

    @Published private(set) var measuring = false
    @Published private(set) var latency: [String: Int]?
    private var probes: [String: NWConnection] = [:]
    private var timeout: Task<Void, Never>?

    var canMeasure: Bool {
        status.state == "off" && command == nil && visibleRegions.contains { status.hosts?[$0.key] != nil }
    }

    var fastest: String? {
        guard canMeasure, !measuring, let latency else { return nil }
        return Self.fastestRegion(in: latency)
    }

    static func fastestRegion(in latency: [String: Int]) -> String? {
        latency.min { ($0.value, $0.key) < ($1.value, $1.key) }?.key
    }

    func testLatency(port: NWEndpoint.Port = .https) {
        guard canMeasure, !measuring else { return }
        latency = [:]
        measuring = true
        for (region, _) in visibleRegions {
            guard let host = status.hosts?[region] else { continue }
            let parameters = NWParameters.tcp
            (parameters.defaultProtocolStack.internetProtocol as? NWProtocolIP.Options)?.version = .v4
            let probe = NWConnection(host: NWEndpoint.Host(host), port: port, using: parameters)
            probes[region] = probe
            let start = DispatchTime.now()
            probe.stateUpdateHandler = { [weak self, weak probe] state in
                let elapsed = DispatchTime.now().uptimeNanoseconds - start.uptimeNanoseconds
                DispatchQueue.main.async { [weak self, weak probe] in
                    guard let self, let probe, self.probes[region] === probe else { return }
                    switch state {
                    case .ready:
                        self.latency?[region] = max(1, Int(elapsed / 1_000_000))
                    case .failed, .cancelled: break
                    default: return
                    }
                    self.probes.removeValue(forKey: region)?.cancel()
                    if self.probes.isEmpty { self.stopProbes() }
                }
            }
            probe.start(queue: .global(qos: .userInitiated))
        }
        timeout = Task {
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled { stopProbes() }
        }
    }

    private func stopProbes() {
        timeout?.cancel()
        timeout = nil
        for probe in probes.values { probe.cancel() }
        probes.removeAll()
        measuring = false
    }

    func clearLatency() {
        if measuring { stopProbes() }
        if latency != nil { latency = nil }
    }

    static func describeExit(_ trace: String, region: String) -> String {
        guard let line = trace.split(whereSeparator: \.isNewline).first(where: { $0.hasPrefix("loc=") }),
              line.count == 6 else { return "Couldn’t verify the exit country." }
        let code = String(line.dropFirst(4))
        guard code.utf8.count == 2, code.utf8.allSatisfy({ (65...90).contains($0) }) else {
            return "Couldn’t verify the exit country."
        }
        let country = Locale.current.localizedString(forRegionCode: code) ?? code
        if let expected = locations[region], expected.code != code {
            return "Unexpected exit · " + country
        }
        return "HTTPS exit · " + country
    }

    func checkExit() {
        guard connected, let region = status.region else { return }
        check?.cancel()
        checkResult = "Checking exit…"
        check = Task {
            let session = URLSession(configuration: .ephemeral)
            defer { session.invalidateAndCancel() }
            let url = URL(string: "https://www.cloudflare.com/cdn-cgi/trace")!
            let result: String
            do {
                let (data, response) = try await session.data(for: URLRequest(url: url, timeoutInterval: 10))
                guard (response as? HTTPURLResponse)?.statusCode == 200 else {
                    throw URLError(.badServerResponse)
                }
                result = Self.describeExit(String(decoding: data, as: UTF8.self), region: region)
            } catch {
                result = "HTTPS check failed"
            }
            guard !Task.isCancelled, connected, status.region == region else { return }
            checkResult = result
        }
    }

    func clearCheck() {
        check?.cancel()
        check = nil
        if checkResult != nil { checkResult = nil }
    }
    var refreshIcon: (() -> Void)?
    private var polling = false
    private var generation = 0

    var active: Bool {
        if let command { return command == "connect" }
        return ["on", "connecting", "blocked"].contains(status.state)
    }
    var ready: Bool { ["off", "error"].contains(status.state) && command == nil }
    var country: String { status.regions?[selection] ?? "Choose a location" }
    var heading: String {
        if command == "disconnect" || status.state == "disconnecting" { return "Disconnecting…" }
        if command == "connect" { return "Connecting…" }
        switch status.state {
        case "on": return "Connected · " + country
        case "off": return "VPN off"
        case "connecting": return "Connecting…"
        case "blocked": return "Traffic blocked"
        case "error": return "Connection failed"
        case "loading": return "Checking VPN…"
        default: return "Service unavailable"
        }
    }

    var provider: String { status.provider(for: selection) }
    var providers: [String] {
        Set((status.regions ?? [:]).keys.map { status.provider(for: $0) }).sorted()
    }
    var visibleRegions: [(key: String, value: String)] {
        regions(for: provider)
    }

    private func regions(for provider: String) -> [(key: String, value: String)] {
        (status.regions ?? [:]).filter { status.provider(for: $0.key) == provider }
            .sorted { ($0.value, $0.key) < ($1.value, $1.key) }
    }

    func selectProvider(_ name: String) {
        guard ready, name != provider else { return }
        let choices = regions(for: name)
        if let match = choices.first(where: { $0.value == country }) ?? choices.first {
            clearLatency()
            remember(match.key)
        }
    }

    func select(_ region: String) {
        guard ready, status.regions?[region] != nil, status.provider(for: region) == provider else { return }
        remember(region)
    }

    private func remember(_ region: String) {
        guard selection != region else { return }
        selection = region
        refreshIcon?()
        defaults.set(region, forKey: "region")
    }

    func apply(_ result: Status) {
        guard result != status else { return }
        if result.state != "on" || status.region != result.region { clearCheck() }
        clearLatency()
        status = result
        if let region = result.region, !region.isEmpty {
            remember(region)
        } else if let regions = result.regions, regions[selection] == nil,
                  let first = regions.keys.sorted().first {
            remember(first)
        }
        refreshIcon?()
    }

    func update(_ action: String = "status") {
        if action == "status" {
            if polling || command == "connect" { return }
        } else if command != nil { return }
        generation += 1
        let ticket = generation
        if action == "status" { polling = true } else { clearCheck(); clearLatency(); command = action }
        let region = selection
        Task {
            let result = await Task.detached {
                do { return try request(action, region: region) }
                catch {
                    return Status(state: "unavailable", region: nil,
                                  message: "VPN status unknown. Quitting the app will not disconnect a running VPN. " + error.localizedDescription, regions: nil)
                }
            }.value
            if action == "status" { polling = false }
            guard generation == ticket else { return }
            // The daemon acknowledges cancellation before utun closes.
            let disconnecting = result.state == "disconnecting"
            if command != nil && !disconnecting { command = nil }
            apply(result)
            if result.state == "connecting" || disconnecting {
                try? await Task.sleep(for: .milliseconds(100))
                if generation == ticket { update() }
            }
        }
    }
}

struct LocationRow: View {
    let region: String
    let country: String
    let selected: Bool
    let timing: String?
    @State private var hovered = false

    var body: some View {
        HStack(spacing: 10) {
            Text(locations[region]?.flag ?? "🌐").font(.system(size: 19))
            Text(country).fontWeight(selected ? .semibold : .regular)
            Spacer()
            if let timing {
                Text(timing).font(.caption).monospacedDigit().foregroundStyle(.secondary)
                    .help(locations[region]?.city ?? region)
            } else if let city = locations[region]?.city, city != country {
                Text(city).font(.caption).foregroundStyle(.secondary)
            }
            Image(systemName: "checkmark").fontWeight(.semibold)
                .foregroundStyle(Color.accentColor).opacity(selected ? 1 : 0)
        }
        .padding(.horizontal, 9).frame(height: 34)
        .background(RoundedRectangle(cornerRadius: 7).fill(selected ? Color.accentColor.opacity(0.12) :
            Color.primary.opacity(hovered ? 0.06 : 0)))
        .contentShape(Rectangle())
        .onHover { hovered = $0 }
    }
}

struct Panel: View {
    let showAbout: () -> Void
    @ObservedObject var connection: Connection
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 10) {
                Image(nsImage: NSApp.applicationIconImage).resizable().frame(width: 40, height: 40)
                VStack(alignment: .leading, spacing: 2) {
                    Text(connection.flag.map { "Lambda VPN  " + $0 } ?? "Lambda VPN").font(.headline)
                    Text(connection.heading).font(.callout)
                        .foregroundStyle(connection.status.state == "on" ? Color.green : Color.secondary)
                }
                Spacer()
                if connection.command != nil || connection.status.state == "connecting" {
                    ProgressView().controlSize(.small)
                }
                Toggle("VPN", isOn: Binding(get: { connection.active }, set: {
                    connection.update($0 ? "connect" : "disconnect")
                })).toggleStyle(.switch).labelsHidden()
                    .disabled(connection.command != nil || (!connection.ready && !connection.active))
                    .accessibilityLabel("VPN for " + connection.country)
            }.padding(.horizontal, 5)
            if let message = connection.status.message, !message.isEmpty {
                Text(message).font(.callout).foregroundStyle(.secondary)
                    .lineLimit(3).help(message).textSelection(.enabled)
            }
            Divider()
            if connection.providers.count > 1 {
                Picker("Provider", selection: Binding(get: { connection.provider }, set: connection.selectProvider)) {
                    ForEach(connection.providers, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().disabled(!connection.ready)
                .padding(.horizontal, 5)
            } else if let provider = connection.providers.first {
                Text(provider).font(.subheadline.weight(.medium)).padding(.horizontal, 9)
            }
            HStack {
                Text(connection.checkResult ?? (connection.active ? "Disconnect to change location" : "Location"))
                    .font(.subheadline.weight(.medium)).foregroundStyle(.secondary)
                Spacer()
                if connection.canMeasure {
                    if connection.measuring {
                        Text("Testing…").font(.callout).foregroundStyle(.secondary)
                    } else {
                        if let fastest = connection.fastest {
                            Button("Use fastest") { connection.select(fastest) }
                                .buttonStyle(.link).font(.callout)
                                .help("Select " + (connection.status.regions?[fastest] ?? fastest) + " without connecting")
                        }
                        Button(connection.latency == nil ? "Test latency" : "Retest") { connection.testLatency() }
                            .buttonStyle(.link).font(.callout)
                            .help("Time DNS and TCP setup to each service. This does not test speed through the VPN.")
                    }
                } else if connection.connected {
                    Button("Check exit") { connection.checkExit() }
                        .buttonStyle(.link).font(.callout)
                        .help("Check the country Cloudflare sees for this HTTPS request")
                }
            }.padding(.horizontal, 9)
            ScrollView {
                VStack(spacing: 1) {
                    ForEach(connection.visibleRegions, id: \.key) { region, country in
                        Button { connection.select(region) } label: {
                            LocationRow(region: region, country: country, selected: connection.selection == region,
                                        timing: connection.latency.map { times in
                                            times[region].map { "\($0) ms" } ?? (connection.measuring ? "…" : "Unavailable")
                                        })
                        }
                        .buttonStyle(.plain).disabled(!connection.ready)
                        .accessibilityAddTraits(connection.selection == region ? .isSelected : [])
                    }
                }
            }.scrollBounceBehavior(.basedOnSize)
            Divider()
            HStack {
                Button("About Lambda VPN", action: showAbout)
                Spacer()
                Button(connection.status.state == "unavailable" ? "Quit app only" : "Quit") { NSApp.terminate(nil) }
                    .disabled(!connection.ready && connection.status.state != "unavailable")
                    .help("Disconnect before quitting")
                    .keyboardShortcut("q")
            }.buttonStyle(.link).font(.callout).padding(.horizontal, 8)
        }.padding(13).frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

func menuFrame(anchor: CGRect, screen: CGRect, visible: CGRect, topInset: CGFloat) -> CGRect {
    let margin: CGFloat = 6
    // AppKit can briefly report an unplaced status window at the screen origin.
    let placed = screen.intersects(anchor) && anchor.maxY >= screen.maxY - max(topInset, 24)
    let top = min(placed ? anchor.minY : screen.maxY, visible.maxY, screen.maxY - topInset) - margin
    let width = min(330, visible.width - 2 * margin)
    let height = min(484, top - visible.minY - margin)
    let left = min(max(anchor.midX - width / 2, visible.minX + margin), visible.maxX - margin - width)
    return CGRect(x: floor(left), y: top - height, width: width, height: height)
}

final class MenuPanel: NSPanel {
    var onDismiss: (() -> Void)?

    override func orderOut(_ sender: Any?) {
        super.orderOut(sender)
        onDismiss?()
    }

    override var canBecomeKey: Bool { true }
    override func sendEvent(_ event: NSEvent) {
        if event.type == .keyDown && event.keyCode == 53 {
            orderOut(nil)
            return
        }
        super.sendEvent(event)
    }

    override func cancelOperation(_ sender: Any?) { orderOut(nil) }
    override func resignKey() {
        super.resignKey()
        orderOut(nil)
    }
}

@MainActor
final class Menu: NSObject, NSApplicationDelegate {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    let panel = MenuPanel(contentRect: NSRect(x: 0, y: 0, width: 330, height: 484),
                          styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
    let connection = Connection()

    func applicationDidFinishLaunching(_ notification: Notification) {
        panel.animationBehavior = .none
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.level = .popUpMenu
        panel.collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
        panel.hidesOnDeactivate = false
        let background = NSVisualEffectView(frame: panel.frame)
        background.material = .popover
        background.state = .active
        background.wantsLayer = true
        background.layer?.cornerRadius = 16
        background.layer?.masksToBounds = true
        let content = NSHostingView(rootView: Panel(showAbout: { [weak self] in self?.showAbout() }, connection: connection))
        content.sizingOptions = []
        content.frame = background.bounds
        content.autoresizingMask = [.width, .height]
        background.addSubview(content)
        panel.contentView = background
        panel.onDismiss = { [weak self] in
            self?.connection.clearCheck()
            self?.connection.clearLatency()
        }
        item.button?.sendAction(on: .leftMouseDown)
        item.button?.target = self
        item.button?.action = #selector(togglePanel)
        connection.refreshIcon = { [weak self] in self?.render() }
        NotificationCenter.default.addObserver(self, selector: #selector(screenChanged),
            name: NSApplication.didChangeScreenParametersNotification, object: nil)
        render()
        connection.update()
        Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { _ in
            Task { @MainActor in self.connection.update() }
        }
    }

    private func fitLocations(_ available: CGRect) -> CGRect {
        let count = connection.visibleRegions.count
        guard count > 0 else { return available }
        // Leave room for the provider selector and a three-line service message.
        let height = min(available.height, 228 + CGFloat(count) * 35)
        return CGRect(x: available.minX, y: available.maxY - height, width: available.width, height: height)
    }

    func render() {
        if panel.isVisible, let screen = panel.screen {
            var available = panel.frame
            available.size.height = min(484, panel.frame.maxY - screen.visibleFrame.minY - 6)
            available.origin.y = panel.frame.maxY - available.height
            let frame = fitLocations(available)
            if frame != panel.frame { panel.setFrame(frame, display: true) }
        } else {
            panel.contentView?.layoutSubtreeIfNeeded()
        }
        let symbol = switch connection.command ?? connection.status.state {
        case "on": "checkmark.shield.fill"
        case "off": "shield"
        case "loading", "connecting", "connect", "disconnect", "disconnecting": "ellipsis.circle"
        default: "exclamationmark.shield.fill"
        }
        let button = item.button
        if let flag = connection.flag {
            button?.image = nil
            button?.imagePosition = .noImage
            button?.title = "VPN " + flag
        } else {
            button?.image = NSImage(systemSymbolName: symbol, accessibilityDescription: "Lambda VPN")
            button?.imagePosition = .imageLeading
            button?.title = " VPN"
        }
        let description = "Lambda VPN · " + connection.provider + " · " + connection.heading + (connection.connected ? "" : " · " + connection.country)
        button?.toolTip = description
        button?.setAccessibilityLabel(description)
    }

    func showAbout() {
        // The status panel floats above normal windows without activating the app.
        panel.orderOut(nil)
        NSApp.activate(ignoringOtherApps: true)
        NSApp.orderFrontStandardAboutPanel(options: [
            .applicationName: "Lambda VPN",
            .credits: NSAttributedString(string: "Connect through your own AWS or Google Cloud account.")
        ])
    }

    @objc func screenChanged() { panel.orderOut(nil) }

    @objc func togglePanel() {
        if panel.isVisible { panel.orderOut(nil); return }
        guard let button = item.button, let window = button.window else { return }
        let pointer = NSEvent.mouseLocation
        let clicked = NSApp.currentEvent?.type == .leftMouseDown
        guard let screen = (clicked ? NSScreen.screens.first { $0.frame.contains(pointer) } : window.screen)
            ?? NSScreen.main else { return }
        var anchor = window.convertToScreen(button.convert(button.bounds, to: nil))
        if !screen.frame.intersects(anchor) {
            anchor = CGRect(x: clicked ? pointer.x : screen.visibleFrame.midX,
                            y: screen.visibleFrame.maxY, width: 0, height: 0)
        }
        let frame = menuFrame(anchor: anchor, screen: screen.frame, visible: screen.visibleFrame,
                              topInset: max(screen.safeAreaInsets.top, NSStatusBar.system.thickness))
        panel.setFrame(fitLocations(frame), display: false)
        panel.makeKeyAndOrderFront(nil)
        connection.update()
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !panel.isVisible { togglePanel() }
        return true
    }
}
