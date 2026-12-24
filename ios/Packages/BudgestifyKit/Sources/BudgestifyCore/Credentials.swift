import Foundation
import Security
import Synchronization

/// What signing in leaves on the device. Only ever in the Keychain: never in preferences, files or logs.
public struct Credentials: Hashable, Sendable, Codable {
    public let server: ServerAddress
    public let token: String
    public let userID: String

    public init(server: ServerAddress, token: String, userID: String) {
        self.server = server
        self.token = token
        self.userID = userID
    }
}

public protocol CredentialVault: Sendable {
    func read() -> Credentials?
    func save(_ credentials: Credentials)
    func delete()
}

/// The Keychain, on this device only and once it has been unlocked: a restored backup signs in again.
public struct KeychainVault: CredentialVault {
    private let service: String

    public init(service: String) { self.service = service }

    private var query: [CFString: Any] {
        [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: "app-session"]
    }

    public func read() -> Credentials? {
        var result: CFTypeRef?
        let query = query.merging([kSecReturnData: true]) { $1 }
        guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess, let data = result as? Data else { return nil }
        return try? JSONDecoder().decode(Credentials.self, from: data)
    }

    public func save(_ credentials: Credentials) {
        delete()
        let item: [CFString: Any] = [
            kSecValueData: try! JSONEncoder().encode(credentials),
            kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        SecItemAdd(query.merging(item) { $1 } as CFDictionary, nil)
    }

    public func delete() { SecItemDelete(query as CFDictionary) }
}
