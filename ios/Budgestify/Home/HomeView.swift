import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

struct HomeView: View {
    struct Content: Sendable {
        let leftToLive: API.LeftToLive
        let toCategorise: Int
        let due: [API.DueItem]
        let caps: [CapSet]
        let recent: [API.Transaction]
        let warnings: HomeWarnings.Content
    }

    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.place) private var place
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var loader = Loader<Content>()

    var body: some View {
        let name = directory.me?.displayName ?? ""
        Group {
            if directory.accounts.isEmpty { NoAccountState() } else { list }
        }
        .rootTitle(name.isEmpty || name.count > 12 || typeSize.isAccessibilitySize ? Text(.homeGreetingShort) : Text(.greeting(name: name)))
        .toolbar { RootToolbar { AddTransactionButton() } }
    }

    private var list: some View {
        let today = directory.today
        let homes = directory.homes.map(\.id)
        let accounts = directory.everydayAccounts
        return AppList(loader, key: today) { client in
            async let leftToLive = client.getLeftToLive(query: .init(month: today.monthText)).ok.body.json
            async let suggestions = client.listCategorySuggestions(query: .init(countOnly: true)).ok.body.json
            async let due = client.listDueItems(query: .init(from: today.adding(days: -60), to: today.adding(days: 30))).ok.body.json
            async let caps = CapSet.read(client, month: today, households: homes)
            async let recent = client.listTransactions(query: .init(limit: 3)).ok.body.json
            async let warnings = HomeWarnings.Content.read(client, accounts: accounts)
            return try await Content(
                leftToLive: leftToLive, toCategorise: suggestions.uncategorised, due: due.toSettle, caps: caps, recent: recent.transactions, warnings: warnings)
        } content: { content in
            Section { LeftToLiveCard(value: content.leftToLive, today: today).listRowInsets(.init()).listRowBackground(Color.clear) }
            HomeWarnings(content: content.warnings)
            if content.toCategorise > 0 { ToCategoriseCard(count: content.toCategorise) }
            Section {
                if content.due.isEmpty { Text(.homeNothingUpcoming).foregroundStyle(.secondaryInk) }
                ForEach(content.due.prefix(3), id: \.self) { item in
                    RouteLink(.upcoming, hasChevron: false, showsOpen: false) { DueRow(item: item, subtitle: DueDate.near(item.date, today: today)) }
                }
            } header: {
                SectionTitle(title: .homeUpcoming) { SeeAll { router.open(.upcoming, from: place) } }
            }
            .listRowBackground(Color.openCard(router.isOpen(.upcoming, beside: place)))
            let atRisk = content.caps.atRisk
            if !atRisk.isEmpty {
                Section {
                    ForEach(atRisk.prefix(3), id: \.categoryId) { status in
                        RouteLink(.cap(categoryID: status.categoryId), hasChevron: false) { CapRow(status: status) }
                    }
                } header: {
                    SectionTitle(title: .homeCapsHeading) { SeeAll { router.tab = .budget } }
                }
                .listRowBackground(Color.card)
            }
            if !content.recent.isEmpty {
                Section {
                    ForEach(content.recent, id: \.id) { transaction in
                        RouteLink(.transaction(id: transaction.id), hasChevron: false) { TransactionRow(transaction: transaction, subtitle: .date) }
                    }
                } header: {
                    SectionTitle(title: .homeRecent) { SeeAll { router.tab = .transactions } }
                }
                .listRowBackground(Color.card)
            }
        }
    }
}

extension [API.DueItem] {
    /// Overdue first, then what comes, by date. Settled and skipped ones are done.
    nonisolated var toSettle: [API.DueItem] {
        let open = filter { $0.state != .matched && $0.state != .skipped }.sorted { $0.date < $1.date }
        return open.filter { $0.state == .overdue } + open.filter { $0.state != .overdue }
    }
}

extension [CapSet] {
    /// The Caps over, then those the server says are near their limit, the most used first.
    var atRisk: [API.CapStatus] {
        flatMap { set in set.report.statuses.filter { $0.over || set.report.near.contains($0.categoryId) } }
            .sorted { ($0.over ? 1 : 0, $0.spent.ratio(to: $0.cap)) > ($1.over ? 1 : 0, $1.spent.ratio(to: $1.cap)) }
    }
}

extension [API.ForecastTotals] {
    /// The figure shown first: the User's currency, else the first one.
    func main(_ currency: String) -> API.ForecastTotals? { first { $0.currency == currency } ?? first }
}

/// The house: the month's Left to live, and where it comes from.
private struct LeftToLiveCard: View {
    let value: API.LeftToLive
    let today: Day
    @Environment(Directory.self) private var directory
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.verticalSizeClass) private var vertical

    var body: some View {
        let totals = (value.together ?? value.totals).main(directory.currency)
        let left = totals?.leftToLive ?? Money(minor: 0, currency: directory.currency)
        RouteLink(.leftToLive(), hasChevron: false) {
            VStack(alignment: .leading, spacing: 2) {
                HStack {
                    Text(.homeLtlHeading).font(.headline)
                    Spacer()
                    Image(systemName: "chevron.forward").font(.body.weight(.semibold)).accessibilityHidden(true)
                }
                Text(.homeUntil(month: today.monthName, day: String(today.lastOfMonth.day))).font(.subheadline).opacity(0.75)
                AmountText(left).font(.largeTitle.bold()).minimumScaleFactor(0.5).lineLimit(1)
                OtherCurrencies(value: value).font(.footnote).opacity(0.75)
                Spacer(minLength: typeSize.isAccessibilitySize || vertical == .compact ? 24 : 150)
                Parts(value: value, currency: left.currency)
            }
            .foregroundStyle(.ink)
            .padding(EdgeInsets(top: 20, leading: 20, bottom: 12, trailing: 20))
            .background { HouseScene(height: 220) }
            .clipShape(.rect(cornerRadius: 28))
            .accessibilityElement(children: .combine)
        }
        .buttonStyle(.plain)
    }

    private struct Parts: View {
        let value: API.LeftToLive
        let currency: String
        @Environment(Directory.self) private var directory

        var body: some View {
            let parts = (value.parts ?? []).compactMap { part in
                part.totals.main(currency).map { (id: part.householdId, amount: $0.leftToLive) }
            }.filter { !$0.amount.isZero }
            if !parts.isEmpty {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 12) { figures(Array(parts.prefix(1))) }
                    VStack(alignment: .leading, spacing: 8) { figures(Array(parts.prefix(1))) }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.card.opacity(0.94), in: .rect(cornerRadius: 20))
                .padding(.horizontal, -8)
            }
        }

        @ViewBuilder private func figures(_ parts: [(id: String, amount: Money)]) -> some View {
            Figure(symbol: "person", title: .homeLtlOwn, amount: value.totals.main(currency)?.leftToLive ?? Money(minor: 0, currency: currency))
            ForEach(parts, id: \.id) { part in
                Figure(symbol: "house", title: .homeLtlPart(household: directory.household(part.id)?.name ?? ""), amount: part.amount)
            }
        }
    }

    private struct Figure: View {
        let symbol: String
        let title: LocalizedStringResource
        let amount: Money

        var body: some View {
            HStack(spacing: 8) {
                Image(systemName: symbol).foregroundStyle(.secondaryInk).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 0) {
                    Text(title).font(.caption).foregroundStyle(.secondaryInk)
                    AmountText(amount).font(.subheadline.weight(.semibold))
                }
                .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

private struct ToCategoriseCard: View {
    let count: Int
    @Environment(Router.self) private var router
    @Environment(\.place) private var place

    var body: some View {
        let isOpen = router.isOpen(.toCategorise, beside: place)
        Section {
            Button {
                // beside the list where there is room, over it elsewhere
                if place.column == .first { router.open(.toCategorise, from: place) } else { router.sheet = .categorise }
            } label: {
                HStack {
                    Row(title: Text(.homeToCategorise(count: count)).fontWeight(.semibold), subtitle: Text(time)) {
                        IconTile(Look("tag", .yellow))
                    } trailing: {
                        EmptyView()
                    }
                    Chevron()
                }
            }
            .foregroundStyle(.primary)
            .accessibilityAddTraits(isOpen ? .isSelected : [])
            .listRowBackground(Color.openCard(isOpen))
        }
    }

    /// About ten seconds each.
    private var time: LocalizedStringResource { count < 6 ? .homeLessThanAMinute : .homeMinutes(count: (count + 5) / 6) }
}

/// Nothing to show before a first Account.
struct NoAccountState: View {
    @Environment(Router.self) private var router

    var body: some View {
        MessageState(look: Look("building.columns", .green), title: .homeEmptyTitle, message: .homeEmptyMessage) {
            Button {
                router.sheet = .settings(.banks)
            } label: {
                Text(.homeEmptyBank).mainAction()
            }.buttonStyle(.main)
            Button {
                router.sheet = .newAccount
            } label: {
                Text(.homeEmptyByHand)
            }.buttonStyle(.borderless)
        }
    }
}

/// "+" in the toolbar.
struct AddTransactionButton: View {
    var accountID: String?
    var householdID: String?
    @Environment(Router.self) private var router

    var body: some View {
        Button {
            router.sheet = .newTransaction(accountID: accountID, householdID: householdID)
        } label: {
            Label {
                Text(.txNew)
            } icon: {
                Image(systemName: "plus")
            }
        }
    }
}
