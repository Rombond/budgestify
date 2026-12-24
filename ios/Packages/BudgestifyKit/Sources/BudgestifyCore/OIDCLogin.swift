import CryptoKit
import Foundation

/// One OIDC login (ADR 0023): the app opens `url` in the system's login browser, which comes back on `budgestify://auth`.
public struct OIDCLogin: Sendable {
    public static let callbackScheme = "budgestify"

    public let server: ServerAddress
    public let verifier: String

    public init(server: ServerAddress) {
        self.server = server
        verifier = Self.base64URL(SymmetricKey(size: .bits256).withUnsafeBytes { Data($0) })
    }

    public static func challenge(of verifier: String) -> String { base64URL(Data(SHA256.hash(data: Data(verifier.utf8)))) }

    public var url: URL {
        server.api.appending(path: "auth/oidc/login").appending(queryItems: [.init(name: "appChallenge", value: Self.challenge(of: verifier))])
    }

    /// The code the server put in the callback, or why it refused.
    func code(from callback: URL) throws(Failure) -> String {
        guard callback.scheme == Self.callbackScheme, callback.host() == "auth",
            let items = URLComponents(url: callback, resolvingAgainstBaseURL: false)?.queryItems
        else { throw .unexpected }
        if let error = items.first(where: { $0.name == "error" })?.value { throw .refused(APIRefusal(status: 403, code: error)) }
        guard let code = items.first(where: { $0.name == "code" })?.value, !code.isEmpty else { throw .unexpected }
        return code
    }

    private static func base64URL(_ data: Data) -> String {
        data.base64EncodedString().replacing("+", with: "-").replacing("/", with: "_").replacing("=", with: "")
    }
}
