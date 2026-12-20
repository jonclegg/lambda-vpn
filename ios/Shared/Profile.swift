import Foundation
import Security

struct MobileExit: Codable {
    let country, provider, url: String
    let expires: Date
    let accessKeyId, secretAccessKey, sessionToken, googleKey, identityToken: String?

    func valid(region: String) -> Bool {
        guard !country.isEmpty else { return false }
        switch provider {
        case "AWS":
            return region.wholeMatch(of: /[a-z]{2}-[a-z]+-[0-9]+/) != nil
                && url.wholeMatch(of: /https:\/\/[a-z0-9]+\.lambda-url\.[a-z0-9-]+\.on\.aws\//) != nil
                && url.hasSuffix(".lambda-url.\(region).on.aws/")
                && [accessKeyId, secretAccessKey, sessionToken].allSatisfy { $0?.isEmpty == false }
        case "Google Cloud":
            return region.wholeMatch(of: /[a-z]+-[a-z]+[0-9]+/) != nil
                && url.wholeMatch(of: /https:\/\/[a-z][a-z0-9-]*-[0-9]+\.[a-z0-9-]+\.run\.app/) != nil
                && url.hasSuffix(".\(region).run.app")
                && googleKey?.wholeMatch(of: /[A-Za-z0-9_+=\/-]{32,256}/) != nil
                && identityToken?.isEmpty == false
        default: return false
        }
    }
}

struct MobileProfile: Decodable {
    let exits: [String: MobileExit]

    static func decode(_ data: Data) throws -> MobileProfile {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let profile = try decoder.decode(Self.self, from: data)
        guard !profile.exits.isEmpty, profile.exits.allSatisfy({ $1.valid(region: $0) }) else {
            throw CocoaError(.fileReadCorruptFile)
        }
        return profile
    }
}

enum ProfileStore {
    private static var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: "Lambda VPN",
         kSecAttrAccount as String: "profile",
         kSecAttrAccessGroup as String: Bundle.main.object(forInfoDictionaryKey: "ProfileGroup") as! String]
    }

    static func save(_ data: Data) throws {
        let values: [String: Any] = [kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        var result = SecItemUpdate(query as CFDictionary, values as CFDictionary)
        if result == errSecItemNotFound {
            result = SecItemAdd(query.merging(values) { _, new in new } as CFDictionary, nil)
        }
        if result != errSecSuccess { throw NSError(domain: NSOSStatusErrorDomain, code: Int(result)) }
    }

    static func load() throws -> Data? {
        var request = query
        request[kSecReturnData as String] = true
        var data: CFTypeRef?
        let result = SecItemCopyMatching(request as CFDictionary, &data)
        if result == errSecItemNotFound { return nil }
        guard result == errSecSuccess else { throw NSError(domain: NSOSStatusErrorDomain, code: Int(result)) }
        return data as? Data
    }
}
