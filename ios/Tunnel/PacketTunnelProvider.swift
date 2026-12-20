import NetworkExtension

private func provider(_ identifier: UInt) -> PacketTunnelProvider {
    Unmanaged<PacketTunnelProvider>.fromOpaque(UnsafeRawPointer(bitPattern: identifier)!).takeUnretainedValue()
}

@_cdecl("tunnelReady")
func readyCallback(_ identifier: UInt) {
    provider(identifier).configureRoutes()
}

@_cdecl("tunnelWrite")
func writeCallback(_ identifier: UInt, _ bytes: UnsafeRawPointer, _ length: Int32) -> Int32 {
    let packet = Data(bytes: bytes, count: Int(length))
    let family = packet[0] >> 4 == 4 ? AF_INET : AF_INET6
    return provider(identifier).packetFlow.writePackets([packet], withProtocols: [NSNumber(value: family)]) ? 1 : 0
}

@_cdecl("tunnelEnded")
func endCallback(_ identifier: UInt, _ message: UnsafePointer<CChar>) {
    let instance = Unmanaged<PacketTunnelProvider>.fromOpaque(UnsafeRawPointer(bitPattern: identifier)!).takeRetainedValue()
    instance.ended(String(cString: message))
}

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private let queue = DispatchQueue(label: "LambdaVPN.lifecycle")
    private var started: ((Error?) -> Void)?
    private var stopped: (() -> Void)?
    private var identifier: UInt = 0

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        queue.async { [self] in
            do {
                guard let configuration = protocolConfiguration as? NETunnelProviderProtocol,
                      let region = configuration.providerConfiguration?["region"] as? String,
                      let data = try ProfileStore.load(),
                      let exit = try MobileProfile.decode(data).exits[region], exit.expires > Date(),
                      try Location.bundled()[region]?.url == exit.url else {
                    throw NSError(domain: "LambdaVPN", code: 1, userInfo: [
                        NSLocalizedDescriptionKey: "Set up access from your Mac for this location."])
                }
                let encoder = JSONEncoder()
                encoder.dateEncodingStrategy = .iso8601
                let selected = try encoder.encode(exit)
                started = completionHandler
                identifier = UInt(bitPattern: Unmanaged.passRetained(self).toOpaque())
                selected.withUnsafeBytes { bytes in
                    tunnelStart(identifier, UnsafeMutableRawPointer(mutating: bytes.baseAddress), Int32(selected.count), region)
                }
            } catch { completionHandler(error) }
        }
    }

    func configureRoutes() {
        queue.async { [self] in
            guard identifier != 0, stopped == nil else { return }
            let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "192.0.2.1")
            settings.mtu = 1280
            let ipv4 = NEIPv4Settings(addresses: ["192.0.2.2"], subnetMasks: ["255.255.255.255"])
            ipv4.includedRoutes = [.default()]
            settings.ipv4Settings = ipv4
            let ipv6 = NEIPv6Settings(addresses: ["fd00:1::2"], networkPrefixLengths: [128])
            ipv6.includedRoutes = [.default()]
            settings.ipv6Settings = ipv6
            let dns = NEDNSSettings(servers: ["1.1.1.1"])
            dns.matchDomains = [""]
            settings.dnsSettings = dns
            setTunnelNetworkSettings(settings) { error in
                self.queue.async { [self] in
                    guard let completion = self.started, self.stopped == nil else { return }
                    self.started = nil
                    if error != nil { tunnelStop(self.identifier) }
                    else { self.readPackets() }
                    completion(error)
                }
            }
        }
    }

    private func readPackets() {
        packetFlow.readPackets { [weak self] packets, _ in
            guard let self else { return }
            self.queue.async {
                guard self.identifier != 0, self.stopped == nil else { return }
                for packet in packets {
                    packet.withUnsafeBytes { bytes in
                        tunnelRead(self.identifier, UnsafeMutableRawPointer(mutating: bytes.baseAddress), Int32(packet.count))
                    }
                }
                self.readPackets()
            }
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        queue.async { [self] in
            guard identifier != 0 else { completionHandler(); return }
            stopped = completionHandler
            tunnelStop(identifier)
        }
    }

    func ended(_ message: String) {
        queue.async { [self] in
            identifier = 0
            let error = NSError(domain: "LambdaVPN", code: 2, userInfo: [NSLocalizedDescriptionKey: message])
            if let started { started(error) }
            else if stopped == nil { cancelTunnelWithError(error) }
            started = nil
            stopped?()
            stopped = nil
        }
    }
}
