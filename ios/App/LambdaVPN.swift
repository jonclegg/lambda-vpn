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

    @Environment(\.dynamicTypeSize) private var textSize
    @Environment(\.colorScheme) private var scheme
    @Environment(\.verticalSizeClass) private var heightClass
    @State private var choosingLocation = false
    private var locked: Bool { active || busy }
    private var connected: Bool { status == .connected }
    private var ink: Color { Color(red: 0.10, green: 0.20, blue: 0.29) }
    private var paper: Color { scheme == .dark ? Color(red: 0.08, green: 0.13, blue: 0.17) :
        Color(red: 1, green: 0.995, blue: 0.975) }
    private var motion: Animation? { reduceMotion ? nil : .easeInOut(duration: 0.26) }

    var body: some View {
        GeometryReader { geometry in
            let landscape = heightClass == .compact
            let layout = landscape ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: 0))
            layout {
                ZStack(alignment: .top) {
                    if let selection {
                        RegionalMap(region: region, choices: countries(selection.provider).map(\.key),
                                    connected: connected, locked: locked, select: choose)
                            .padding(.bottom, landscape ? 0 : -38)
                            .ignoresSafeArea(edges: .top)
                    }
                    Text("Lambda VPN").font(.headline).padding(.top, 12)
                        .shadow(color: scheme == .dark ? .black : .white, radius: 3)
                        .allowsHitTesting(false)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                ViewThatFits(in: .vertical) {
                    panel.fixedSize(horizontal: false, vertical: true)
                    ScrollView { panel }
                }
                .frame(maxWidth: landscape ? geometry.size.width * 0.5 : .infinity,
                       maxHeight: landscape ? geometry.size.height : geometry.size.height * 0.68,
                       alignment: .bottom)
                .fixedSize(horizontal: false, vertical: !landscape)
                .background(paper, in: UnevenRoundedRectangle(topLeadingRadius: 32, topTrailingRadius: 32))
                .background(alignment: .bottom) {
                    paper.frame(height: geometry.safeAreaInsets.bottom + 1)
                        .offset(y: geometry.safeAreaInsets.bottom)
                }
                .shadow(color: .black.opacity(0.06), radius: 12, y: -4)
            }
            .foregroundStyle(scheme == .dark ? .white : ink)
            .background((scheme == .dark ? Color(red: 0.06, green: 0.13, blue: 0.19) :
                Color(red: 0.83, green: 0.89, blue: 0.93)).ignoresSafeArea())
            .sheet(isPresented: $choosingLocation) { locationPicker }
            .onChange(of: locked) { if locked { choosingLocation = false } }
            .sensoryFeedback(.selection, trigger: region) { previous, _ in
                !previous.isEmpty && !locked && phase == .active
            }
            .sensoryFeedback(.success, trigger: connected) { _, current in current && phase == .active }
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


    private func flag(_ country: String) -> String {
        let flags = ["Australia": "🇦🇺", "Canada": "🇨🇦", "France": "🇫🇷", "Germany": "🇩🇪",
                     "Japan": "🇯🇵", "Singapore": "🇸🇬", "Sweden": "🇸🇪", "United Kingdom": "🇬🇧",
                     "United States": "🇺🇸"]
        return flags[country] ?? "🌐"
    }

    private func choose(_ key: String) {
        guard !locked else { return }
        choosingLocation = false
        withAnimation(motion) { region = key }
    }

    private var locationPicker: some View {
        NavigationStack {
            List(countries(selection?.provider ?? ""), id: \.key) { key, location in
                Button { choose(key) } label: {
                    HStack(spacing: 12) {
                        Text(flag(location.country)).font(.title2).accessibilityHidden(true)
                        Text(location.country).foregroundStyle(.primary)
                        Spacer()
                        if key == region { Image(systemName: "checkmark") }
                    }
                    .frame(minHeight: 40)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(key == region ? .isSelected : [])
            }
            .navigationTitle("Exit location")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close") { choosingLocation = false }
                }
            }
        }
        .presentationDetents([.fraction(0.78), .large])
        .presentationDragIndicator(.visible)
    }

    private var panel: some View {
        VStack(spacing: 15) {
            if let message {
                Label(message, systemImage: "exclamationmark.triangle").font(.footnote).foregroundStyle(.red)
                #if !targetEnvironment(simulator)
                if !preferences.loaded && !preferences.loading && !busy {
                    Button("Retry loading VPN settings") { Task { await reload() } }
                }
                #endif
            }
            if let selection {
                HStack {
                    Circle().fill(connected ? Color.green : .gray).frame(width: 9, height: 9)
                    Text(statusText).contentTransition(.opacity)
                    Spacer()
                    if !textSize.isAccessibilitySize {
                        Text("EXIT LOCATION").tracking(1.1).font(.caption2.monospaced().weight(.semibold))
                    }
                }
                .animation(motion, value: statusText)
                Button { choosingLocation = true } label: {
                    HStack {
                        Text(selection.country).font(.system(.largeTitle, design: .serif))
                            .multilineTextAlignment(.leading)
                            .contentTransition(.opacity)
                        Spacer()
                        Image(systemName: locked ? "lock" : "chevron.down").foregroundStyle(.secondary)
                    }
                    .frame(minHeight: 44).contentShape(Rectangle())
                }
                .accessibilityIdentifier("exitLocation")
                .accessibilityHint("Choose an exit location")
                .disabled(locked)
                Divider()
                let providers = Set(locations.values.map(\.provider)).sorted()
                Menu {
                    ForEach(providers, id: \.self) { provider in
                        Button {
                            let choices = countries(provider)
                            if let target = choices.first(where: { $0.value.country == selection.country }) ?? choices.first {
                                choose(target.key)
                            }
                        } label: {
                            if selection.provider == provider { Label(provider, systemImage: "checkmark") }
                            else { Text(provider) }
                        }
                    }
                } label: {
                    HStack {
                        Text("Provider")
                        Spacer()
                        Text(selection.provider).bold()
                        if !locked && providers.count > 1 {
                            Image(systemName: "chevron.right").font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .frame(minHeight: 44).contentShape(Rectangle())
                }
                .accessibilityIdentifier("exitProvider")
                .disabled(locked || providers.count < 2)
                #if !targetEnvironment(simulator)
                if !active && credentials == nil {
                    Text("This device needs \(selection.provider) access from your Mac.").font(.footnote)
                }
                #endif
            }
            if selection != nil || active {
                Button {
                    if active { manager?.connection.stopVPNTunnel() }
                    else { Task { await connect() } }
                } label: {
                    Text(active ? "Disconnect" : "Connect")
                        .font(.headline).frame(maxWidth: .infinity, minHeight: 54)
                        .foregroundStyle(scheme == .dark ? ink : .white)
                        .background(scheme == .dark ? .white : ink, in: Capsule())
                }
                .disabled(busy || status == .disconnecting || (!active && (credentials == nil || !preferences.loaded)))
                #if targetEnvironment(simulator)
                Text("VPN connections require a physical device.").font(.caption).multilineTextAlignment(.center)
                #endif
            }
        }
        .buttonStyle(.plain)
        .frame(maxWidth: 560)
        .padding(.horizontal, 25)
        .padding(.top, 26)
        .padding(.bottom, 12)
        .frame(maxWidth: .infinity)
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
