import Foundation

/// Where a Budgestify server is: "https://budget.exemple.org", without the API's path.
public struct ServerAddress: Hashable, Sendable, Codable {
    public let url: URL

    /// Completes what a person types ("budget.exemple.org"), always with https. Nil when it is not an address, or when it would send
    /// the token in clear over the internet: plain http is for a server on one's own network, and only when it is typed. The phone
    /// leaves that network, and another one may have something else at the same address.
    public init?(typed: String) {
        let text = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, var parts = URLComponents(string: text.contains("://") ? text : "https://" + text),
            let host = parts.host?.lowercased(), !host.isEmpty, parts.user == nil, parts.password == nil
        else { return nil }
        parts.scheme = parts.scheme?.lowercased()
        guard parts.scheme == "https" || (parts.scheme == "http" && Self.isLocal(host)) else { return nil }
        parts.host = host
        parts.query = nil
        parts.fragment = nil
        while parts.path.hasSuffix("/") { parts.path.removeLast() }
        // the address of a page of the web app, copied from the browser
        for page in ["/login", "/register"] where parts.path.hasSuffix(page) { parts.path.removeLast(page.count) }
        guard let url = parts.url else { return nil }
        self.url = url
    }

    public var api: URL { url.appending(path: "api/v1") }

    /// What people recognise: "budget.exemple.org".
    public var name: String { url.absoluteString.replacing(/^https?:\/\//, with: "") }

    /// False with plain http: the password and the token can be read on the way.
    public var isEncrypted: Bool { url.scheme == "https" }

    /// On one's own network, where a server may have no certificate.
    public var isLocal: Bool { url.host(percentEncoded: false).map(Self.isLocal) ?? false }

    private static func isLocal(_ host: String) -> Bool {
        if host == "localhost" || host.hasSuffix(".local") || host == "[::1]" || host == "::1" { return true }
        let numbers = host.split(separator: ".", omittingEmptySubsequences: false).map { UInt8($0) }
        if numbers.count == 4, !numbers.contains(nil) {
            return switch (numbers[0]!, numbers[1]!) {
            case (10, _), (127, _), (192, 168), (172, 16...31), (169, 254): true
            default: false
            }
        }
        return !host.contains(".") && !host.contains(":")
    }
}

/// The link an Admin gives so that someone can register: "https://budget.exemple.org/register#invite=…".
/// After the "#", the token is never sent to a server or written in its logs. Older links have it after a "?".
public struct InvitationLink: Hashable, Sendable {
    public let address: ServerAddress
    public let token: String

    public init?(typed: String) {
        let text = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let address = ServerAddress(typed: text), let link = URLComponents(string: text) else { return nil }
        // read like a query
        let fragment = link.percentEncodedFragment.flatMap { URLComponents(string: "?" + $0) }
        let items = (fragment?.queryItems ?? []) + (link.queryItems ?? [])
        guard let token = items.first(where: { $0.name == "invite" })?.value, !token.isEmpty else { return nil }
        self.address = address
        self.token = token
    }
}
