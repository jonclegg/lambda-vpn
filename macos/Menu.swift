import AppKit
import Darwin

struct Status: Decodable {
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

@MainActor
final class Menu: NSObject, NSApplicationDelegate {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    let menu = NSMenu()
    var busy = false
    var pending: (String, String)?

    func applicationDidFinishLaunching(_ notification: Notification) {
        item.menu = menu
        item.button?.title = "VPN …"
        refresh()
        Timer.scheduledTimer(withTimeInterval: 3, repeats: true) { _ in
            Task { @MainActor in self.refresh() }
        }
    }

    @objc func choose(_ sender: NSMenuItem) {
        if let region = sender.representedObject as? String {
            refresh("connect", region: region)
        } else {
            refresh("disconnect")
        }
    }

    func refresh(_ action: String = "status", region: String = "") {
        if busy {
            if action != "status" { pending = (action, region) }
            return
        }
        busy = true
        if action != "status" { item.button?.title = "VPN …" }
        DispatchQueue.global().async {
            let result = Result { try request(action, region: region) }
            DispatchQueue.main.async {
                self.busy = false
                if let (next, region) = self.pending {
                    self.pending = nil
                    self.refresh(next, region: region)
                    return
                }
                switch result {
                case .success(let status): self.show(status)
                case .failure(let error):
                    self.show(Status(state: "unavailable", region: nil,
                                     message: error.localizedDescription, regions: nil))
                }
            }
        }
    }

    func show(_ status: Status) {
        let country = status.regions?[status.region ?? ""] ?? status.region ?? ""
        item.button?.title = status.state == "on" ? "VPN · " + country : "VPN " + status.state
        if menu.highlightedItem != nil { return }
        menu.removeAllItems()
        if let message = status.message, !message.isEmpty {
            menu.addItem(withTitle: message, action: nil, keyEquivalent: "")
        }
        if status.state == "off" || status.state == "error" {
            for (region, country) in (status.regions ?? [:]).sorted(by: { $0.value < $1.value }) {
                let choice = menu.addItem(withTitle: "Connect to \(country) (\(region))", action: #selector(choose), keyEquivalent: "")
                choice.target = self
                choice.representedObject = region
            }
        }
        if status.state != "off" && status.state != "unavailable" {
            menu.addItem(withTitle: "Disconnect", action: #selector(choose), keyEquivalent: "").target = self
        }
        menu.addItem(.separator())
        menu.addItem(withTitle: "Quit menu only", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q").target = NSApp
    }
}

signal(SIGPIPE, SIG_IGN)
let application = NSApplication.shared
let delegate = Menu()
application.setActivationPolicy(.accessory)
application.delegate = delegate
application.run()
