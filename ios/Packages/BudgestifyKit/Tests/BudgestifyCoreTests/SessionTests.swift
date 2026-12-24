import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import Foundation
import Testing

struct ServerAddressTests {
    @Test(arguments: [
        ("budget.exemple.org", "https://budget.exemple.org"), (" Budget.Exemple.org/ ", "https://budget.exemple.org"),
        ("https://budget.exemple.org:8443", "https://budget.exemple.org:8443"), ("exemple.org/budget/", "https://exemple.org/budget"),
        ("https://budget.exemple.org/login?next=/", "https://budget.exemple.org"), ("192.168.1.20:8080", "https://192.168.1.20:8080"),
        ("localhost:8080", "https://localhost:8080"), ("nas", "https://nas"), ("http://127.0.0.1:8080", "http://127.0.0.1:8080"), ("http://nas:8080", "http://nas:8080"),
        ("https://nas.local", "https://nas.local"),
    ])
    func completesWhatIsTyped(typed: String, url: String) { #expect(ServerAddress(typed: typed)?.url.absoluteString == url) }

    /// What the sign-in screens warn with.
    @Test func knowsWhenThePasswordWouldGoInClear() {
        #expect(ServerAddress(typed: "http://192.168.1.20:8080")?.isEncrypted == false)
        #expect(ServerAddress(typed: "192.168.1.20:8080")?.isEncrypted == true)
        #expect(ServerAddress(typed: "192.168.1.20:8080")?.isLocal == true && ServerAddress(typed: "exemple.org")?.isLocal == false)
    }

    /// The token is after a "#", or after a "?" in the older links.
    @Test(arguments: ["#", "?"])
    func readsAnInvitationLink(mark: String) {
        let link = InvitationLink(typed: " https://exemple.org/budget/register\(mark)invite=a%2Bb ")
        #expect(link?.address.url.absoluteString == "https://exemple.org/budget" && link?.token == "a+b")
        #expect(InvitationLink(typed: "https://exemple.org/register") == nil)
        #expect(InvitationLink(typed: "https://exemple.org/register\(mark)invite=") == nil)
    }

    @Test(arguments: ["", "   ", "ftp://exemple.org", "http://exemple.org", "http://8.8.8.8", "https://", "a b", "https://user:pw@exemple.org"])
    func refusesAnAddressThatIsNotOneOrWouldSendTheTokenInClear(typed: String) { #expect(ServerAddress(typed: typed) == nil) }
}

@MainActor
struct SessionTests {
    let server = FakeServer()
    let vault = MemoryVault()
    let folder = temporaryFolder()
    let address = ServerAddress(typed: "budget.exemple.org")!

    func session() -> Session { Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone de Camille") }

    @Test func findsAServerBeforeAskingForAPassword() async throws {
        server.answer("getHealth", .json(200, #"{"status":"ok","version":"1.4.0"}"#))
        server.answer("getAuthProviders", .json(200, #"{"password":true,"oidc":true,"setupRequired":false}"#))
        let found = try await session().find(address)
        #expect(found.version == "1.4.0" && found.providers.oidc)
        #expect(server.calls.allSatisfy { $0.baseURL.absoluteString == "https://budget.exemple.org/api/v1" })
    }

    @Test func keepsTheTokenAndSendsItAfterwards() async throws {
        server.answer("appLogin", .json(200, Sample.session("secret")))
        server.answer("getMe", .json(200, Sample.user()))
        let session = session()
        try await session.signIn(to: address, login: "camille", password: "pw")
        #expect(vault.read() == Credentials(server: address, token: "secret", userID: "u1"))
        let connection = try #require(session.connection)
        _ = try await connection.client.getMe().ok.body.json
        #expect(server.calls[0].header("Authorization") == nil)
        #expect(server.calls[0].body.contains("iPhone de Camille"))
        #expect(server.calls[1].header("Authorization") == "Bearer secret")
        #expect(self.session().connection?.userID == "u1", "a new launch is still signed in")
    }

    /// The app opens its lock after a password, never because the token could be read again.
    @Test func aSessionFoundAgainIsNotASignIn() async throws {
        let session = session()
        vault.save(Credentials(server: address, token: "kept", userID: "u1"))
        #expect(session.connection == nil, "started before the device was unlocked")
        session.readAgain()
        #expect(session.connection?.isRestored == true)
        await session.signOut()
        server.answer("appLogin", .json(200, Sample.session("new")))
        try await session.signIn(to: address, login: "camille", password: "pw")
        #expect(session.connection?.isRestored == false)
    }

    @Test func saysWhyALoginIsRefused() async {
        server.answer("appLogin", .json(401, Sample.error("invalid_credentials")))
        let session = session()
        await #expect(throws: Failure.refused(APIRefusal(status: 401, code: "invalid_credentials"))) {
            try await session.signIn(to: address, login: "camille", password: "bad")
        }
        #expect(session.connection == nil && vault.read() == nil)
    }

    @Test func goesBackToSignInWhenTheServerEndsTheSession() async throws {
        vault.save(Credentials(server: address, token: "old", userID: "u1"))
        server.answer("getMe", .json(401, Sample.error("unauthorized")))
        let session = session()
        let connection = try #require(session.connection)
        await #expect(throws: Failure.sessionEnded) { try await Failure.unwrapping { try await connection.client.getMe() } }
        #expect(session.connection == nil && session.hasExpired && vault.read() == nil)
        #expect(session.server == address, "the address is not asked again")
    }

    @Test func aLateAnswerToTheOldTokenDoesNotEndTheNewSession() async throws {
        vault.save(Credentials(server: address, token: "old", userID: "u1"))
        server.answer("appLogin", .json(200, Sample.session("new")))
        server.answer("getMe", .json(200, Sample.user()), .json(401, Sample.error("unauthorized")))
        let session = session()
        let old = try #require(session.connection)
        try await session.signIn(to: address, login: "camille", password: "pw")
        _ = try await session.connection?.client.getMe()
        _ = try? await old.client.getMe()
        #expect(session.connection != nil && vault.read()?.token == "new")
        let answers = try FileManager.default.subpathsOfDirectory(atPath: folder.appending(path: "Answers").path)
        #expect(answers.count == 2, "the folder of the User and the answer of the new session")
    }

    @Test func signingOutForgetsTheTokenEvenWithoutNetwork() async throws {
        vault.save(Credentials(server: address, token: "old", userID: "u1"))
        let session = session()
        await session.signOut()
        #expect(session.connection == nil && !session.hasExpired && vault.read() == nil)
        #expect(server.calls.first?.operation == "logout" && server.calls.first?.header("Authorization") == "Bearer old")
    }

    @Test func anAnswerThatComesAfterSigningOutIsNotKept() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .after(.milliseconds(200)), .json(200, Sample.user()))
        let session = session()
        let client = try #require(session.connection?.client)
        let reading = Task { try await client.getMe() }
        while !server.calls.contains(where: { $0.operation == "getMe" }) { try await Task.sleep(for: .milliseconds(5)) }
        await session.signOut()
        _ = await reading.result
        #expect(!FileManager.default.fileExists(atPath: folder.appending(path: "Answers").path))
    }

    /// Ended from the web because the device is lost, for one.
    @Test func aSessionTheServerEndedLeavesNoAnswerButKeepsTheEntries() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .json(200, Sample.user()), .json(401, Sample.error("unauthorized")))
        let session = session()
        let connection = try #require(session.connection)
        let answers = folder.appending(path: "Answers")
        let input = Components.Schemas.TransactionInput(accountId: "a1", amount: .init(minor: -5800, currency: "CAD"), date: Day("2026-12-22")!)
        #expect(try await session.outbox.submit(.transaction(input), on: connection) == .waiting)
        _ = try await connection.client.getMe()
        #expect(try FileManager.default.contentsOfDirectory(atPath: answers.path).count == 1)
        _ = try? await connection.client.getMe()
        #expect(session.connection == nil && session.hasExpired)
        #expect(!FileManager.default.fileExists(atPath: answers.path))
        #expect(session.outbox.entries.count == 1)
    }

    @Test func showsTheLastKnownAnswerOffline() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .json(200, Sample.user()), .none, .html(502), .json(200, Sample.user()))
        let connection = try #require(session().connection)
        for (offline, _) in [(false, 1), (true, 2), (true, 3), (false, 4)] {
            #expect(try await connection.client.getMe().ok.body.json.login == "camille")
            #expect((connection.offlineSince != nil) == offline)
        }
        await #expect(throws: Failure.unreachable) { try await Failure.unwrapping { try await connection.client.listHouseholds() } }
    }

    @Test func theKeptAnswersStayOutOfBackupsAndOldOnesAreDropped() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .json(200, Sample.user()))
        server.answer("listHouseholds", .json(200, "[]"))
        let client = try #require(session().connection?.client)
        _ = try await client.getMe().ok.body.json
        let root = folder.appending(path: "Answers")
        #expect(try root.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup == true)
        let kept = try #require(FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil).first)
        let old = try #require(FileManager.default.contentsOfDirectory(at: kept, includingPropertiesForKeys: nil).first)
        try FileManager.default.setAttributes([.modificationDate: Date.now.addingTimeInterval(-61 * 24 * 3600)], ofItemAtPath: old.path)
        _ = try await client.listHouseholds().ok.body.json
        #expect(try FileManager.default.contentsOfDirectory(atPath: kept.path).count == 2)
        // the next launch drops them, beside the rest
        let next = session()
        for _ in 1...200 where FileManager.default.fileExists(atPath: old.path) { try await Task.sleep(for: .milliseconds(20)) }
        #expect(try FileManager.default.contentsOfDirectory(atPath: kept.path).count == 1 && next.connection != nil)
        #expect(!FileManager.default.fileExists(atPath: old.path))
    }

    /// Away from home a server often does not refuse, it never answers.
    @Test func doesNotWaitLongForAServerThatDoesNotAnswer() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .json(200, Sample.user()), .after(.seconds(60)), .json(200, Sample.user()))
        let session = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone de Camille", patience: .milliseconds(50))
        let connection = try #require(session.connection)
        _ = try await connection.client.getMe().ok.body.json
        let start = ContinuousClock.now
        #expect(try await connection.client.getMe().ok.body.json.login == "camille")
        #expect(start.duration(to: .now) < .seconds(10) && connection.offlineSince != nil)
        _ = try await connection.client.getMe().ok.body.json
        #expect(connection.offlineSince == nil, "it answers again")
    }

    @Test func aLateAnswerThatDiffersIsShown() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        let changed = Sample.user().replacing("\"displayName\":\"Camille\"", with: "\"displayName\":\"Cam\"")
        server.answer("getMe", .json(200, Sample.user()), .after(.milliseconds(200)), .json(200, changed))
        let session = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone de Camille", patience: .milliseconds(30))
        let connection = try #require(session.connection)
        for name in ["Camille", "Camille"] { #expect(try await connection.client.getMe().ok.body.json.displayName == name) }
        while connection.revision == 0 { try await Task.sleep(for: .milliseconds(20)) }
        #expect(connection.offlineSince == nil)
        #expect(try await connection.client.getMe().ok.body.json.displayName == "Cam")
        try await Task.sleep(for: .milliseconds(1200))
        #expect(connection.revision == 1, "read again once, not for ever")
    }

    @Test func afterAWriteTheOldAnswerIsNotShownInAHurry() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        let changed = Sample.user().replacing("\"displayName\":\"Camille\"", with: "\"displayName\":\"Cam\"")
        server.answer("getMe", .json(200, Sample.user()), .after(.milliseconds(300)), .json(200, changed))
        server.answer("changePassword", .json(204, ""))
        let session = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone de Camille", patience: .milliseconds(30))
        let connection = try #require(session.connection)
        _ = try await connection.client.getMe().ok.body.json
        try await connection.write { _ = try await $0.changePassword(body: .json(.init(currentPassword: "a", newPassword: "b"))) }
        #expect(try await connection.client.getMe().ok.body.json.displayName == "Cam")
    }

    @Test func waitsForASlowServerWhenNothingIsKnown() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .after(.milliseconds(300)), .json(200, Sample.user()))
        let session = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone de Camille", patience: .milliseconds(20))
        let connection = try #require(session.connection)
        #expect(try await connection.client.getMe().ok.body.json.login == "camille")
        #expect(connection.offlineSince == nil)
    }

    @Test func anotherUserNeverSeesTheAnswersOfTheFirst() async throws {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        server.answer("getMe", .json(200, Sample.user()), .none)
        server.answer("appLogin", .json(200, Sample.session("t2", user: "u2")))
        let session = session()
        _ = try await session.connection!.client.getMe()
        try await session.signIn(to: address, login: "alex", password: "pw")
        let connection = try #require(session.connection)
        await #expect(throws: Failure.unreachable) { try await Failure.unwrapping { try await connection.client.getMe() } }
    }
}

@MainActor
struct OIDCTests {
    let address = ServerAddress(typed: "budget.exemple.org")!

    @Test func followsPKCE() {
        // RFC 7636, appendix B
        #expect(OIDCLogin.challenge(of: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk") == "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
        let login = OIDCLogin(server: address)
        #expect(login.verifier.wholeMatch(of: /[A-Za-z0-9_-]{43}/) != nil && login.verifier != OIDCLogin(server: address).verifier)
        #expect(login.url.absoluteString == "https://budget.exemple.org/api/v1/auth/oidc/login?appChallenge=\(OIDCLogin.challenge(of: login.verifier))")
    }

    @Test func exchangesTheCodeWithItsVerifier() async throws {
        let server = FakeServer()
        server.answer("appOidcLogin", .json(200, Sample.session("secret")))
        let session = Session(vault: MemoryVault(), transport: server, folder: temporaryFolder(), deviceName: "iPhone")
        let login = OIDCLogin(server: address)
        try await session.finish(login, callback: URL(string: "budgestify://auth?code=abc")!)
        #expect(session.connection?.userID == "u1")
        #expect(server.calls[0].body.contains(login.verifier) && server.calls[0].body.contains("abc"))
    }

    @Test func saysWhyTheProviderRefused() async {
        let session = Session(vault: MemoryVault(), transport: FakeServer(), folder: temporaryFolder(), deviceName: "iPhone")
        await #expect(throws: Failure.refused(APIRefusal(status: 403, code: "invitation_required"))) {
            try await session.finish(OIDCLogin(server: address), callback: URL(string: "budgestify://auth?error=invitation_required")!)
        }
        await #expect(throws: Failure.unexpected) {
            try await session.finish(OIDCLogin(server: address), callback: URL(string: "budgestify://other?code=1")!)
        }
    }
}
