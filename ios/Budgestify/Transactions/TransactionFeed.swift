import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Which Transactions a list shows.
struct TransactionFilter: Hashable {
    enum Kind: Hashable { case income, spending }

    var accountID: String?
    var categoryID: String?
    var householdID: String?
    var tag: String?
    var from: Day?
    var to: Day?
    var isUncategorised = false
    var isShared = false
    /// The User's own lines only, as in a personal Cap.
    var isMine = false
    var kind: Kind?
    var search = ""

    var isEmpty: Bool { self == TransactionFilter() }

    /// What the filter sheet sets, not the chips nor the search.
    var hasMore: Bool { accountID != nil || categoryID != nil || tag != nil || from != nil || to != nil }

    func query(cursor: String? = nil, limit: Int = 50) -> Operations.ListTransactions.Input.Query {
        let words = search.trimmingCharacters(in: .whitespaces)
        return .init(
            accountId: accountID, householdId: householdID, categoryId: categoryID, q: words.isEmpty ? nil : words, tag: tag, owner: isShared ? .shared : isMine ? .me : nil,
            sign: kind.map { $0 == .income ? ._in : .out }, excludeTransfers: kind == nil ? nil : true, uncategorised: isUncategorised ? true : nil,
            from: from, to: to, cursor: cursor, limit: limit)
    }
}

/// The Transactions of a filter, read page by page.
@Observable
final class TransactionFeed {
    struct DayGroup: Identifiable {
        let id: Day
        let transactions: [API.Transaction]
        /// Nil when the day has several currencies.
        let total: Money?
    }

    private(set) var days: [DayGroup] = []
    private(set) var isLoaded = false
    private(set) var failure: Failure?
    private(set) var hasMore = false
    @ObservationIgnored private var transactions: [API.Transaction] = []
    @ObservationIgnored private var cursor: String?
    /// What the rows answer to, and what is being asked for.
    private var shown = TransactionFilter()
    private var wanted = TransactionFilter()
    @ObservationIgnored private var latest = 0

    /// The rows are those of another filter.
    var isStale: Bool { shown != wanted }

    func load(_ filter: TransactionFilter, _ client: Client) async {
        // reading again keeps as many rows as there were: the place in the list does not move
        let limit = filter == shown ? min(max(transactions.count, 50), 200) : 50
        wanted = filter
        latest += 1
        let turn = latest
        await read {
            let page = try await client.listTransactions(query: filter.query(limit: limit)).ok.body.json
            guard turn == latest else { return nil }
            shown = filter
            return ([], page)
        }
        // the rows of another filter say nothing about this one
        if turn == latest, failure != nil, isStale {
            days = []
            transactions = []
            cursor = nil
            hasMore = false
            isLoaded = false
        }
    }

    func loadMore(_ client: Client) async {
        guard let cursor else { return }
        let filter = shown
        await read {
            let page = try await client.listTransactions(query: filter.query(cursor: cursor)).ok.body.json
            // the list was read again meanwhile
            return cursor == self.cursor ? (self.transactions, page) : nil
        }
    }

    private func read(_ page: () async throws -> ([API.Transaction], API.TransactionPage)?) async {
        do {
            guard let (before, page) = try await Failure.unwrapping({ try await page() }) else { return }
            transactions = before + page.transactions
            cursor = page.nextCursor
            hasMore = cursor != nil
            days = Self.group(transactions)
            isLoaded = true
            failure = nil
        } catch let error as Failure {
            failure = error
        } catch {}
    }

    /// The list is newest first: a day's rows follow each other.
    private static func group(_ all: [API.Transaction]) -> [DayGroup] {
        all.chunked { $0.date == $1.date }.map { rows in
            DayGroup(id: rows[0].date, transactions: rows, total: Money.sum(rows.filter { $0.transferId == nil }.map(\.amount)))
        }
    }
}

extension Array {
    /// Consecutive elements that belong together.
    func chunked(by belongs: (Element, Element) -> Bool) -> [[Element]] {
        reduce(into: []) { groups, element in
            if let last = groups.last?.last, belongs(last, element) { groups[groups.count - 1].append(element) } else { groups.append([element]) }
        }
    }
}
