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
    /// Whose net worth: the joint Accounts of a Household are not in the User's.
    @State private var chosenID: String?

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
        let joint = directory.homes.filter { home in directory.accounts.contains { $0.householdId == home.id && !$0.archived } }
        // a Household the User left, or without any Account now, is no longer a choice
        let householdID = joint.contains { $0.id == chosenID } ? chosenID : nil
        return AppList(loader, key: householdID) { [householdID] client in
            async let now = client.getNetWorth(query: .init(householdId: householdID)).ok.body.json
            async let before = client.getNetWorth(query: .init(householdId: householdID, date: today.firstOfMonth.adding(days: -1))).ok.body.json
            return try await Content(now: now, lastMonth: before)
        } header: {
            // the User's net worth leaves the joint Accounts out: each Household has its own
            if !joint.isEmpty { BareSection { whose(joint, householdID) } }
        } content: { content in
            BareSection {
                Headline(caption: String(localized: .networthTitle) + " · " + content.now.currency, money: content.now.total) {
                    if let change = Money.sum([content.now.total, content.lastMonth.total.negated]) {
                        Text(.wealthThisMonth(amount: amounts(change, sign: .always)))
                            .font(.subheadline).foregroundStyle(change.isNegative ? .danger : .income)
                    }
                    if !content.now.incompleteAccountIds.isEmpty { Text(.wealthIncomplete).font(.footnote).foregroundStyle(.secondaryInk) }
                }
            }
            Section {
                VStack(spacing: 12) {
                    let shown = history.key?.base as? HistoryKey
                    if shown?.householdID == householdID || history.failure != nil {
                        ChartOrReason(
                            failure: shown == HistoryKey(period: period, householdID: householdID) ? nil : history.failure,
                            points: (history.value ?? []).map { .init(day: $0.date, value: $0.total.plotted, text: amounts($0.total)) }, label: .networthChart)
                    } else {
                        // never the curve of someone else under this amount
                        ProgressView().frame(maxWidth: .infinity, minHeight: 170)
                    }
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
                // with a single investment Account, its own page already shows the same holdings
                if directory.accounts.filter({ $0.isInvestment && !$0.archived }).count != 1 {
                    link(.portfolio, .wealthPortfolio, "briefcase", .hueBlueSolid)
                }
                link(.room, .wealthRoom, "gauge.with.dots.needle.33percent", .hueTealSolid)
            } header: {
                SectionTitle(.wealthInvestments)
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
        .task(id: HistoryID(key: HistoryKey(period: period, householdID: householdID), revision: connection.revision)) { [period, householdID] in
            await history.open(connection.client, key: HistoryKey(period: period, householdID: householdID)) {
                try await $0.getNetWorthHistory(
                    query: .init(householdId: householdID, from: period.months.map { today.adding(months: -$0) }, all: period.months == nil ? true : nil)
                ).ok.body.json
            }
        }
    }

    private func whose(_ joint: [API.Household], _ householdID: String?) -> some View {
        Menu {
            Picker(selection: $chosenID) {
                Text(.wealthMine).tag(String?.none)
                ForEach(joint, id: \.id) { Text(.wealthJoint(household: $0.name)).tag(Optional($0.id)) }
            } label: {
                Text(.scopeLabel)
            }
        } label: {
            HStack(spacing: 4) {
                Text(directory.household(householdID).map { .wealthJoint(household: $0.name) } ?? .wealthMine)
                Image(systemName: "chevron.up.chevron.down").imageScale(.small)
            }
            .font(.subheadline)
            .multilineTextAlignment(.leading)
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private struct HistoryKey: Hashable {
        let period: Period
        let householdID: String?
    }

    private struct HistoryID: Hashable {
        let key: HistoryKey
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
