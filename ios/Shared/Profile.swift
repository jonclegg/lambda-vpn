import Foundation
import Security

struct Location: Decodable {
    let country, provider, url: String

    static func bundled() throws -> [String: Location] {
        guard let file = Bundle.main.url(forResource: "Locations", withExtension: "json") else {
            throw CocoaError(.fileNoSuchFile)
        }
        let locations = try JSONDecoder().decode([String: Location].self, from: Data(contentsOf: file))
        guard !locations.isEmpty, locations.allSatisfy({ $1.valid(region: $0) }) else {
            throw CocoaError(.fileReadCorruptFile)
        }
        return locations
    }

    func valid(region: String) -> Bool {
        guard !country.isEmpty else { return false }
        switch provider {
        case "AWS":
            return region.wholeMatch(of: /[a-z]{2}-[a-z]+-[0-9]+/) != nil
                && url.wholeMatch(of: /https:\/\/[a-z0-9]+\.lambda-url\.[a-z0-9-]+\.on\.aws\//) != nil
                && url.hasSuffix(".lambda-url.\(region).on.aws/")
        case "Google Cloud":
            return region.wholeMatch(of: /[a-z]+-[a-z]+[0-9]+/) != nil
                && url.wholeMatch(of: /https:\/\/[a-z][a-z0-9-]*-[0-9]+\.[a-z0-9-]+\.run\.app/) != nil
                && url.hasSuffix(".\(region).run.app")
        default: return false
        }
    }
}

struct MobileExit: Codable {
    let country, provider, url: String
    let accessKeyId, secretAccessKey, googleKey, serviceAccount, privateKey: String?

    func valid(region: String) -> Bool {
        guard Location(country: country, provider: provider, url: url).valid(region: region) else { return false }
        if provider == "AWS" {
            return accessKeyId?.hasPrefix("AKIA") == true && secretAccessKey?.isEmpty == false
        }
        return googleKey?.wholeMatch(of: /[A-Za-z0-9_+=\/-]{32,256}/) != nil
            && serviceAccount?.hasSuffix(".iam.gserviceaccount.com") == true
            && privateKey?.hasPrefix("-----BEGIN PRIVATE KEY-----") == true
    }
}

struct MobileProfile: Decodable {
    let exits: [String: MobileExit]

    static func decode(_ data: Data) throws -> MobileProfile {
        let decoder = JSONDecoder()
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

    static func receive(from file: URL, locations: [String: Location]) throws {
        let data = try Data(contentsOf: file)
        try FileManager.default.removeItem(at: file)
        let profile = try MobileProfile.decode(data)
        guard profile.exits.allSatisfy({ locations[$0]?.url == $1.url }) else {
            throw CocoaError(.fileReadCorruptFile)
        }
        try save(data)
        guard try load() == data else { throw CocoaError(.fileReadCorruptFile) }
        let receipt = file.deletingLastPathComponent().appending(path: "vpn-ready-\(profile.exits.count)")
        try Data().write(to: receipt)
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
