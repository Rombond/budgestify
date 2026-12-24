import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// The lines and Settlements the balances leave out, and why: the figures above are not complete without them.
struct BalanceIssues: View {
    let balances: API.Balances
    var settlements: [API.Settlement] = []
    @Environment(Directory.self) private var directory

    var body: some View {
        if !balances.complete {
            Section {
                ForEach(Array((balances.unconverted + balances.unresolved).enumerated()), id: \.offset) { _, issue in
                    if let id = issue.transactionId { RouteLink(.transaction(id: id)) { row(issue) } } else { row(issue) }
                }
            } header: {
                SectionTitle(.balancesIncompleteTitle)
            } footer: {
                Text(.balancesIncompleteDescription)
            }
            .listRowBackground(Color.card)
        }
    }

    private func row(_ issue: API.BalanceIssue) -> some View {
        Row(title: Text(title(issue)), subtitle: Text(capitalizedFirst(String(localized: reason(issue)))).foregroundStyle(.danger)) {
            EmptyView()
        } trailing: {
            if let amount = issue.amount { AmountText(movement: amount) }
        }
    }

    private func title(_ issue: API.BalanceIssue) -> LocalizedStringResource {
        if issue.transactionId != nil { return .balancesIssueLine }
        guard let settlement = settlements.first(where: { $0.id == issue.settlementId }) else { return .balancesIssueSettlementOther }
        return .balancesIssueSettlement(
            parties: String(localized: balances.parties(from: settlement.fromMemberId, to: settlement.toMemberId, me: directory.me?.id)))
    }

    private func reason(_ issue: API.BalanceIssue) -> LocalizedStringResource {
        switch issue.reason {
        case .noRate: .balancesReasonNoRate
        case .noIncome: .balancesReasonNoIncome
        case .invalidRule: .balancesReasonInvalidRule
        }
    }
}
