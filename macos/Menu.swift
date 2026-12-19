import SwiftUI
import AppKit
import Darwin

struct Status: Decodable, Sendable, Equatable {
    let state: String
    let region: String?
    let message: String?
    let regions: [String: String]?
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
        path.copyBytes(from: "/var/run/stealthbox-vpn.sock".utf8CString.map { UInt8(bitPattern: $0) })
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

private let locations = [
    "eu-north-1": ("🇸🇪", "Stockholm"),
    "eu-west-2": ("🇬🇧", "London"),
    "eu-west-3": ("🇫🇷", "Paris"),
    "eu-central-1": ("🇩🇪", "Frankfurt"),
    "ca-central-1": ("🇨🇦", "Central Canada"),
    "us-east-1": ("🇺🇸", "Northern Virginia"),
    "ap-northeast-1": ("🇯🇵", "Tokyo"),
    "ap-southeast-1": ("🇸🇬", "Singapore"),
    "ap-southeast-2": ("🇦🇺", "Sydney")
]

@MainActor
final class Connection: ObservableObject {
    @Published var status = Status(state: "loading", region: nil, message: nil, regions: nil)
    @Published var selection = UserDefaults.standard.string(forKey: "region") ?? "eu-north-1"
    @Published var command: String?
    var refreshIcon: (() -> Void)?
    private var polling = false
    private var generation = 0

    var active: Bool { ["on", "connecting", "blocked"].contains(status.state) }
    var ready: Bool { ["off", "error"].contains(status.state) && command == nil }
    var country: String { status.regions?[selection] ?? "Choose a location" }
    var heading: String {
        if command == "disconnect" { return "Disconnecting…" }
        if command == "connect" { return "Connecting…" }
        switch status.state {
        case "on": return "Connected"
        case "off": return "VPN off"
        case "connecting": return "Connecting…"
        case "blocked": return "Traffic blocked"
        case "error": return "Connection failed"
        case "loading": return "Checking VPN…"
        default: return "Service unavailable"
        }
    }

    func select(_ region: String) {
        selection = region
        UserDefaults.standard.set(region, forKey: "region")
    }

    func update(_ action: String = "status") {
        if command != nil || (polling && action == "status") { return }
        generation += 1
        let ticket = generation
        if action == "status" { polling = true } else { command = action }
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
            command = nil
            if let region = result.region, !region.isEmpty, region != selection {
                select(region)
            } else if let regions = result.regions, regions[selection] == nil,
                      let first = regions.keys.sorted().first {
                select(first)
            }
            if result != status { status = result }
            refreshIcon?()
        }
    }
}

struct LocationRow: View {
    let region: String
    let country: String
    let selected: Bool
    @State private var hovered = false

    var body: some View {
        HStack(spacing: 10) {
            Text(locations[region]?.0 ?? "🌐").font(.system(size: 19))
            Text(country).fontWeight(selected ? .semibold : .regular)
            Spacer()
            if let city = locations[region]?.1, city != country {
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
    @ObservedObject var connection: Connection
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 10) {
                Image(nsImage: NSApp.applicationIconImage).resizable().frame(width: 40, height: 40)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Lambda VPN").font(.headline)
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
                    .fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
            }
            Divider()
            Text(connection.active ? "Disconnect to change location" : "Location")
                .font(.subheadline.weight(.medium)).foregroundStyle(.secondary).padding(.leading, 9)
            VStack(spacing: 1) {
                ForEach((connection.status.regions ?? [:]).sorted(by: { $0.value < $1.value }), id: \.key) { region, country in
                    Button { connection.select(region) } label: {
                        LocationRow(region: region, country: country, selected: connection.selection == region)
                    }
                    .buttonStyle(.plain).disabled(!connection.ready)
                    .accessibilityAddTraits(connection.selection == region ? .isSelected : [])
                }
            }
            Divider()
            HStack {
                Button("About Lambda VPN") { NSApp.orderFrontStandardAboutPanel(nil) }
                Spacer()
                Button(connection.status.state == "unavailable" ? "Quit app only" : "Quit") { NSApp.terminate(nil) }
                    .disabled(!connection.ready && connection.status.state != "unavailable")
                    .help("Disconnect before quitting")
                    .keyboardShortcut("q")
            }.buttonStyle(.link).font(.callout).padding(.horizontal, 8)
        }.padding(13).frame(width: 330)
    }
}

@MainActor
final class Menu: NSObject, NSApplicationDelegate {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    let panel = NSPopover()
    let connection = Connection()

    func applicationDidFinishLaunching(_ notification: Notification) {
        panel.behavior = .transient
        panel.contentViewController = NSHostingController(rootView: Panel(connection: connection))
        item.button?.target = self
        item.button?.action = #selector(togglePanel)
        connection.refreshIcon = { [weak self] in self?.render() }
        render()
        connection.update()
        Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { _ in
            Task { @MainActor in self.connection.update() }
        }
    }

    func render() {
        let symbol = switch connection.status.state {
        case "on": "checkmark.shield.fill"
        case "off": "shield"
        case "loading", "connecting": "ellipsis.circle"
        default: "exclamationmark.shield.fill"
        }
        let button = item.button
        button?.image = NSImage(systemSymbolName: symbol, accessibilityDescription: "Lambda VPN")
        button?.imagePosition = .imageLeading
        button?.title = connection.status.state == "on" ? " " + (locations[connection.selection]?.0 ?? "VPN") : " VPN"
        button?.toolTip = "Lambda VPN · " + connection.heading + " · " + connection.country
    }

    @objc func togglePanel() {
        if panel.isShown { panel.performClose(nil); return }
        guard let button = item.button else { return }
        connection.update()
        NSApp.activate(ignoringOtherApps: true)
        panel.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !panel.isShown { togglePanel() }
        return true
    }
}

signal(SIGPIPE, SIG_IGN)
let application = NSApplication.shared
let delegate = Menu()
application.setActivationPolicy(.accessory)
application.delegate = delegate
application.run()
