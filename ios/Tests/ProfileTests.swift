import XCTest
@testable import LambdaVPN

final class ProfileTests: XCTestCase {
    let profile = """
    {"exits":{"eu-north-1":{"country":"Sweden","provider":"AWS","url":"https://abc.lambda-url.eu-north-1.on.aws/",
    "expires":"2100-01-01T00:00:00Z","accessKeyId":"id","secretAccessKey":"secret","sessionToken":"session"},
    "europe-north1":{"country":"Finland","provider":"Google Cloud","url":"https://vpn-123.europe-north1.run.app",
    "expires":"2100-01-01T00:00:00Z","googleKey":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","identityToken":"token"}}}
    """

    #if targetEnvironment(simulator)
    func testKeychainRoundTrip() throws {
        guard try ProfileStore.load() == nil else { throw XCTSkip("Simulator already has a profile") }
        let data = Data(profile.utf8)
        try ProfileStore.save(data)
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

    func testProviders() throws {
        let decoded = try MobileProfile.decode(Data(profile.utf8))
        XCTAssertEqual(decoded.exits.count, 2)
        XCTAssertEqual(decoded.exits["eu-north-1"]?.expires.timeIntervalSince1970, 4102444800)
    }

    func testRejectsUntrustedHostsAndMissingCredentials() {
        for field in [".run.app", ".on.aws", "sessionToken", "identityToken"] {
            let invalid = profile.replacingOccurrences(of: field, with: "invalid")
            XCTAssertThrowsError(try MobileProfile.decode(Data(invalid.utf8)))
        }
    }
}
