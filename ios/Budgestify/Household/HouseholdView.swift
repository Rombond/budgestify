import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

struct HouseholdView: View {
    struct Content: Sendable {
        let balances: API.Balances
        let rule: API.SplitRule
        let recent: [API.Transaction]
    }

    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.place) private var place
    @State private var loader = Loader<Content>()

    var body: some View {
        Group {
            if let household = directory.household { list(household) } else { none }
        }
        .rootTitle(Text(directory.household?.name ?? String(localized: .tabHousehold)))
        .toolbar { RootToolbar { AddTransactionButton() } }
        .toolbarTitleMenu {
            if directory.homes.count > 1 {
                Picker(
                    selection: Binding {
                        directory.household?.id
                    } set: {
                        directory.householdID = $0
                    }
                ) {
                    ForEach(directory.homes, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                } label: {
                    Text(.householdChoose)
                }
            }
        }
    }

    private func list(_ household: API.Household) -> some View {
        AppList(loader, key: household.id) { client in
            async let balances = client.getBalances(path: .init(householdId: household.id)).ok.body.json
            async let rule = client.getHouseholdSplitRule(path: .init(householdId: household.id)).ok.body.json
            async let recent = client.listTransactions(query: .init(householdId: household.id, owner: .shared, limit: 3)).ok.body.json
            return try await Content(balances: balances, rule: rule, recent: recent.transactions)
        } content: { content in
            InvitationsSection()
            if directory.homes.count > 1 { HouseholdPicker() }
            Section { BalanceCard(household: household, balances: content.balances).listRowInsets(.init()).listRowBackground(Color.clear) }
            Section {
                if content.recent.isEmpty { Text(.householdNothingShared).foregroundStyle(.secondaryInk) }
                ForEach(content.recent, id: \.id) { transaction in
                    RouteLink(.transaction(id: transaction.id), hasChevron: false) { TransactionRow(transaction: transaction, subtitle: .date) }
                }
            } header: {
                SectionTitle(title: .householdRecentlyShared) {
                    SeeAll { router.open(.transactions(TransactionFilter(householdID: household.id, isShared: true)), from: place) }
                }
            }
            .listRowBackground(Color.card)
            PeopleSection(household: household) { member in
                if let share = content.rule.share(of: member.userId, among: directory.members[household.id]?.count ?? 0) { Text(share).foregroundStyle(.secondaryInk) }
            }
            Section {
                link(.sharing, .householdSharing, "arrow.triangle.branch", .hueVioletSolid)
                link(.balances, .householdBalances, "scalemass", .hueGreenSolid)
                link(.trips, .householdTrips, "airplane", .hueTealSolid)
                if directory.isAdmin(of: household.id) {
                    Button {
                        router.sheet = .editHousehold(household)
                    } label: {
                        HStack {
                            Row(title: Text(.householdSettings)) {
                                SolidTile("gearshape", .hueSlateSolid)
                            } trailing: {
                                EmptyView()
                            }
                            Chevron()
                        }
                    }
                    .foregroundStyle(.primary)
                }
            }
            .listRowBackground(Color.card)
            ArchivedHouseholds()
        }
    }

    @ViewBuilder private var none: some View {
        if directory.archivedHomes.isEmpty && directory.invitations.isEmpty {
            noHousehold
        } else {
            // an invitation to answer, or a home that can still be brought back
            List {
                InvitationsSection()
                BareSection { noHousehold }
                ArchivedHouseholds()
            }
            .appListStyle()
        }
    }

    private var noHousehold: some View {
        MessageState(look: Look("person.2", .violet), title: .householdNone, message: .householdNoneMessage) {
            Button {
                router.sheet = .newHousehold(.home)
            } label: {
                Text(.householdCreate).mainAction()
            }.buttonStyle(.main)
            Button {
                router.open(.trips, from: place)
            } label: {
                Text(.householdTrips)
            }
        }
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

/// The homes put away. An admin opens one to bring it back.
private struct ArchivedHouseholds: View {
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router

    var body: some View {
        let archived = directory.archivedHomes
        if !archived.isEmpty {
            Section {
                ForEach(archived, id: \.id) { household in
                    Button {
                        router.sheet = .editHousehold(household)
                    } label: {
                        HStack {
                            Text(household.name)
                            Spacer()
                            Chevron()
                        }
                    }.foregroundStyle(.primary)
                }
            } header: {
                GroupTitle(title: String(localized: .householdsArchivedTitle))
            }
            .listRowBackground(Color.card)
        }
    }
}

/// Which Household the tab is about, when there are several.
private struct HouseholdPicker: View {
    @Environment(Directory.self) private var directory

    var body: some View {
        Section {
            Picker(
                selection: Binding {
                    directory.household?.id
                } set: {
                    directory.householdID = $0
                }
            ) {
                ForEach(directory.homes, id: \.id) { Text($0.name).tag(Optional($0.id)) }
            } label: {
                Text(.householdChoose)
            }
            .listRowBackground(Color.card)
        }
    }
}

extension API.SplitRule {
    /// The part of a Member, when the rule says it as a number.
    func share(of member: String, among count: Int) -> String? {
        switch kind {
        case .equal:
            let members = memberIds ?? []
            guard members.isEmpty || members.contains(member) else { return 0.formatted(.percent) }
            return (1 / Double(members.isEmpty ? max(count, 1) : members.count)).formatted(.percent.precision(.fractionLength(0...1)))
        case .fixedShares:
            return shares?.first { $0.memberId == member }?.basisPoints.map { (Double($0) / 10000).formatted(.percent.precision(.fractionLength(0...2))) }
        case .incomeProportional, .exactAmounts: return nil
        }
    }

    /// "Moitié-moitié", "Selon revenu"
    func title(among count: Int) -> LocalizedStringResource {
        switch kind {
        case .equal: count == 2 ? .splitHalf : .splitEqual
        case .incomeProportional: .splitIncome
        case .fixedShares, .exactAmounts: .splitFree
        }
    }
}

/// What the User owes or is owed, on the green card.
struct BalanceCard: View {
    let household: API.Household
    let balances: API.Balances
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.dynamicTypeSize) private var typeSize

    /// The payment that concerns the User first, else the first one.
    private var payment: API.SuggestedSettlement? {
        let me = directory.me?.id
        return balances.suggestions.first { $0.fromMemberId == me || $0.toMemberId == me } ?? balances.suggestions.first
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: -10) {
                ForEach(balances.sorted(me: directory.me?.id).filter { !$0.former }.prefix(5), id: \.memberId) { member in
                    Avatar(member.name, hue: directory.hue(of: member.memberId), size: 36).overlay { Circle().stroke(.accent, lineWidth: 2) }
                }
            }
            .accessibilityHidden(true)
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 12)) : AnyLayout(HStackLayout(alignment: .bottom))
            layout {
                VStack(alignment: .leading, spacing: 0) {
                    if let payment {
                        Text(caption(payment)).font(.subheadline).opacity(0.85)
                        AmountText(payment.amount).font(.title.bold()).minimumScaleFactor(0.6).lineLimit(1)
                    } else {
                        Text(.householdSettled).font(.title2.bold())
                        Text(.householdSettledMessage).font(.subheadline).opacity(0.85)
                    }
                }
                .accessibilityElement(children: .combine)
                Spacer(minLength: 0)
                if let payment, SettlementRights(household, balances, directory).action(on: payment) != nil {
                    Button {
                        router.sheet = .settle(Payment(payment, balances, household))
                    } label: {
                        Text(.householdSettle).font(.body.weight(.semibold)).foregroundStyle(.accent).padding(.horizontal, 20).frame(minHeight: 44).background(.card, in: .capsule)
                    }
                    .buttonStyle(.plain)
                }
            }
            if !balances.complete { Text(.balancesIncomplete).font(.footnote).opacity(0.85) }
        }
        .foregroundStyle(.onAccent)
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.accent, in: .rect(cornerRadius: 26))
    }

    private func caption(_ payment: API.SuggestedSettlement) -> LocalizedStringResource {
        let me = directory.me?.id
        let from = balances.name(payment.fromMemberId)
        let to = balances.name(payment.toMemberId)
        return payment.fromMemberId == me ? .householdYouOwe(name: to) : payment.toMemberId == me ? .householdOwesYou(name: from) : .householdOwes(name: from, other: to)
    }
}

extension API.Balances {
    /// The User first.
    func sorted(me: String?) -> [API.MemberBalance] { members.filter { $0.memberId == me } + members.filter { $0.memberId != me } }
    func name(_ memberID: String) -> String { members.first { $0.memberId == memberID }?.name ?? "?" }

    /// "Toi à Alex", "Alex à toi", "Sam à Lou"
    func parties(from: String, to: String, me: String?) -> LocalizedStringResource {
        from == me ? .balancesYouTo(name: name(to)) : to == me ? .balancesToYou(name: name(from)) : .balancesFromTo(name: name(from), other: name(to))
    }
}
