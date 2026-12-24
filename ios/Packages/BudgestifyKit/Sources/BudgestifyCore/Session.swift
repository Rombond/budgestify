import BudgestifyAPI
import Foundation
import Observation
import OpenAPIRuntime

/// Who is signed in on this device, and where.
@MainActor
@Observable
public final class Session {
    /// The calls of the signed-in User, nil before sign-in.
    public private(set) var connection: Connection?
    /// The last server used: its address is not asked again after signing out.
    public private(set) var server: ServerAddress?
    /// The server ended the session, the User did not.
    public private(set) var hasExpired = false
    /// New entries on their way to the server. They outlive the session.
    public let outbox: Outbox

    private let vault: any CredentialVault
    private let transport: any ClientTransport
    private let folder: URL
    private let deviceName: String
    private let patience: Duration
    private var serverFile: URL { folder.appending(path: "server.json") }

    /// `folder` keeps the last known data and the entries to send; `patience` is how long a reading waits for the server when its last answer is known.
    public init(vault: any CredentialVault, transport: any ClientTransport, folder: URL, deviceName: String, patience: Duration = .seconds(5)) {
        self.patience = patience
        self.vault = vault
        self.transport = transport
        self.folder = folder
        self.deviceName = String(deviceName.prefix(100))
        outbox = Outbox(file: folder.appending(path: "Outbox.json"))
        server = (try? Data(contentsOf: serverFile)).flatMap { try? JSONDecoder().decode(ServerAddress.self, from: $0) }
        if let credentials = vault.read() { connect(credentials, isRestored: true) }
    }

    /// The system may start the app before the device was unlocked: nothing could be read then.
    public func readAgain() {
        outbox.readAgain()
        guard connection == nil, let credentials = vault.read() else { return }
        connect(credentials, isRestored: true)
    }

    public struct Found: Sendable {
        public let address: ServerAddress
        public let version: String
        public let providers: Components.Schemas.AuthProviders
    }

    /// Whether there is a Budgestify server at an address, and how its Users sign in.
    public func find(_ address: ServerAddress) async throws -> Found {
        let client = publicClient(address)
        return try await Failure.unwrapping {
            async let health = client.getHealth().ok.body.json
            async let providers = client.getAuthProviders().ok.body.json
            return try await Found(address: address, version: health.version, providers: providers)
        }
    }

    public func signIn(to address: ServerAddress, login: String, password: String) async throws {
        let request = Components.Schemas.AppLoginRequest(login: login, password: password, deviceName: deviceName)
        let client = publicClient(address)
        accept(try await Failure.unwrapping { try await client.appLogin(body: .json(request)).ok.body.json }, from: address)
    }

    public func register(
        on address: ServerAddress, login: String, displayName: String, password: String, invitation: String?, locale: String
    ) async throws {
        let request = Components.Schemas.AppRegisterRequest(
            login: login, displayName: displayName, password: password, locale: locale, invitation: invitation, deviceName: deviceName)
        let client = publicClient(address)
        accept(try await Failure.unwrapping { try await client.appRegister(body: .json(request)).created.body.json }, from: address)
    }

    /// Ends an OIDC login with what the login browser came back with.
    public func finish(_ login: OIDCLogin, callback: URL) async throws {
        let request = Components.Schemas.AppOidcRequest(code: try login.code(from: callback), verifier: login.verifier, deviceName: deviceName)
        let client = publicClient(login.server)
        accept(try await Failure.unwrapping { try await client.appOidcLogin(body: .json(request)).ok.body.json }, from: login.server)
    }

    /// Signs out here even when the server cannot be told; it then ends the session by itself after 90 days.
    public func signOut() async {
        guard let connection else { return }
        // first here: without network, the server takes long not to answer
        disconnect()
        hasExpired = false
        _ = try? await connection.client.logout()
    }

    /// Remembers the server to sign in to.
    public func choose(_ address: ServerAddress) {
        guard connection == nil else { return }
        server = address
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try? JSONEncoder().encode(address).write(to: serverFile, options: .protected)
    }

    /// Goes back to the choice of a server.
    public func forgetServer() {
        guard connection == nil else { return }
        server = nil
        hasExpired = false
        try? FileManager.default.removeItem(at: serverFile)
        AnswerCache.deleteAll(root: folder)
    }

    // MARK: -

    private func publicClient(_ address: ServerAddress) -> Client {
        Client(serverURL: address.api, transport: transport, middlewares: [ServerMiddleware()])
    }

    private func accept(_ session: Components.Schemas.AppSession, from address: ServerAddress) {
        let credentials = Credentials(server: address, token: session.token, userID: session.user.id)
        vault.save(credentials)
        connect(credentials, isRestored: false)
        connection?.cache.deleteOthers()
    }

    private func connect(_ credentials: Credentials, isRestored: Bool) {
        hasExpired = false
        if server != credentials.server { choose(credentials.server) }
        connection = Connection(credentials: credentials, isRestored: isRestored, transport: transport, folder: folder, patience: patience) { [weak self] ended in
            // a late answer to an older token says nothing about the current one
            guard let self, connection === ended else { return }
            disconnect()
            hasExpired = true
        }
    }

    /// The User signed out, or ended this session from another device, maybe because this one is lost: what it read goes too.
    /// The entries not sent yet stay.
    private func disconnect() {
        connection?.cache.close()
        AnswerCache.deleteAll(root: folder)
        vault.delete()
        connection = nil
    }
}

/// The calls of one signed-in User. A new sign-in makes a new one.
@MainActor
@Observable
public final class Connection: Identifiable {
    public let server: ServerAddress
    public let userID: String
    /// Read from the Keychain: nobody has just shown who they are.
    public let isRestored: Bool
    public private(set) var client: Client
    /// Never answers with the last known data: for what an update is built on.
    public private(set) var serverClient: Client
    @ObservationIgnored private var isReadingAgain = false
    /// When the data on screen was last fresh, nil while the server answers.
    public private(set) var offlineSince: Date?
    /// Changes with each write: screens read again what they show.
    public private(set) var revision = 0

    @ObservationIgnored let cache: AnswerCache
    @ObservationIgnored let patience: Patience

    init(credentials: Credentials, isRestored: Bool, transport: any ClientTransport, folder: URL, patience: Duration, onEnd: @escaping @MainActor (Connection) -> Void) {
        server = credentials.server
        userID = credentials.userID
        self.isRestored = isRestored
        let cache = AnswerCache(root: folder, credentials: credentials)
        self.cache = cache
        Task.detached(priority: .background) { cache.prune() }
        self.patience = Patience(patience)
        client = Client(serverURL: credentials.server.api, transport: transport)
        serverClient = Client(serverURL: credentials.server.api, transport: transport)
        let middleware = ServerMiddleware(
            token: credentials.token, readings: .init(cache: cache, patience: self.patience, transport: transport),
            onSessionEnded: { [weak self] in if let self { await onEnd(self) } },
            onLateAnswer: { [weak self] in await self?.readAgainSoon() },
            onAnswer: { [weak self] date in await self?.answered(date) })
        client = Client(serverURL: credentials.server.api, transport: transport, middlewares: [middleware])
        var strict = middleware
        strict.readings = nil
        serverClient = Client(serverURL: credentials.server.api, transport: transport, middlewares: [strict])
    }

    public func changed() { revision += 1 }

    /// A slow server gives its answers one after the other: once for all of them.
    private func readAgainSoon() {
        guard !isReadingAgain else { return }
        isReadingAgain = true
        Task {
            try? await Task.sleep(for: .milliseconds(500))
            isReadingAgain = false
            changed()
        }
    }

    /// Runs a write, then has the screens read again.
    @discardableResult
    public func write<T: Sendable>(_ call: (Client) async throws -> T) async throws -> T {
        let client = client
        let result = try await Failure.unwrapping { try await call(client) }
        changed()
        return result
    }

    private func answered(_ date: Date?) { if offlineSince != date { offlineSince = date } }
}
