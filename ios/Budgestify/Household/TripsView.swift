import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The trips: Households with guests, for the time of a holiday.
struct TripsView: View {
    struct Summary: Sendable {
        /// By currency: the server gives no total, and nothing is converted here.
        let spent: [Money]
        let people: Int
        let first: Day?
        let last: Day?
    }

    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[String: Summary]>()

    var body: some View {
        let trips = directory.trips
        AppList(loader, key: trips.map(\.id)) { client in
            try await withThrowingTaskGroup(of: (String, Summary).self) { group in
                for trip in trips { group.addTask { (trip.id, try await Self.summary(client, trip)) } }
                var all: [String: Summary] = [:]
                for try await (id, summary) in group { all[id] = summary }
                return all
            }
        } content: { summaries in
            ForEach(trips.filter { !$0.archived }, id: \.id) { trip in
                Section { RouteLink(.trip(id: trip.id)) { TripCard(trip: trip, summary: summaries[trip.id]) }.listRowBackground(Color.hueTealSoft) }
            }
            let past = trips.filter(\.archived)
            if !past.isEmpty {
                Section {
                    ForEach(past, id: \.id) { trip in
                        RouteLink(.trip(id: trip.id)) {
                            Row(title: Text(trip.name), subtitle: Text(TripCard.dates(summaries[trip.id]))) {
                                SolidTile("airplane", .hueBlueSolid)
                            } trailing: {
                                VStack(alignment: .trailing) { ForEach(summaries[trip.id]?.spent ?? [], id: \.currency) { AmountText($0) } }
                            }
                        }
                    }
                } header: {
                    GroupTitle(title: String(localized: .tripsPast))
                }
                .listRowBackground(Color.card)
            }
            if !trips.isEmpty {
                Section {
                } footer: {
                    Text(.tripsFooter)
                }
            }
        }
        .overlay { if trips.isEmpty { MessageState(look: Look("airplane", .teal), title: .tripsNone, message: .tripsNoneMessage) } }
        .screenTitle(.householdTrips)
        .toolbar { ToolbarItem(placement: .topBarTrailing) { AddButton(sheet: .newHousehold(.trip)) } }
    }

    private nonisolated static func summary(_ client: Client, _ trip: API.Household) async throws -> Summary {
        async let shared = client.sharedLines(of: trip.id)
        async let balances = client.getBalances(path: .init(householdId: trip.id)).ok.body.json
        let lines = try await shared
        return try await Summary(
            spent: lines.spent, people: balances.members.count { !$0.former }, first: lines.last?.date, last: lines.first?.date)
    }
}

nonisolated extension Client {
    /// Every Shared line of a trip, newest first: its total needs them all.
    fileprivate func sharedLines(of householdID: String) async throws -> [API.Transaction] {
        var lines: [API.Transaction] = []
        var cursor: String?
        repeat {
            let page = try await listTransactions(query: .init(householdId: householdID, owner: .shared, excludeTransfers: true, cursor: cursor, limit: 200)).ok.body.json
            lines += page.transactions
            cursor = page.nextCursor
        } while cursor != nil
        return lines
    }
}

nonisolated extension [API.Transaction] {
    /// What was spent in each currency, the most used first.
    fileprivate var spent: [Money] {
        Dictionary(grouping: self, by: \.amount.currency).values.sorted { ($0.count, $1[0].amount.currency) > ($1.count, $0[0].amount.currency) }
            .compactMap { Money.sum($0.map(\.amount))?.negated }
    }
}

extension [Money] {
    fileprivate func text(_ amounts: AmountFormat) -> String? { isEmpty ? nil : map { amounts($0) }.formatted(.list(type: .and)) }
}

private struct TripCard: View {
    let trip: API.Household
    let summary: TripsView.Summary?
    @Environment(\.amounts) private var amounts

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Image(systemName: "airplane").font(.title2).padding(.bottom, 12).accessibilityHidden(true)
            Text(trip.name).font(.title2.bold())
            Text(details).font(.subheadline)
            if let spent = summary?.spent.text(amounts) { Text(.tripsSpent(amount: spent)).fontWeight(.semibold).padding(.top, 8) }
        }
        .foregroundStyle(.hueTealInk)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private var details: String {
        [Self.dates(summary), summary.map { String(localized: .tripsPeople(count: $0.people)) } ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// The days of its first and last lines: a trip has no dates of its own.
    static func dates(_ summary: TripsView.Summary?) -> String {
        guard let first = summary?.first, let last = summary?.last else { return "" }
        guard first != last else { return first.formatted(.dateTime.day().month(.wide).year()) }
        return (first.noon..<last.noon).formatted(.interval.day().month(.wide).year())
    }
}

/// One trip: where everyone stands, and what was spent.
struct TripView: View {
    struct Content: Sendable {
        let balances: API.Balances
        let transactions: [API.Transaction]
        let guests: [API.Guest]
    }

    let householdID: String
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @State private var loader = Loader<Content>()

    var body: some View {
        let trip = directory.household(householdID)
        AppList(loader) { [householdID] client in
            async let balances = client.getBalances(path: .init(householdId: householdID)).ok.body.json
            async let shared = client.sharedLines(of: householdID)
            async let guests = client.listGuests(path: .init(householdId: householdID)).ok.body.json
            return try await Content(balances: balances, transactions: shared, guests: guests)
        } content: { content in
            if let trip { Section { TripBalance(trip: trip, content: content).listRowInsets(.init()).listRowBackground(Color.clear) } }
            BalanceIssues(balances: content.balances)
            let rights = trip.map { SettlementRights($0, content.balances, directory) }
            if !content.balances.suggestions.isEmpty {
                Section {
                    ForEach(content.balances.suggestions, id: \.self) { payment in
                        Button {
                            if let trip { router.sheet = .settle(Payment(payment, content.balances, trip)) }
                        } label: {
                            Row(title: Text(content.balances.parties(from: payment.fromMemberId, to: payment.toMemberId, me: directory.me?.id))) {
                                Avatar(content.balances.name(payment.fromMemberId), hue: directory.hue(of: payment.fromMemberId))
                            } trailing: {
                                HStack {
                                    AmountText(payment.amount)
                                    if rights?.action(on: payment) != nil { Chevron() }
                                }
                            }
                        }
                        .foregroundStyle(.primary)
                        .allowsHitTesting(rights?.action(on: payment) != nil)
                    }
                } header: {
                    SectionTitle(.tripWhoOwes)
                }
                .listRowBackground(Color.card)
            }
            Section {
                if content.transactions.isEmpty { Text(.householdNothingShared).foregroundStyle(.secondaryInk) }
                ForEach(content.transactions, id: \.id) { transaction in
                    RouteLink(.transaction(id: transaction.id), hasChevron: false) {
                        Row(title: Text(transaction.title), subtitle: Text(payer(transaction))) {
                            IconTile(directory.category(transaction.categoryId)?.look ?? .noCategory)
                        } trailing: {
                            // a refund takes away from what the trip cost
                            AmountText(transaction.amount.negated)
                        }
                    }
                }
            } header: {
                SectionTitle(.tripSpending)
            }
            .listRowBackground(Color.card)
            if let trip { PeopleSection(household: trip, guests: content.guests) { _ in EmptyView() } }
            Section { RouteLink(.sharingHistory(householdID: householdID)) { Text(.sharingHistoryTitle).frame(maxWidth: .infinity, alignment: .leading) } }
                .listRowBackground(Color.card)
        }
        .navigationTitle(trip?.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) { AddTransactionButton(householdID: householdID) }
            let isAdmin = directory.isAdmin(of: householdID)
            let payment = trip.flatMap { trip in loader.value.flatMap { Payment(in: trip, $0.balances, directory) } }
            if isAdmin || payment != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        if let payment { RecordPaymentButton(payment: payment, symbol: "arrow.left.arrow.right") }
                        if isAdmin {
                            Button {
                                router.sheet = .guest(householdID: householdID)
                            } label: {
                                Label {
                                    Text(.newHouseholdGuest)
                                } icon: {
                                    Image(systemName: "person.badge.plus")
                                }
                            }
                            Button {
                                router.sheet = .invite(householdID: householdID)
                            } label: {
                                Label {
                                    Text(.inviteTitle)
                                } icon: {
                                    Image(systemName: "envelope")
                                }
                            }
                            Button {
                                if let trip { router.sheet = .editHousehold(trip) }
                            } label: {
                                Label {
                                    Text(.newHouseholdRename)
                                } icon: {
                                    Image(systemName: "pencil")
                                }
                            }
                        }
                    } label: {
                        Label {
                            Text(.actionMore)
                        } icon: {
                            Image(systemName: "ellipsis")
                        }
                    }
                }
            }
        }
    }

    private func payer(_ transaction: API.Transaction) -> LocalizedStringResource {
        let account = directory.account(transaction.accountId)
        // a joint Account pays for all its Members
        if let account, account.ownerUserId == nil { return "\(account.name)" }
        let owner = account?.ownerUserId ?? transaction.ownerUserId
        guard let name = directory.name(of: owner) else { return .tripPaidByOther }
        return owner == directory.me?.id ? .tripPaidByYou : .tripPaidBy(name: name)
    }

    private struct TripBalance: View {
        let trip: API.Household
        let content: Content
        @Environment(Directory.self) private var directory
        @Environment(\.amounts) private var amounts

        var body: some View {
            let net = content.balances.members.first { $0.memberId == directory.me?.id }?.net ?? Money(minor: 0, currency: trip.referenceCurrency)
            VStack(alignment: .leading, spacing: 4) {
                Text(net.isZero ? .tripSettled(trip: trip.name) : net.isNegative ? .tripOwing(trip: trip.name) : .tripOwed(trip: trip.name)).font(.subheadline)
                AmountText(net.magnitude).font(.title.bold())
                if let spent = content.transactions.spent.text(amounts) { Text(.tripsSpent(amount: spent)).font(.footnote).padding(.top, 8) }
            }
            .foregroundStyle(.onAccent)
            .padding(18)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.accent, in: .rect(cornerRadius: 26))
            .accessibilityElement(children: .combine)
        }
    }
}
