import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Who is owed what in the Household, how to settle it, and what was already paid.
struct BalancesView: View {
    struct Content: Sendable {
        let balances: API.Balances
        let settlements: [API.Settlement]

        static func read(_ client: Client, _ household: String) async throws -> Content {
            async let balances = client.getBalances(path: .init(householdId: household)).ok.body.json
            async let settlements = client.listSettlements(path: .init(householdId: household)).ok.body.json
            return try await Content(balances: balances, settlements: settlements)
        }
    }

    @Environment(Directory.self) private var directory
    @State private var loader = Loader<Content>()

    var body: some View {
        Group {
            if let household = directory.household {
                AppList(loader, key: household.id) {
                    try await Content.read($0, household.id)
                } content: { content in
                    MemberBalances(balances: content.balances)
                    BalanceIssues(balances: content.balances, settlements: content.settlements)
                    SuggestedPayments(household: household, balances: content.balances)
                    Payments(household: household, content: content)
                }
            } else {
                MessageState(look: Look("person.2", .violet), title: .householdNone, message: .householdNoneMessage)
            }
        }
        .screenTitle(.balancesTitle)
        .toolbar {
            if let household = directory.household, loader.key == AnyHashable(household.id), let content = loader.value,
                let payment = Payment(in: household, content.balances, directory)
            {
                ToolbarItem(placement: .topBarTrailing) { RecordPaymentButton(payment: payment, symbol: "plus") }
            }
        }
    }
}

/// Records a payment the server did not suggest.
struct RecordPaymentButton: View {
    let payment: Payment
    let symbol: String
    @Environment(Router.self) private var router

    var body: some View {
        Button {
            router.sheet = .settle(payment)
        } label: {
            Label {
                Text(.settlementsNewTitle)
            } icon: {
                Image(systemName: symbol)
            }
        }
    }
}

private struct MemberBalances: View {
    let balances: API.Balances
    @Environment(Directory.self) private var directory

    var body: some View {
        Section {
            ForEach(balances.sorted(me: directory.me?.id), id: \.memberId) { member in
                Row(title: member.memberId == directory.me?.id ? Text(.balancesYou) : Text(member.name), subtitle: Text(state(member))) {
                    Avatar(member.name, hue: directory.hue(of: member.memberId))
                } trailing: {
                    AmountText(movement: member.net).foregroundStyle(member.net.isNegative ? AnyShapeStyle(.danger) : AnyShapeStyle(.primary))
                }
            }
        }
        .listRowBackground(Color.card)
    }

    private func state(_ member: API.MemberBalance) -> LocalizedStringResource {
        member.net.isZero ? .balancesEven : member.net.isNegative ? .balancesMustPay : .balancesReceives
    }
}

struct SuggestedPayments: View {
    let household: API.Household
    let balances: API.Balances
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router

    var body: some View {
        let rights = SettlementRights(household, balances, directory)
        if !balances.suggestions.isEmpty {
            Section {
                ForEach(balances.suggestions, id: \.self) { payment in
                    VStack(spacing: 12) {
                        Reflow {
                            Text(balances.parties(from: payment.fromMemberId, to: payment.toMemberId, me: directory.me?.id)).frame(maxWidth: .infinity, alignment: .leading)
                            AmountText(payment.amount).fontWeight(.semibold)
                        }
                        .accessibilityElement(children: .combine)
                        if rights.action(on: payment) != nil {
                            Button {
                                router.sheet = .settle(Payment(payment, balances, household))
                            } label: {
                                Text(.householdSettle).mainAction()
                            }.buttonStyle(.main)
                        }
                    }
                    .padding(.vertical, 6)
                }
            } header: {
                SectionTitle(.balancesSuggested)
            }
            .listRowBackground(Color.card)
        }
    }
}

private struct Payments: View {
    let household: API.Household
    let content: BalancesView.Content
    @Environment(Directory.self) private var directory

    var body: some View {
        let rights = SettlementRights(household, content.balances, directory)
        if !content.settlements.isEmpty {
            Section {
                ForEach(content.settlements.sorted { $0.date > $1.date }, id: \.id) { settlement in
                    SettlementActions(settlement: settlement, rights: rights) {
                        Row(
                            title: Text(content.balances.parties(from: settlement.fromMemberId, to: settlement.toMemberId, me: directory.me?.id)),
                            subtitle: Text("\(settlement.date.brief(today: directory.today)) · \(String(localized: settlement.status.title))")
                        ) {
                            Avatar(content.balances.name(settlement.fromMemberId), hue: directory.hue(of: settlement.fromMemberId))
                        } trailing: {
                            AmountText(settlement.amount).strikethrough(settlement.status == .cancelled)
                        }
                    }
                }
            } header: {
                SectionTitle(.balancesPayments)
            } footer: {
                Text(.balancesFooter)
            }
            .listRowBackground(Color.card)
        }
    }
}

extension API.SettlementStatus {
    var title: LocalizedStringResource {
        switch self {
        case .paid: .balancesPaid
        case .confirmed: .balancesConfirmed
        case .cancelled: .balancesCancelled
        }
    }
}
