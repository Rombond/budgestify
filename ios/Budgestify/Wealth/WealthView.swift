import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

struct WealthView: View {
    enum Period: CaseIterable {
        case threeMonths, sixMonths, year, all

        var title: LocalizedStringResource {
            switch self {
            case .threeMonths: .periodThreeMonths
            case .sixMonths: .periodSixMonths
            case .year: .periodOneYear
            case .all: .periodAll
            }
        }
        var months: Int? {
            switch self {
            case .threeMonths: 3
            case .sixMonths: 6
            case .year: 12
            case .all: nil
            }
        }
    }

    struct Content: Sendable {
        let now: API.NetWorth
        let lastMonth: API.NetWorth
    }

    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.amounts) private var amounts
    @Environment(Connection.self) private var connection
    @State private var loader = Loader<Content>()
    @State private var history = Loader<[API.NetWorth]>()
    @State private var period = Period.year

    var body: some View {
        Group {
            if directory.accounts.isEmpty { NoAccountState() } else { list }
        }
        .rootTitle(Text(.tabWealth))
        .toolbar {
            RootToolbar {
                Button {
                    router.sheet = .newAccount
                } label: {
                    Label {
                        Text(.actionAdd)
                    } icon: {
                        Image(systemName: "plus")
                    }
                }
            }
        }
    }

    private var list: some View {
        let today = directory.today
        return AppList(loader) { client in
            async let now = client.getNetWorth().ok.body.json
            async let before = client.getNetWorth(query: .init(date: today.firstOfMonth.adding(days: -1))).ok.body.json
            return try await Content(now: now, lastMonth: before)
        } content: { content in
            BareSection {
                Headline(caption: String(localized: .networthTitle) + " · " + content.now.currency, money: content.now.total) {
                    if let change = Money.sum([content.now.total, content.lastMonth.total.negated]) {
                        Text(.wealthThisMonth(amount: amounts(change, sign: .always)))
                            .font(.subheadline).foregroundStyle(change.isNegative ? .danger : .income)
                    }
                    if directory.accounts.contains(where: { $0.householdId != nil && !$0.archived }) {
                        Text(.wealthPersonalOnly).font(.footnote).foregroundStyle(.secondaryInk)
                    }
                    if !content.now.incompleteAccountIds.isEmpty { Text(.wealthIncomplete).font(.footnote).foregroundStyle(.secondaryInk) }
                }
            }
            Section {
                VStack(spacing: 12) {
                    ChartOrReason(
                        failure: history.key == AnyHashable(period) ? nil : history.failure,
                        points: (history.value ?? []).map { .init(day: $0.date, value: $0.total.plotted, text: amounts($0.total)) }, label: .networthChart)
                    Picker(selection: $period) {
                        ForEach(Period.allCases, id: \.self) { Text($0.title).tag($0) }
                    } label: {
                        Text(.networthRange)
                    }
                    .pickerStyle(.segmented)
                }
                .padding(.bottom, 6)
                .listRowBackground(Color.card)
            }
            AccountSections()
            Section {
                link(.portfolio, .wealthPortfolio, "briefcase", .hueBlueSolid)
                link(.room, .wealthRoom, "gauge.with.dots.needle.33percent", .hueTealSolid)
                link(.cashflow, .wealthCashflow, "point.topleft.down.to.point.bottomright.curvepath", .hueGreenSolid)
                link(.reports, .wealthReports, "chart.bar", .huePinkSolid)
            } header: {
                SectionTitle(.wealthUnderstand)
            }
            .listRowBackground(Color.card)
            let away = directory.accounts.filter { $0.hidden || $0.archived }
            if !away.isEmpty {
                Section {
                    DisclosureGroup {
                        AccountRows(accounts: away)
                    } label: {
                        Text(.wealthPutAway).foregroundStyle(.secondaryInk)
                    }
                }
                .listRowBackground(Color.card)
            }
        }
        .task(id: HistoryID(period: period, revision: connection.revision)) { [period] in
            await history.open(connection.client, key: period) {
                try await $0.getNetWorthHistory(query: .init(from: period.months.map { today.adding(months: -$0) }, all: period.months == nil ? true : nil)).ok.body.json
            }
        }
    }

    private struct HistoryID: Hashable {
        let period: Period
        let revision: Int
    }

    private func link(_ route: Route, _ title: LocalizedStringResource, _ symbol: String, _ color: Color) -> some View {
        RouteLink(route) {
            Row(title: Text(title)) {
                SolidTile(symbol, color)
            } trailing: {
                EmptyView()
            }
        }
    }
}

/// The Accounts of every day, then the investments.
private struct AccountSections: View {
    @Environment(Directory.self) private var directory

    var body: some View {
        let everyday = directory.everydayAccounts
        let investments = directory.investmentAccounts
        if !everyday.isEmpty {
            Section {
                AccountRows(accounts: everyday)
            } header: {
                SectionTitle(.wealthAccounts)
            }.listRowBackground(Color.card)
        }
        if !investments.isEmpty {
            Section {
                AccountRows(accounts: investments)
            } header: {
                if everyday.isEmpty { SectionTitle(.wealthAccounts) }
            }.listRowBackground(Color.card)
        }
    }

}

private struct AccountRows: View {
    let accounts: [API.Account]
    @Environment(Directory.self) private var directory

    var body: some View {
        ForEach(accounts, id: \.id) { account in
            RouteLink(.account(id: account.id)) {
                Row(title: Text(account.name), subtitle: subtitle(account)) {
                    SolidTile(account.symbol, account.tint)
                } trailing: {
                    AmountText(account.balance)
                    if account.balanceIncomplete { Text(.investIncomplete).font(.footnote).foregroundStyle(.danger) }
                }
            }
        }
    }

    private func subtitle(_ account: API.Account) -> Text {
        if account.archived { return Text(.wealthIsArchived) }
        if account.hidden { return Text(.wealthIsHidden) }
        // a bank that feeds it and went silent for two days: the balance may be old
        if let date = account.bankUpdatedAt, date.timeIntervalSinceNow < -2 * 86_400 {
            return Text(.accountsStale(date: date.formatted(date: .abbreviated, time: .omitted))).foregroundStyle(.danger)
        }
        if account.driftPersistent == true { return Text(.accountsDriftBadge).foregroundStyle(.danger) }
        if let household = directory.household(account.householdId) { return Text(household.name) }
        if let date = account.bankUpdatedAt { return Text(.wealthUpdated(when: date.formatted(.relative(presentation: .named)))) }
        return Text(.accountByHand)
    }
}
