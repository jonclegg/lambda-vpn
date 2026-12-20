import NetworkExtension
import SwiftUI

@main
struct LambdaVPN: App {
    var body: some Scene {
        WindowGroup { ConnectionView() }
    }
}

struct ConnectionView: View {
    @Environment(\.scenePhase) private var phase
    @AppStorage("region") private var region = ""
    @State private var profile: MobileProfile?
    @State private var manager: NETunnelProviderManager?
    @State private var status = NEVPNStatus.invalid
    @State private var busy = false
    @State private var preferencesLoaded = false
    @State private var locations: [String: Location] = [:]
    private var selection: Location? { locations[region] }
    private var credentials: MobileExit? {
        guard let exit = profile?.exits[region], exit.url == selection?.url else { return nil }
        return exit
    }
    @State private var message: String?

    private var providerIdentifier: String { Bundle.main.bundleIdentifier! + ".Tunnel" }
    private var active: Bool { status != .invalid && status != .disconnected }
    private var statusText: String {
        if busy { return "Preparing VPN…" }
        switch status {
        case .connected: return "Connected"
        case .connecting: return "Connecting…"
        case .reasserting: return "Reconnecting…"
        case .disconnecting: return "Disconnecting…"
        case .disconnected, .invalid: return "Disconnected"
        @unknown default: return "Unknown status"
        }
    }

    var body: some View {
        NavigationStack {
            List {
                if let message {
                    Label(message, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.red)
                }
                #if targetEnvironment(simulator)
                Label("VPN connections require a physical device.", systemImage: "iphone")
                #else
                if !preferencesLoaded && !busy && message != nil {
                    Button("Retry loading VPN settings") { Task { await reload() } }
                }
                #endif
                if let selection {
                    TimelineView(.periodic(from: .now, by: 1)) { clock in
                        controls(selection, now: clock.date)
                    }
                    .listRowBackground(Color.clear)
                    let providers = Set(locations.values.map(\.provider)).sorted()
                    if providers.count > 1 {
                        Picker("Provider", selection: Binding(get: { selection.provider }, set: { provider in
                            let choices = countries(provider)
                            region = choices.first { $0.value.country == selection.country }?.key
                                ?? choices.first!.key
                        })) {
                            ForEach(providers, id: \.self) { Text($0) }
                        }
                        .pickerStyle(.segmented)
                        .disabled(active || busy)
                    }
                    Section("Location") {
                        ForEach(countries(selection.provider), id: \.key) { key, location in
                            Button { region = key } label: {
                                HStack {
                                    Text(location.country)
                                    Spacer()
                                    if region == key {
                                        Image(systemName: "checkmark.circle.fill").foregroundStyle(.tint)
                                    }
                                }
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(region == key ? .isSelected : [])
                        }
                    }
                    .disabled(active || busy)
                } else if active {
                    Button("Disconnect") { manager?.connection.stopVPNTunnel() }
                }
            }
            .navigationTitle("Lambda VPN")
            .task(id: phase) {
                if phase == .active && !busy { await reload() }
            }
            .onReceive(NotificationCenter.default.publisher(for: .NEVPNStatusDidChange)) { notification in
                guard let connection = notification.object as? NEVPNConnection,
                      connection === manager?.connection else { return }
                let unexpected = active && status != .disconnecting
                updateStatus()
                if unexpected && status == .disconnected {
                    connection.fetchLastDisconnectError { error in
                        if let error {
                            Task { @MainActor in
                                if !active { message = error.localizedDescription }
                            }
                        }
                    }
                }
            }
        }
    }

    private func countries(_ provider: String) -> [(key: String, value: Location)] {
        locations.filter { $0.value.provider == provider }.sorted {
            ($0.value.country, $0.key) < ($1.value.country, $1.key)
        }
    }

    private func controls(_ exit: Location, now: Date) -> some View {
        let expired = (credentials?.expires ?? .distantPast) <= now
        return VStack(spacing: 12) {
            Image(systemName: status == .connected ? "checkmark.shield.fill" : "shield")
                .font(.system(size: 54))
                .foregroundStyle(status == .connected ? Color.green : Color.secondary)
            Text(statusText).font(.title2.bold())
            Text("\(exit.country) · \(exit.provider)").foregroundStyle(.secondary)
            Button {
                if active { manager?.connection.stopVPNTunnel() }
                else { Task { await connect() } }
            } label: {
                Text(active ? "Disconnect" : "Connect").frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(busy || status == .disconnecting || (!active && (expired || !preferencesLoaded)))
            #if !targetEnvironment(simulator)
            if !active && expired {
                Text("This device needs \(exit.provider) access from your Mac.")
                    .font(.footnote).foregroundStyle(.secondary)
            }
            #endif
        }
        .multilineTextAlignment(.center)
    }

    private func updateStatus() {
        status = manager?.connection.status ?? .invalid
        if active, let configuration = manager?.protocolConfiguration as? NETunnelProviderProtocol,
           let selected = configuration.providerConfiguration?["region"] as? String {
            region = selected
        } else if !active && selection == nil {
            selectDefault()
        }
    }

    private func selectDefault() {
        guard !locations.isEmpty else { return }
        region = locations["eu-north-1"] != nil ? "eu-north-1" : locations.keys.sorted().first!
    }

    private func selectAvailable() {
        guard !active, (credentials?.expires ?? .distantPast) <= Date(), let profile else { return }
        let available = profile.exits.filter {
            $1.expires > Date() && $1.url == locations[$0]?.url
        }
        let sameCountry = available.filter { $1.country == selection?.country }
        region = sameCountry.keys.sorted().first ?? available.keys.sorted().first ?? region
    }

    private func reload() async {
        guard !busy else { return }
        busy = true
        preferencesLoaded = false
        message = nil
        defer { busy = false }
        #if !targetEnvironment(simulator)
        do {
            manager = try await NETunnelProviderManager.loadAllFromPreferences().first {
                ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerIdentifier
            }
            preferencesLoaded = true
            updateStatus()
        } catch { message = error.localizedDescription }
        #endif
        do {
            locations = try Location.bundled()
            if !active && selection == nil { selectDefault() }
            let transfer = FileManager.default.temporaryDirectory.appending(path: "access.json")
            if FileManager.default.fileExists(atPath: transfer.path) {
                try ProfileStore.receive(from: transfer, locations: locations)
            }
        } catch { message = error.localizedDescription }
        do {
            profile = try ProfileStore.load().map(MobileProfile.decode)
            selectAvailable()
        } catch { message = error.localizedDescription }
    }

    private func connect() async {
        guard preferencesLoaded, !busy, !active, let exit = credentials, exit.expires > Date() else { return }
        busy = true
        defer { busy = false }
        message = nil
        let tunnel = manager ?? NETunnelProviderManager()
        let configuration = NETunnelProviderProtocol()
        configuration.providerBundleIdentifier = providerIdentifier
        configuration.providerConfiguration = ["region": region]
        configuration.serverAddress = URL(string: exit.url)?.host
        tunnel.localizedDescription = "Lambda VPN"
        tunnel.protocolConfiguration = configuration
        tunnel.isEnabled = true
        do {
            try await tunnel.saveToPreferences()
            try await tunnel.loadFromPreferences()
            manager = tunnel
            try tunnel.connection.startVPNTunnel()
            updateStatus()
        } catch {
            message = error.localizedDescription
        }
    }
}
