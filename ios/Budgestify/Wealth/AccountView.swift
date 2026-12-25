import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// One Account: its balance, how it went, and its last Transactions or its holdings.
struct AccountView: View {
    struct Content: Sendable {
        let transactions: [API.Transaction]
        /// Three months of them.
        let page: API.TransactionPage
        let valuation: API.Valuation?
        /// Of an investment Account, the last one first.
        let operations: [API.Operation]
        /// Nil when nothing is planned on the Account.
        let projection: Projection?
    }

    private enum Sheet: Identifiable {
        case edit, move, history

        var id: Self { self }
    }

    let accountID: String
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.place) private var place
    @Environment(\.amounts) private var amounts
    @Environment(Connection.self) private var connection
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var sheet: Sheet?

    var body: some View {
        if let account = directory.account(accountID) {
            let today = directory.today
            AppList(loader) { client in
                async let page = client.listTransactions(query: .init(accountId: account.id, from: today.adding(months: -3), limit: 200)).ok.body.json
                async let valuation = account.isInvestment ? client.getAccountPortfolio(path: .init(accountId: account.id)).ok.body.json : nil
                async let projected = account.isInvestment || account.archived ? nil : client.getAccountProjection(path: .init(accountId: account.id)).ok.body.json
                async let operations = account.isInvestment ? client.listOperations(path: .init(accountId: account.id)).ok.body.json : []
                let read = try await page
                // nothing in three months does not mean nothing at all
                let latest =
                    read.transactions.isEmpty
                    ? try await client.listTransactions(query: .init(accountId: account.id, limit: 5)).ok.body.json.transactions : Array(read.transactions.prefix(5))
                // the screen is complete without it
                let projection = (try? await projected).flatMap { $0.items.isEmpty && $0.points.count < 2 && $0.overdue == 0 ? nil : $0 }
                return try await Content(
                    transactions: latest, page: read, valuation: valuation, operations: operations.reversed(),
                    projection: projection)
            } content: { content in
                BareSection {
                    Headline(caption: String(localized: .accountBalance(currency: account.currency)), money: account.balance) {
                        Text(origin(account)).font(.subheadline).foregroundStyle(.secondaryInk)
                        if let valuation = content.valuation, !valuation.positions.isEmpty { ValuationNotes(valuation: valuation) }
                    }
                }
                let balances = account.balances(before: content.page, since: today.adding(months: -3), today: today)
                if balances.count > 1, content.valuation?.positions.isEmpty != false {
                    Section {
                        ValueChart(
                            points: balances.map { .init(day: $0.day, value: $0.balance.plotted, text: amounts($0.balance)) }, color: account.tint, label: .accountChart
                        )
                        .listRowInsets(.init())
                        .listRowBackground(Color.card)
                    }
                }
                BankBalanceSection(account: account) { align(account) }
                if let valuation = content.valuation, !valuation.positions.isEmpty {
                    let allocation = Allocation(valuation.positions)
                    HoldingsCharts(allocation: allocation, accountID: account.id, householdID: nil)
                    Section {
                        ForEach(valuation.positions, id: \.security.id) { position in
                            RouteLink(.holding(securityID: position.security.id, accountID: account.id)) { PositionRow(position: position, hue: allocation.hue(of: position.security)) }
                        }
                    } header: {
                        SectionTitle(.portfolioHoldings)
                    }
                    .listRowBackground(Color.card)
                }
                OperationsSection(
                    operations: Array(content.operations.prefix(5)),
                    seeAll: content.operations.count > 5 ? { router.open(.operations(accountID: account.id), from: place) } : nil)
                // an investment Account usually has none
                if !account.isInvestment || !content.transactions.isEmpty {
                    Section {
                        if content.transactions.isEmpty { Text(.accountNoTransactions).foregroundStyle(.secondaryInk) }
                        ForEach(content.transactions, id: \.id) { transaction in
                            RouteLink(.transaction(id: transaction.id), hasChevron: false) { TransactionRow(transaction: transaction, subtitle: .dateAndCategory) }
                        }
                    } header: {
                        SectionTitle(title: .tabTransactions) {
                            SeeAll { router.open(.transactions(TransactionFilter(accountID: account.id)), from: place) }
                        }
                    }
                    .listRowBackground(Color.card)
                }
                if let projection = content.projection { ProjectionSection(projection: projection) }
                Section {
                    LabeledContent {
                        Text(owner(account))
                    } label: {
                        Text(.accountOwners)
                    }
                    if directory.canMove(account) {
                        Button {
                            sheet = .move
                        } label: {
                            Text(account.householdId == nil ? .accountsMoveStartIn : .accountsMoveStartOut)
                        }
                    }
                    Button {
                        sheet = .history
                    } label: {
                        FieldRow(title: .detailHistory, value: "")
                    }.foregroundStyle(.primary)
                }
                .listRowBackground(Color.card)
            }
            .navigationTitle(account.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if !account.isInvestment, !account.archived { ToolbarItem(placement: .topBarTrailing) { AddTransactionButton(accountID: account.id) } }
                if account.isInvestment, !account.archived { ToolbarItem(placement: .topBarTrailing) { AddOperationButton(accountID: account.id) } }
                if directory.canEdit(account) {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            sheet = .edit
                        } label: {
                            Label {
                                Text(.actionEdit)
                            } icon: {
                                Image(systemName: "pencil")
                            }
                        }
                    }
                }
            }
            .sheet(item: $sheet) { sheet in
                Group {
                    switch sheet {
                    case .edit: AccountForm(account: account)
                    case .move: AccountMoveSheet(account: account)
                    case .history: HistoryView { [accountID] in try await $0.getAccountHistory(path: .init(accountId: accountID)).ok.body.json }
                    }
                }
                .environment(directory)
            }
            .failureAlert(submitter)
        } else {
            MessageState(look: .noCategory, title: .errorNotFound)
        }
    }

    private func align(_ account: API.Account) {
        Task { await submitter.run { _ = try await connection.write { [id = account.id] in try await $0.alignAccountBalance(path: .init(accountId: id)).ok } } }
    }

    private func origin(_ account: API.Account) -> LocalizedStringResource {
        account.bankUpdatedAt.map { .accountSynced(when: $0.formatted(.relative(presentation: .named))) } ?? .accountByHand
    }

    private func owner(_ account: API.Account) -> String {
        if let household = account.householdId { return (directory.members[household] ?? []).map(\.displayName).formatted(.list(type: .and)) }
        return directory.name(of: account.ownerUserId) ?? ""
    }
}

extension API.Account {
    /// The balance at the end of each day, worked back from today's by taking away what moved since.
    nonisolated func balances(before page: API.TransactionPage, since: Day, today: Day) -> [(day: Day, balance: Money)] {
        // the page may stop before `since`: the oldest day it holds is then cut in the middle
        let oldest = page.nextCursor == nil ? since : page.transactions.last.map { $0.date.adding(days: 1) } ?? since
        var balance = self.balance
        var points = [(day: today, balance: balance)]
        for transaction in page.transactions where transaction.date <= today {
            // the day before a movement ends without it
            guard transaction.date > oldest, let before = Money.sum([balance, transaction.amount.negated]) else { break }
            balance = before
            let day = transaction.date.adding(days: -1)
            // a balance holds until the next movement: it does not slide towards it
            if let last = points.last, last.day > transaction.date { points.append((transaction.date, last.balance)) }
            if points.last?.day == day { points[points.count - 1].balance = balance } else { points.append((day, balance)) }
        }
        if let last = points.last, last.day > oldest { points.append((oldest, last.balance)) }
        return points.reversed()
    }
}

/// What an investment Account gained, and what its figures leave out.
private struct ValuationNotes: View {
    let valuation: API.Valuation
    @Environment(\.amounts) private var amounts

    var body: some View {
        let gain = amounts(valuation.gain, sign: .always)
        Text(valuation.simpleReturn?.signedPercent.map { .portfolioGainPercent(amount: gain, percent: $0) } ?? .portfolioGain(amount: gain))
            .font(.subheadline).foregroundStyle(valuation.gain.isNegative ? .danger : .income)
        Group {
            if valuation.incomplete > 0 { Text(.investIncompleteCount(count: valuation.incomplete)).foregroundStyle(.danger) }
            if valuation.positionsSource == .connector, let date = valuation.positionsSyncedAt, date.timeIntervalSinceNow < -7 * 86_400 {
                Text(.investStaleNote).foregroundStyle(.danger)
            }
            if valuation.positions.contains(where: { $0.costUnknown == true }) { Text(.investCostPartialNote).foregroundStyle(.secondaryInk) }
        }
        .font(.footnote)
    }
}

/// A security held: what it is worth, and what it gained or lost.
struct PositionRow: View {
    let position: API.PositionValue
    let hue: Hue

    var body: some View {
        Row(title: Text(position.security.symbol), subtitle: Text(position.security.name)) {
            SymbolBadge(security: position.security, hue: hue)
        } trailing: {
            if let value = position.referenceValue ?? position.value { AmountText(value) } else { Text(.holdingNoPrice).font(.footnote).foregroundStyle(.secondaryInk) }
            if let gained = position.simpleReturn?.signedPercent {
                Text(gained).font(.footnote.weight(.semibold)).foregroundStyle(position.gain?.isNegative == true ? .danger : .income)
            }
        }
    }
}

struct SymbolBadge: View {
    let security: API.Security
    /// Its colour in a ring, else one from its symbol.
    var hue: Hue?
    @ScaledMetric(relativeTo: .body) private var size = 40.0

    var body: some View {
        let hue = hue ?? Hue.person(security.symbol.unicodeScalars.reduce(0) { $0 + Int($1.value) })
        Circle().fill(hue.soft).frame(width: size, height: size)
            .overlay { Text(security.symbol.prefix(2)).font(.system(size: size * 0.34, weight: .semibold)).foregroundStyle(hue.ink) }
            .accessibilityHidden(true)
    }
}

extension String {
    /// A ratio written as text by the API ("0.0834") as "8,34 %".
    var percent: String? {
        Foundation.Decimal(string: self, locale: Locale(identifier: "en_US_POSIX"))?.formatted(.percent.precision(.fractionLength(0...2)))
    }
    /// The same with its sign: "+8,34 %".
    var signedPercent: String? {
        Foundation.Decimal(string: self, locale: Locale(identifier: "en_US_POSIX"))?.formatted(
            .percent.precision(.fractionLength(0...2)).sign(strategy: .always(includingZero: false)))
    }
    /// The price of a share: it can have more decimals than an amount of its currency.
    func price(in currency: String) -> String {
        Foundation.Decimal(string: self, locale: Locale(identifier: "en_US_POSIX"))?.formatted(
            .currency(code: currency).presentation(.standard).precision(.fractionLength((Money.digits(of: currency) ?? 2)...6))) ?? "\(self) \(currency)"
    }
    /// A quantity or a price ("38.5") in the reader's writing.
    var decimalText: String {
        Foundation.Decimal(string: self, locale: Locale(identifier: "en_US_POSIX"))?.formatted(.number.precision(.fractionLength(0...6))) ?? self
    }
}
