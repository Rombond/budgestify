import BudgestifyAPI
import Foundation
import Observation

/// A new Transaction or Transfer, from the moment it is typed until the server answers (ADR 0024).
public struct Entry: Identifiable, Hashable, Sendable, Codable {
    public enum Content: Hashable, Sendable, Codable {
        case transaction(Components.Schemas.TransactionInput)
        case transfer(Components.Schemas.TransferInput)
    }

    /// Its Idempotency-Key: the server records it once, however many times it is sent.
    public let id: UUID
    public fileprivate(set) var server: ServerAddress
    public let userID: String
    public let typedAt: Date
    public fileprivate(set) var content: Content
    /// It was sent and no answer came: the server may have recorded it.
    public fileprivate(set) var mayBeRecorded = false
    /// The server said no: a person has to correct or delete it.
    public fileprivate(set) var refusal: APIRefusal?

    /// The same key with another content is an error: an entry that may have been recorded is sent as it is first.
    public var canChange: Bool { !mayBeRecorded }
}

/// The entries waiting to be sent, on disk until each has an answer.
@MainActor
@Observable
public final class Outbox {
    public enum Result: Hashable, Sendable {
        case recorded
        /// No network: it will be sent later.
        case waiting
        /// Refused at once: back to the form, nothing is kept.
        case refused(APIRefusal)
    }

    public struct MayBeRecorded: Error {}
    /// The server has it: there is nothing left to change here.
    public struct AlreadySent: Error {}

    public private(set) var entries: [Entry]
    @ObservationIgnored private let file: URL
    /// False when the file is there but cannot be read: writing it again would lose what it holds.
    @ObservationIgnored private var canSave: Bool
    @ObservationIgnored private var sending: Task<Void, Never>?

    init(file: URL) {
        self.file = file
        (entries, canSave) = Self.read(file)
    }

    /// Before the first unlock of the device, the file is there and cannot be read.
    func readAgain() { if !canSave { (entries, canSave) = Self.read(file) } }

    private static func read(_ file: URL) -> ([Entry], canSave: Bool) {
        guard FileManager.default.fileExists(atPath: file.path) else { return ([], true) }
        guard let data = try? Data(contentsOf: file) else { return ([], false) }
        // one entry of another version of the app does not take the others with it
        let kept = (try? JSONDecoder().decode([Readable].self, from: data)) ?? [Readable(entry: nil)]
        if kept.contains(where: { $0.entry == nil }) {
            try? data.write(to: file.deletingPathExtension().appendingPathExtension("unreadable.json"), options: .protected)
        }
        return (kept.compactMap(\.entry), true)
    }

    private struct Readable: Decodable {
        let entry: Entry?

        init(entry: Entry?) { self.entry = entry }
        init(from decoder: any Decoder) { entry = try? Entry(from: decoder) }
    }

    /// What this User has waiting on this server.
    public func entries(of connection: Connection) -> [Entry] {
        entries.filter { $0.server == connection.server && $0.userID == connection.userID }
    }

    /// What the same User typed when this server, or a copy of it, was reached at another address.
    public func entriesElsewhere(than connection: Connection) -> [Entry] {
        entries.filter { $0.server != connection.server && $0.userID == connection.userID }
    }

    /// Sends them here from now on, under the same keys: a line the server has is not recorded twice.
    public func bring(to connection: Connection) throws {
        for i in entries.indices where entries[i].userID == connection.userID { entries[i].server = connection.server }
        try save()
    }

    /// Keeps an entry, then sends it. Throws only when the device could not keep it.
    public func submit(_ content: Entry.Content, on connection: Connection) async throws -> Result {
        let entry = Entry(id: UUID(), server: connection.server, userID: connection.userID, typedAt: .now, content: content)
        entries.append(entry)
        do { try save() } catch {
            entries.removeAll { $0.id == entry.id }
            throw error
        }
        await sendForAWhile(on: connection)
        guard let left = entries.first(where: { $0.id == entry.id }) else { return .recorded }
        guard let refusal = left.refusal else { return .waiting }
        remove(entry.id)
        return .refused(refusal)
    }

    public func replace(_ id: Entry.ID, with content: Entry.Content) throws {
        guard let i = entries.firstIndex(where: { $0.id == id }) else { throw AlreadySent() }
        guard entries[i].canChange else { throw MayBeRecorded() }
        entries[i].content = content
        entries[i].refusal = nil
        try save()
    }

    public func remove(_ id: Entry.ID) {
        entries.removeAll { $0.id == id }
        try? save()
    }

    /// Sends what waits, but does not hold a form for a server that never answers: the entries are kept, and still on their way.
    public func sendForAWhile(on connection: Connection) async {
        _ = await connection.patience.isEnough(for: Task { await send(on: connection) })
    }

    /// Sends what waits, one by one in the order it was typed, until the server stops answering.
    public func send(on connection: Connection) async {
        // whoever comes while entries are being sent waits, then sends what came in between
        while let sending { await sending.value }
        guard entries(of: connection).contains(where: { $0.refusal == nil }) else { return }
        let task = Task { await sendAll(on: connection) }
        sending = task
        await task.value
    }

    private func sendAll(on connection: Connection) async {
        defer { sending = nil }
        var hasRecorded = false
        while let entry = entries(of: connection).first(where: { $0.refusal == nil }) {
            // written before sending: if the app dies now, the entry is known to have been sent
            update(entry.id) { $0.mayBeRecorded = true }
            do {
                try await Failure.unwrapping { try await Self.send(entry, with: connection.client) }
                hasRecorded = true
                remove(entry.id)
            } catch Failure.refused(let refusal) where refusal.code == "already_recorded" {
                // recorded, then deleted elsewhere: it must not come back
                hasRecorded = true
                remove(entry.id)
            } catch Failure.refused(let refusal) where refusal.status < 500 && ![408, 429].contains(refusal.status) {
                // a refused entry has not used its key
                update(entry.id) {
                    $0.refusal = refusal
                    $0.mayBeRecorded = refusal.code == "key_reused"
                }
            } catch {
                break
            }
        }
        if hasRecorded { connection.changed() }
    }

    private nonisolated static func send(_ entry: Entry, with client: Client) async throws {
        let key = entry.id.uuidString
        switch entry.content {
        case .transaction(let input): _ = try await client.createTransaction(headers: .init(idempotencyKey: key), body: .json(input)).created
        case .transfer(let input): _ = try await client.createTransfer(headers: .init(idempotencyKey: key), body: .json(input)).created
        }
    }

    private func update(_ id: Entry.ID, _ change: (inout Entry) -> Void) {
        guard let i = entries.firstIndex(where: { $0.id == id }) else { return }
        change(&entries[i])
        try? save()
    }

    private func save() throws {
        guard canSave else { throw CocoaError(.fileReadNoPermission) }
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try JSONEncoder().encode(entries).write(to: file, options: .protected)
    }
}
