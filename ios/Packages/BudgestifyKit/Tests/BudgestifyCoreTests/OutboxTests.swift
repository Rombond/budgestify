import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import Foundation
import Testing

@MainActor
struct OutboxTests {
    let server = FakeServer()
    let vault = MemoryVault()
    let folder = temporaryFolder()
    let address = ServerAddress(typed: "budget.exemple.org")!
    let session: Session
    let coffee = Entry.Content.transaction(
        .init(
            accountId: "a1", amount: Money(minor: -5800, currency: "CAD"), date: Day("2026-12-22")!, description: "Café du Coin"))

    init() {
        vault.save(Credentials(server: address, token: "t", userID: "u1"))
        session = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone")
    }

    var keys: [String?] { server.calls.filter { $0.operation.hasPrefix("create") }.map { $0.header("Idempotency-Key") } }

    @Test func recordsRightAwayWithNetwork() async throws {
        server.answer("createTransaction", .json(201, Sample.transaction))
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .recorded)
        #expect(session.outbox.entries.isEmpty)
        #expect(keys.count == 1 && UUID(uuidString: keys[0] ?? "") != nil)
        #expect(server.calls[0].body.replacing(" ", with: "").contains(#""minor":"-5800""#))
    }

    @Test func sendsAgainWithTheSameKeyUntilAnAnswerComes() async throws {
        server.answer("createTransaction", .none, .html(502), .json(429, Sample.error("rate_limited")), .json(201, Sample.transaction))
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        for left in [1, 1, 0] {
            await session.outbox.send(on: session.connection!)
            #expect(session.outbox.entries.count == left)
        }
        #expect(keys.count == 4 && Set(keys).count == 1)
    }

    @Test func theFormDoesNotWaitForAServerThatDoesNotAnswer() async throws {
        let session = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone", patience: .milliseconds(50))
        let connection = try #require(session.connection)
        server.answer("createTransaction", .after(.seconds(1)), .json(201, Sample.transaction))
        let start = ContinuousClock.now
        #expect(try await session.outbox.submit(coffee, on: connection) == .waiting)
        #expect(start.duration(to: .now) < .milliseconds(900) && session.outbox.entries(of: connection).count == 1)
        // it is still on its way: nothing is sent twice
        await session.outbox.send(on: connection)
        #expect(session.outbox.entries.isEmpty && Set(keys).count == 1)
        #expect(connection.revision == 1, "the screens read the line that came in the meantime")
    }

    @Test func survivesTheAppBeingClosed() async throws {
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        let again = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone")
        #expect(again.outbox.entries == session.outbox.entries && again.outbox.entries.first?.content == coffee)
        server.answer("createTransaction", .json(201, Sample.transaction))
        await again.outbox.send(on: again.connection!)
        #expect(again.outbox.entries.isEmpty && Set(keys).count == 1)
        #expect(Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone").outbox.entries.isEmpty)
    }

    @Test func anEntryItCannotReadDoesNotTakeTheOthers() async throws {
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        let file = try #require(FileManager.default.subpaths(atPath: folder.path)?.first { $0.lowercased().contains("outbox") }.map { folder.appending(path: $0) })
        let text = try String(contentsOf: file, encoding: .utf8)
        try ("[{\"id\":\"from another version\"}," + text.dropFirst()).write(to: file, atomically: true, encoding: .utf8)
        let again = Session(vault: vault, transport: server, folder: folder, deviceName: "iPhone")
        #expect(again.outbox.entries == session.outbox.entries)
        #expect(FileManager.default.subpaths(atPath: folder.path)?.contains { $0.hasSuffix("unreadable.json") } == true)
    }

    @Test func keepsEntriesWhenTheSessionEnds() async throws {
        server.answer("createTransaction", .json(401, Sample.error("unauthorized")), .json(201, Sample.transaction))
        server.answer("appLogin", .json(200, Sample.session("t2")))
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        #expect(session.connection == nil && session.outbox.entries.count == 1)
        try await session.signIn(to: address, login: "camille", password: "pw")
        await session.outbox.send(on: session.connection!)
        #expect(session.outbox.entries.isEmpty && Set(keys).count == 1)
    }

    @Test func neverSendsTheEntriesOfAnotherUser() async throws {
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        server.answer("appLogin", .json(200, Sample.session("t2", user: "u2")))
        server.answer("createTransaction", .json(201, Sample.transaction))
        try await session.signIn(to: address, login: "alex", password: "pw")
        await session.outbox.send(on: session.connection!)
        #expect(session.outbox.entries.count == 1 && session.outbox.entries(of: session.connection!).isEmpty)
        #expect(keys.count == 1)
    }

    @Test func dropsAnEntryRecordedThenDeletedElsewhere() async throws {
        server.answer("createTransaction", .none, .json(409, Sample.error("already_recorded")))
        _ = try await session.outbox.submit(coffee, on: session.connection!)
        await session.outbox.send(on: session.connection!)
        #expect(session.outbox.entries.isEmpty)
    }

    @Test func aRefusalWhileTypingGoesBackToTheForm() async throws {
        server.answer("createTransaction", .json(400, Sample.error("bad_request")))
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .refused(APIRefusal(status: 400, code: "bad_request")))
        #expect(session.outbox.entries.isEmpty)
    }

    @Test func aRefusalLaterWaitsForThePersonAndLetsTheOthersThrough() async throws {
        server.answer("createTransaction", .none, .none, .json(404, Sample.error("not_found")), .json(201, Sample.transaction))
        _ = try await session.outbox.submit(coffee, on: session.connection!)
        _ = try await session.outbox.submit(coffee, on: session.connection!)
        await session.outbox.send(on: session.connection!)
        #expect(session.outbox.entries.map(\.refusal?.code) == ["not_found"])
        let sent = keys.count
        await session.outbox.send(on: session.connection!)
        #expect(keys.count == sent, "a refused entry is not sent again by itself")

        // a refused entry has not used its key: it can be corrected
        let refused = session.outbox.entries[0]
        guard case .transaction(var input) = refused.content else { return }
        input.accountId = "a2"
        #expect(refused.canChange)
        try session.outbox.replace(refused.id, with: .transaction(input))
        await session.outbox.send(on: session.connection!)
        #expect(session.outbox.entries.isEmpty)
    }

    @Test func anEntryThatMayHaveBeenRecordedCannotChange() async throws {
        _ = try await session.outbox.submit(coffee, on: session.connection!)
        #expect(session.outbox.entries[0].canChange == false)
        #expect(throws: Outbox.MayBeRecorded.self) { try session.outbox.replace(session.outbox.entries[0].id, with: coffee) }
    }

    @Test func sendsATransferToo() async throws {
        server.answer("createTransfer", .json(201, #"{"id":"x","out":\#(Sample.transaction),"in":\#(Sample.transaction)}"#))
        let transfer = Entry.Content.transfer(
            .init(
                fromAccountId: "a1", toAccountId: "a2", amount: Money(minor: 100, currency: "CAD"), date: Day("2026-12-22")!))
        #expect(try await session.outbox.submit(transfer, on: session.connection!) == .recorded)
        #expect(keys.count == 1 && keys[0] != nil)
    }

    @Test func twoSendsAtOnceSendEachEntryOnce() async throws {
        server.answer("createTransaction", .none, .json(201, Sample.transaction))
        _ = try await session.outbox.submit(coffee, on: session.connection!)
        let connection = session.connection!
        async let a: Void = session.outbox.send(on: connection)
        async let b: Void = session.outbox.send(on: connection)
        _ = await (a, b)
        #expect(keys.count == 2)
    }

    @Test func correctingAnEntryThatLeftMeanwhileIsNotSilent() async throws {
        server.answer("createTransaction", .none, .json(201, Sample.transaction))
        _ = try await session.outbox.submit(coffee, on: session.connection!)
        let second = try #require(session.outbox.entries.first)
        await session.outbox.send(on: session.connection!)
        #expect(throws: Outbox.AlreadySent.self) { try session.outbox.replace(second.id, with: coffee) }
    }

    @Test func entriesOfTheSameUserUnderAnotherAddressWaitForThePersonToSay() async throws {
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        await session.signOut()
        server.answer("appLogin", .json(200, Sample.session("t2")))
        server.answer("createTransaction", .json(201, Sample.transaction))
        let other = ServerAddress(typed: "http://192.168.1.10")!
        try await session.signIn(to: other, login: "camille", password: "pw")
        let connection = session.connection!
        await session.outbox.send(on: connection)
        #expect(session.outbox.entries(of: connection).isEmpty && keys.count == 1)
        #expect(session.outbox.entriesElsewhere(than: connection).map(\.server) == [address])
        try session.outbox.bring(to: connection)
        await session.outbox.send(on: connection)
        #expect(session.outbox.entries.isEmpty && Set(keys).count == 1 && server.calls.last?.baseURL == other.api)
    }

    @Test func entriesThatCouldNotBeReadAtLaunchComeBack() async throws {
        #expect(try await session.outbox.submit(coffee, on: session.connection!) == .waiting)
        // before the first unlock, neither the file nor the Keychain can be read
        let file = folder.appending(path: "Outbox.json").path
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file)
        let late = MemoryVault()
        let again = Session(vault: late, transport: server, folder: folder, deviceName: "iPhone")
        #expect(again.connection == nil && again.outbox.entries.isEmpty)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file)
        late.save(Credentials(server: address, token: "t", userID: "u1"))
        again.readAgain()
        #expect(again.connection?.userID == "u1" && again.outbox.entries.count == 1)
    }
}
