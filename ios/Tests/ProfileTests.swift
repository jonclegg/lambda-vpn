import NetworkExtension
import XCTest
@testable import LambdaVPN

final class ProfileTests: XCTestCase {
    let profile = """
    {"exits":{"eu-north-1":{"country":"Sweden","provider":"AWS","url":"https://abc.lambda-url.eu-north-1.on.aws/",
    "accessKeyId":"AKIAexample","secretAccessKey":"secret"},
    "europe-north1":{"country":"Finland","provider":"Google Cloud","url":"https://vpn-123.europe-north1.run.app",
    "googleKey":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","serviceAccount":"vpn@test.iam.gserviceaccount.com","privateKey":"-----BEGIN PRIVATE KEY-----"}}}
    """

    #if targetEnvironment(simulator)
    func testKeychainRoundTrip() throws {
        guard try ProfileStore.load() == nil else { throw XCTSkip("Simulator already has a profile") }
        let data = Data(profile.utf8)
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        try data.write(to: file)
        XCTAssertThrowsError(try ProfileStore.receive(from: file, locations: [:]))
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        XCTAssertNil(try ProfileStore.load())
        let locations = try MobileProfile.decode(data).exits.mapValues {
            Location(country: $0.country, provider: $0.provider, url: $0.url)
        }
        try data.write(to: file)
        try ProfileStore.receive(from: file, locations: locations)
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        defer {
            SecItemDelete([kSecClass as String: kSecClassGenericPassword,
                           kSecAttrService as String: "Lambda VPN",
                           kSecAttrAccount as String: "profile"] as CFDictionary)
        }
        XCTAssertEqual(try ProfileStore.load(), data)
        try ProfileStore.save(data)
        XCTAssertEqual(try ProfileStore.load(), data)
    }
    #endif

    func testBundledLocations() throws {
        let locations = try Location.bundled()
        XCTAssertFalse(locations.isEmpty)
        let data = try Data(contentsOf: XCTUnwrap(Bundle.main.url(forResource: "Locations", withExtension: "json")))
        let entries = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: [String: String]])
        for entry in entries.values { XCTAssertEqual(Set(entry.keys), ["country", "provider", "url"]) }
    }

    func testProviders() throws {
        let decoded = try MobileProfile.decode(Data(profile.utf8))
        XCTAssertEqual(decoded.exits.count, 2)
        XCTAssertEqual(decoded.exits["eu-north-1"]?.country, "Sweden")
    }

    func testRejectsUntrustedHostsAndMissingCredentials() {
        let temporary = profile.replacingOccurrences(of: "AKIAexample", with: "ASIAexample")
        XCTAssertThrowsError(try MobileProfile.decode(Data(temporary.utf8)))
        for field in [".run.app", ".on.aws", "secretAccessKey", "serviceAccount", "privateKey"] {
            let invalid = profile.replacingOccurrences(of: field, with: "invalid")
            XCTAssertThrowsError(try MobileProfile.decode(Data(invalid.utf8)))
        }
    }
}

@MainActor
final class VPNPreferencesTests: XCTestCase {
    func testReturningToAppKeepsTheConnection() async throws {
        let preferences = VPNPreferences()
        let manager = NETunnelProviderManager()
        try await preferences.loadIfNeeded { manager }
        for _ in 0..<10 {
            try await preferences.loadIfNeeded {
                XCTFail("Resuming must not reload VPN preferences")
                return nil
            }
            XCTAssertTrue(preferences.manager === manager)
            XCTAssertTrue(preferences.loaded)
            XCTAssertFalse(preferences.loading)
        }
        preferences.configurationChanged()
        try await preferences.loadIfNeeded { nil }
        XCTAssertNil(preferences.manager)
        XCTAssertTrue(preferences.loaded)
    }

    func testConfigurationChangeDuringLoadDiscardsStaleManager() async throws {
        let preferences = VPNPreferences()
        var attempts = 0
        try await preferences.loadIfNeeded {
            attempts += 1
            if attempts == 1 {
                preferences.configurationChanged()
                return NETunnelProviderManager()
            }
            return nil
        }
        XCTAssertEqual(attempts, 2)
        XCTAssertNil(preferences.manager)
        XCTAssertTrue(preferences.loaded)
    }

    func testRetryAfterLoadFailure() async throws {
        let preferences = VPNPreferences()
        do {
            try await preferences.loadIfNeeded { throw CocoaError(.fileReadUnknown) }
            XCTFail("Expected a load failure")
        } catch {
            XCTAssertFalse(preferences.loaded)
            XCTAssertFalse(preferences.loading)
        }
        try await preferences.loadIfNeeded { nil }
        XCTAssertTrue(preferences.loaded)
    }
}

final class RegionalMapTests: XCTestCase {
    func testCoastlineAndRegionalProjection() {
        XCTAssertFalse(RegionalMap.coastline.isEmpty)
        let size = CGSize(width: 393, height: 550)
        for center in ExitRegion.centers.values {
            XCTAssertEqual(center.point(for: center, in: size), CGPoint(x: 196.5, y: 275))
        }
        let stockholm = ExitRegion.centers["eu-north-1"]!
        let london = stockholm.point(for: ExitRegion.centers["eu-west-2"]!, in: size)
        XCTAssertLessThan(london.x, size.width / 2)
        XCTAssertGreaterThan(london.y, size.height / 2)
    }

    func testBothProvidersShareRegionalCenters() {
        let groups = Dictionary(grouping: ExitRegion.centers.values, by: \.name)
        XCTAssertEqual(groups.count, 9)
        for pair in groups.values {
            XCTAssertEqual(pair.count, 2)
            XCTAssertEqual(pair.first, pair.last)
        }
    }
}

final class ConnectionStateTests: XCTestCase {
    func testFastConnection() {
        var state = ConnectionState()
        state.begin()
        state.started()
        state.receive(.connected)
        XCTAssertEqual(state.status, .connected)
        XCTAssertEqual(state.actionTitle, "Disconnect")
    }

    func testSlowConnectionKeepsCancelAvailableAcrossSetup() {
        var state = ConnectionState()
        state.begin()
        state.receive(.disconnected)
        XCTAssertEqual(state.actionTitle, "Cancel")
        state.started()
        for value in [NEVPNStatus.invalid, .disconnected, .connecting] {
            state.receive(value)
            XCTAssertEqual(state.status, .connecting)
            XCTAssertEqual(state.actionTitle, "Cancel")
        }
        state.receive(.connected)
        XCTAssertEqual(state.actionTitle, "Disconnect")
    }

    func testRealDisconnectAfterConnectingIsImmediate() {
        var state = ConnectionState()
        state.begin()
        state.started()
        state.receive(.connecting)
        state.receive(.disconnected)
        XCTAssertEqual(state.actionTitle, "Connect")
    }

    func testMissingNotificationCanReconcile() {
        var state = ConnectionState()
        state.begin()
        state.started()
        state.finishStartup()
        state.receive(.disconnected)
        XCTAssertFalse(state.active)
    }

    func testCancelWhileSavingDoesNotStartTunnel() {
        var state = ConnectionState()
        state.begin()
        state.cancelSave()
        state.receive(.disconnected)
        XCTAssertEqual(state.startup, .cancelled)
        XCTAssertEqual(state.status, .disconnecting)
    }
}

extension ConnectionStateTests {
    func testCancelBeforeFirstStatusKeepsControlsLocked() {
        var state = ConnectionState()
        state.begin()
        state.started()
        state.stop()
        state.receive(.disconnected)
        XCTAssertEqual(state.startup, .cancellingStart)
        XCTAssertTrue(state.active)
        state.receive(.connecting)
        XCTAssertEqual(state.startup, .stopping)
        state.receive(.connected)
        XCTAssertEqual(state.status, .disconnecting)
        state.receive(.disconnected)
        XCTAssertEqual(state.actionTitle, "Connect")
    }
}
