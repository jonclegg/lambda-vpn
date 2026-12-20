import NetworkExtension
import SwiftUI

@main
struct LambdaVPN: App {
    var body: some Scene {
        WindowGroup { ConnectionView() }
    }
}

@MainActor
@Observable
final class VPNPreferences {
    var manager: NETunnelProviderManager?
    private(set) var loaded = false
    private(set) var loading = false
    private var changedDuringLoad = false

    func loadIfNeeded(_ load: () async throws -> NETunnelProviderManager?) async throws {
        guard !loaded, !loading else { return }
        loading = true
        defer { loading = false }
        var candidate: NETunnelProviderManager?
        repeat {
            changedDuringLoad = false
            candidate = try await load()
        } while changedDuringLoad
        manager = candidate
        loaded = true
    }

    func configurationChanged() {
        changedDuringLoad = loading
        loaded = false
    }
}

struct ConnectionView: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var phase
    @AppStorage("region") private var region = ""
    @State private var profile: MobileProfile?
    @State private var preferences = VPNPreferences()
    private var manager: NETunnelProviderManager? { preferences.manager }
    @State private var status = NEVPNStatus.invalid
    @State private var busy = false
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
        ZStack {
            Color(uiColor: .systemBackground).ignoresSafeArea()
            ScrollView {
                VStack(spacing: 0) {
                    if let selection {
                        controls(selection)
                    } else if active {
                        Button("Disconnect") { manager?.connection.stopVPNTunnel() }
                    }
                    VStack(spacing: 16) {
                        if let message {
                            Label(message, systemImage: "exclamationmark.triangle")
                                .foregroundStyle(.red)
                        }
                        #if !targetEnvironment(simulator)
                        if !preferences.loaded && !preferences.loading && !busy && message != nil {
                            Button("Retry loading VPN settings") { Task { await reload() } }
                        }
                        #endif
                        if let selection {
                            locationPicker(selection)
                        }
                    }
                    .padding(.horizontal, 20)
                    .padding(.top, 22)
                    .frame(maxWidth: 620)
                }
            }
            .background(alignment: .top) {
                Color(red: 0.035, green: 0.08, blue: 0.19)
                    .frame(height: 500).offset(y: -500)
            }
            .task(id: phase) {
                if phase == .active && !busy { await reload() }
            }
            .onReceive(NotificationCenter.default.publisher(for: .NEVPNConfigurationChange)) { _ in
                guard !busy else { return }
                preferences.configurationChanged()
                if phase == .active { Task { await reload() } }
            }
            .onReceive(NotificationCenter.default.publisher(for: .NEVPNStatusDidChange)) { notification in
                guard phase == .active, let connection = notification.object as? NEVPNConnection,
                      connection === manager?.connection else { return }
                updateStatus()
            }
        }
    }

    private func countries(_ provider: String) -> [(key: String, value: Location)] {
        locations.filter { $0.value.provider == provider }.sorted {
            ($0.value.country, $0.key) < ($1.value.country, $1.key)
        }
    }

    private var motion: Animation? { reduceMotion ? nil : .snappy(duration: 0.32) }

    private func flag(_ country: String) -> String {
        let flags = ["Australia": "🇦🇺", "Canada": "🇨🇦", "France": "🇫🇷", "Germany": "🇩🇪",
                     "Japan": "🇯🇵", "Singapore": "🇸🇬", "Sweden": "🇸🇪", "United Kingdom": "🇬🇧",
                     "United States": "🇺🇸"]
        return flags[country] ?? "🌐"
    }

    private func locationPicker(_ exit: Location) -> some View {
        let providers = Set(locations.values.map(\.provider)).sorted()
        return VStack(alignment: .leading, spacing: 12) {
            if providers.count > 1 {
                Picker("Provider", selection: Binding(get: { exit.provider }, set: { provider in
                    let choices = countries(provider)
                    region = choices.first { $0.value.country == exit.country }?.key ?? choices.first!.key
                })) {
                    ForEach(providers, id: \.self) { Text($0) }
                }
                .pickerStyle(.segmented)
            }
            Text("Locations").font(.headline).padding(.top, 6)
            VStack(spacing: 3) {
                ForEach(countries(exit.provider), id: \.key) { key, location in
                    let selected = region == key
                    Button { region = key } label: {
                        HStack(spacing: 14) {
                            Text(flag(location.country)).font(.title2).accessibilityHidden(true)
                            Text(location.country).fontWeight(selected ? .semibold : .regular)
                            Spacer()
                            Image(systemName: "checkmark.circle.fill")
                                .foregroundStyle(.blue)
                                .scaleEffect(selected || reduceMotion ? 1 : 0.5)
                                .opacity(selected ? 1 : 0)
                                .accessibilityHidden(true)
                        }
                        .padding(.horizontal, 14)
                        .frame(minHeight: 49)
                        .background(.blue.opacity(selected ? 0.11 : 0), in: RoundedRectangle(cornerRadius: 15))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                    .animation(motion, value: selected)
                }
            }
        }
        .disabled(active || busy)
        .sensoryFeedback(.selection, trigger: region) { previous, _ in
            !previous.isEmpty && !active && phase == .active
        }
    }

    private func controls(_ exit: Location) -> some View {
        let connected = status == .connected
        let working = busy || status == .connecting || status == .reasserting || status == .disconnecting
        let title = busy ? "Preparing…" : status == .disconnecting ? "Stopping…" : active ? "Disconnect" : "Connect"
        return VStack(spacing: 4) {
            ViewThatFits(in: .horizontal) {
                HStack {
                    Text("Lambda VPN").font(.title3.bold())
                    Spacer()
                    statusBadge
                }
                VStack { Text("Lambda VPN").font(.title3.bold()); statusBadge }
            }
            .padding(.horizontal, 22)
            .padding(.top, 10)
            .frame(maxWidth: 660)
            ConnectionButton(connected: connected, working: working, actionTitle: title, region: region) {
                if active { manager?.connection.stopVPNTunnel() }
                else { Task { await connect() } }
            }
            .disabled(busy || status == .disconnecting || (!active && (credentials == nil || !preferences.loaded)))
            HStack(spacing: 9) {
                Text(flag(exit.country)).accessibilityHidden(true)
                Text(exit.country).fontWeight(.semibold)
            }
            .font(.title2)
            .id(exit.country)
            .transition(reduceMotion ? .identity : .opacity.combined(with: .offset(y: 5)))
            Text(exit.provider + " · " + region)
                .font(.subheadline)
                .foregroundStyle(.white.opacity(0.75))
                .contentTransition(.opacity)
            #if targetEnvironment(simulator)
            Text("VPN connections require a physical device.").font(.caption)
            #else
            if !active && credentials == nil {
                Text("This device needs \(exit.provider) access from your Mac.").font(.footnote)
            }
            #endif
        }
        .padding(.bottom, 26)
        .foregroundStyle(.white)
        .multilineTextAlignment(.center)
        .background {
            RadialGradient(colors: [connected ? Color(red: 0, green: 0.3, blue: 0.33) :
                Color(red: 0.07, green: 0.21, blue: 0.46), Color(red: 0.035, green: 0.08, blue: 0.19)],
                center: .center, startRadius: 12, endRadius: 240)
                .mask(LinearGradient(stops: [.init(color: .clear, location: 0), .init(color: .black, location: 0.24)],
                                     startPoint: .top, endPoint: .bottom))
                .background(Color(red: 0.035, green: 0.08, blue: 0.19))
        }
        .animation(motion, value: region)
        .animation(motion, value: connected)
        .sensoryFeedback(.success, trigger: connected) { _, current in current && phase == .active }
    }

    private var statusBadge: some View {
        HStack(spacing: 7) {
            Circle().fill(status == .connected ? Color.mint : .white.opacity(0.65))
                .frame(width: 8, height: 8)
            Text(statusText).font(.subheadline.weight(.medium))
                .contentTransition(.opacity)
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
        .background(.white.opacity(0.10), in: Capsule())
        .animation(motion, value: statusText)
    }

    private func updateStatus() {
        let unexpected = active && status != .disconnecting
        status = manager?.connection.status ?? .invalid
        if unexpected && status == .disconnected, let connection = manager?.connection {
            connection.fetchLastDisconnectError { error in
                guard let error else { return }
                Task { @MainActor in
                    if !active && connection === manager?.connection {
                        message = error.localizedDescription
                    }
                }
            }
        }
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
        guard !active, credentials == nil, let profile else { return }
        let available = profile.exits.filter {
            $1.url == locations[$0]?.url
        }
        let sameCountry = available.filter { $1.country == selection?.country }
        region = sameCountry.keys.sorted().first ?? available.keys.sorted().first ?? region
    }

    private func reload() async {
        guard !busy else { return }
        #if !targetEnvironment(simulator)
        do {
            if !preferences.loaded { message = nil }
            try await preferences.loadIfNeeded {
                try await NETunnelProviderManager.loadAllFromPreferences().first {
                    ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerIdentifier
                }
            }
            guard preferences.loaded else { return }
            updateStatus()
        } catch { message = error.localizedDescription }
        #endif
        do {
            if locations.isEmpty { locations = try Location.bundled() }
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
        guard preferences.loaded, !busy, !active, let exit = credentials else { return }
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
            preferences.manager = tunnel
            try tunnel.connection.startVPNTunnel()
            updateStatus()
        } catch {
            // Saving may have succeeded even if loading or starting the tunnel failed.
            preferences.configurationChanged()
            busy = false
            await reload()
            message = error.localizedDescription
        }
    }
}
