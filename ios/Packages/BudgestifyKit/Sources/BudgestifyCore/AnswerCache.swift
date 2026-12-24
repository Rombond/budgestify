import CryptoKit
import Foundation
import Synchronization

/// The last known answers of the server, so that every screen can be read offline. One folder per User of a server.
struct AnswerCache: Sendable {
    struct Answer: Codable {
        let date: Date
        let body: Data
    }

    private let root: URL
    private let folder: URL
    private let gate = Gate()

    private final class Gate: Sendable { let isClosed = Mutex(false) }

    init(root: URL, credentials: Credentials) {
        self.root = root.appending(path: "Answers")
        folder = self.root.appending(path: Self.hash("\(credentials.server.url) \(credentials.userID)"))
    }

    func read(_ path: String) -> Answer? {
        guard let data = try? Data(contentsOf: file(path)) else { return nil }
        return try? PropertyListDecoder().decode(Answer.self, from: data)
    }

    /// `date` is when it was asked: an answer that took longer than a newer one does not replace it.
    func save(_ body: Data, for path: String, askedAt date: Date) {
        guard let data = try? PropertyListEncoder().encode(Answer(date: date, body: body)) else { return }
        gate.isClosed.withLock { isClosed in
            guard !isClosed, read(path).map({ $0.date <= date }) ?? true else { return }
            try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try? data.write(to: file(path), options: .protected)
        }
    }

    /// An answer still on its way is not kept after that.
    func close() { gate.isClosed.withLock { $0 = true } }

    /// Forgets what other Users of this device left.
    func deleteOthers() {
        let folders = (try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)) ?? []
        for other in folders where other.lastPathComponent != folder.lastPathComponent { try? FileManager.default.removeItem(at: other) }
    }

    static func deleteAll(root: URL) { try? FileManager.default.removeItem(at: root.appending(path: "Answers")) }

    private func file(_ path: String) -> URL { folder.appending(path: Self.hash(path)) }

    private static func hash(_ text: String) -> String {
        SHA256.hash(data: Data(text.utf8)).map { byte in String(UInt16(byte) + 256, radix: 16).dropFirst() }.joined()
    }
}

extension Data.WritingOptions {
    /// Unreadable until the device has been unlocked once since it started.
    static var protected: Data.WritingOptions { [.atomic, .completeFileProtectionUntilFirstUserAuthentication] }
}
