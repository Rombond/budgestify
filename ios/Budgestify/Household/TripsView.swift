import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The trips: Households with guests, for the time of a holiday.
struct TripsView: View {
    struct Summary: Sendable {
        let spent: Money?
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
                                if let spent = summaries[trip.id]?.spent { AmountText(spent) }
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
    }

    private nonisolated static func summary(_ client: Client, _ trip: API.Household) async throws -> Summary {
        async let page = client.listTransactions(query: .init(householdId: trip.id, owner: .shared, excludeTransfers: true, limit: 200)).ok.body.json
        async let balances = client.getBalances(path: .init(householdId: trip.id)).ok.body.json
        let lines = try await page.transactions
        return try await Summary(
            spent: Money.sum(lines.map(\.amount))?.negated, people: balances.members.count { !$0.former }, first: lines.last?.date, last: lines.first?.date)
    }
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
            if let spent = summary?.spent { Text(.tripsSpent(amount: amounts(spent))).fontWeight(.semibold).padding(.top, 8) }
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
    }

    let householdID: String
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<Content>()

    var body: some View {
        let trip = directory.household(householdID)
        AppList(loader) { [householdID] client in
            async let balances = client.getBalances(path: .init(householdId: householdID)).ok.body.json
            async let page = client.listTransactions(query: .init(householdId: householdID, owner: .shared, excludeTransfers: true, limit: 200)).ok.body.json
            return try await Content(balances: balances, transactions: page.transactions)
        } content: { content in
            if let trip { Section { TripBalance(trip: trip, content: content).listRowInsets(.init()).listRowBackground(Color.clear) } }
            if !content.balances.suggestions.isEmpty {
                Section {
                    ForEach(content.balances.suggestions, id: \.self) { payment in
                        Row(title: Text(content.balances.parties(from: payment.fromMemberId, to: payment.toMemberId, me: directory.me?.id))) {
                            Avatar(content.balances.name(payment.fromMemberId), hue: directory.hue(of: payment.fromMemberId))
                        } trailing: {
                            AmountText(payment.amount)
                        }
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
                            AmountText(transaction.amount.magnitude)
                        }
                    }
                }
            } header: {
                SectionTitle(.tripSpending)
            }
            .listRowBackground(Color.card)
        }
        .navigationTitle(trip?.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func payer(_ transaction: API.Transaction) -> LocalizedStringResource {
        let owner = directory.account(transaction.accountId)?.ownerUserId ?? transaction.ownerUserId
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
                if let spent = Money.sum(content.transactions.map(\.amount))?.negated { Text(.tripsSpent(amount: amounts(spent))).font(.footnote).padding(.top, 8) }
            }
            .foregroundStyle(.onAccent)
            .padding(18)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.accent, in: .rect(cornerRadius: 26))
            .accessibilityElement(children: .combine)
        }
    }
}
