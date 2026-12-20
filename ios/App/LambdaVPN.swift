import NetworkExtension
import SwiftUI
import UniformTypeIdentifiers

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
    @State private var pendingImport: URL?
    @State private var importing = false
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
                if let profile {
                    TimelineView(.periodic(from: .now, by: 1)) { clock in
                        controls(profile.exits[region], now: clock.date)
                    }
                    .listRowBackground(Color.clear)
                    ForEach(Set(profile.exits.values.map(\.provider)).sorted(), id: \.self) { provider in
                        Section(provider) {
                            ForEach(locations(profile, provider: provider), id: \.key) { key, exit in
                                Button { region = key } label: {
                                    HStack {
                                        VStack(alignment: .leading) {
                                            Text(exit.country).foregroundStyle(.primary)
                                            Text(key).font(.caption).foregroundStyle(.secondary)
                                        }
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
                        .disabled(busy || active)
                    }
                } else {
                    ContentUnavailableView("Add your locations", systemImage: "globe.americas.fill",
                        description: Text("Export a mobile profile on your Mac, then import the JSON file here."))
                        .listRowBackground(Color.clear)
                    if active {
                        Button("Disconnect") { manager?.connection.stopVPNTunnel() }
                    }
                }
                Section {
                    Button { importing = true } label: {
                        Label(profile == nil ? "Import profile" : "Replace profile", systemImage: "square.and.arrow.down")
                    }
                    .disabled(busy || active)
                } footer: {
                    Text("Profiles contain sensitive credentials. Delete the file after import. Disconnect when finished to stop cloud charges.")
                }
            }
            .navigationTitle("Lambda VPN")
            .fileImporter(isPresented: $importing, allowedContentTypes: [.json]) { result in
                do {
                    pendingImport = try result.get()
                    importWhenReady()
                } catch { message = error.localizedDescription }
            }
            .onChange(of: busy) { importWhenReady() }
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

    private func importWhenReady() {
        guard !busy, let url = pendingImport else { return }
        pendingImport = nil
        guard !active else {
            message = "Disconnect before replacing your profile."
            return
        }
        do {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let data = try Data(contentsOf: url)
            let candidate = try MobileProfile.decode(data)
            guard candidate.exits.values.contains(where: { $0.expires > Date() }) else {
                message = "This profile has expired. Export a new one on your Mac."
                return
            }
            try ProfileStore.save(data)
            selectProfile(candidate)
            message = nil
        } catch { message = error.localizedDescription }
    }

    private func locations(_ profile: MobileProfile, provider: String) -> [(key: String, value: MobileExit)] {
        profile.exits.filter { $0.value.provider == provider }.sorted {
            ($0.value.country, $0.key) < ($1.value.country, $1.key)
        }
    }

    private func controls(_ exit: MobileExit?, now: Date) -> some View {
        let expired = (exit?.expires ?? .distantPast) <= now
        return VStack(spacing: 12) {
            Image(systemName: status == .connected ? "checkmark.shield.fill" : "shield")
                .font(.system(size: 54))
                .foregroundStyle(status == .connected ? Color.green : Color.secondary)
            Text(statusText).font(.title2.bold())
            if let exit { Text("\(exit.country) · \(exit.provider)").foregroundStyle(.secondary) }
            Button {
                if active { manager?.connection.stopVPNTunnel() }
                else { Task { await connect() } }
            } label: {
                Text(active ? "Disconnect" : "Connect").frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(busy || status == .disconnecting || (!active && (expired || !preferencesLoaded)))
            if expired {
                Text("Credentials expired. Import a new profile to reconnect.").foregroundStyle(.orange)
            } else if let exit {
                Text("Credentials expire \(exit.expires.formatted(date: .abbreviated, time: .shortened))")
                    .font(.footnote).foregroundStyle(.secondary)
            }
        }
        .multilineTextAlignment(.center)
    }

    private func selectProfile(_ candidate: MobileProfile) {
        profile = candidate
        if !active && (candidate.exits[region]?.expires ?? .distantPast) <= Date() {
            region = candidate.exits.filter { $0.value.expires > Date() }.keys.sorted().first
                ?? candidate.exits.keys.sorted().first ?? ""
        }
    }

    private func updateStatus() {
        status = manager?.connection.status ?? .invalid
        if active, let configuration = manager?.protocolConfiguration as? NETunnelProviderProtocol,
           let selected = configuration.providerConfiguration?["region"] as? String {
            region = selected
        }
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
            if let data = try ProfileStore.load() { selectProfile(try MobileProfile.decode(data)) }
        } catch { message = error.localizedDescription }
    }

    private func connect() async {
        guard preferencesLoaded, !busy, !active, let exit = profile?.exits[region], exit.expires > Date() else { return }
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
