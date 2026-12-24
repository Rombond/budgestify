import BudgestifyValues
import Foundation

/// What the widgets show. The app writes it; the widgets have neither the server's address nor the session.
nonisolated struct WidgetSnapshot: Codable, Hashable, Sendable {
    struct Cap: Codable, Hashable, Sendable {
        let categoryID: String
        let name: String
        let look: Look
        let left: Money
        let cap: Money
        let spent: Money
        /// The Household's name; the User's own Caps have none.
        var household: String?
    }

    struct Due: Codable, Hashable, Sendable {
        let name: String
        let look: Look
        let date: Day
        let amount: Money
    }

    let month: Day
    let leftToLive: Money?
    /// The closest to its limit first.
    let caps: [Cap]
    let due: [Due]
    var hidesAmounts: Bool
    /// The User's: their day is not always the device's.
    var timeZone: String?

    private static var file: URL? {
        (Bundle.main.object(forInfoDictionaryKey: "AppGroup") as? String)
            .flatMap { FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: $0) }?.appending(path: "widgets.json")
    }

    static func read() -> WidgetSnapshot? { file.flatMap { try? Data(contentsOf: $0) }.flatMap { try? JSONDecoder().decode(WidgetSnapshot.self, from: $0) } }

    func write() throws {
        guard var file = Self.file else { return }
        // readable by the widgets once the device was unlocked after it started
        try JSONEncoder().encode(self).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        // amounts stay out of backups; said each time, since each writing makes a new file
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try file.setResourceValues(values)
    }

    static func delete() { if let file { try? FileManager.default.removeItem(at: file) } }
}
