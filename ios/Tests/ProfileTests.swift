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
