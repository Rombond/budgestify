import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Every holding of the User's investment Accounts.
struct PortfolioView: View {
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var loader = Loader<API.Portfolio>()
    @State private var householdID: String?

    var body: some View {
        AppList(loader, key: householdID) { [householdID] in
            try await $0.getPortfolio(query: .init(householdId: householdID)).ok.body.json
        } content: { portfolio in
            BareSection {
                Headline(caption: String(localized: .portfolioValue(currency: portfolio.currency)), money: portfolio.value) {
                    let gain = amounts(portfolio.gain, sign: .always)
                    Text(portfolio.simpleReturn?.signedPercent.map { .portfolioGainPercent(amount: gain, percent: $0) } ?? .portfolioGain(amount: gain))
                        .font(.subheadline).foregroundStyle(portfolio.gain.isNegative ? .danger : .income)
                    if portfolio.incomplete > 0 { Text(.wealthIncomplete).font(.footnote).foregroundStyle(.secondaryInk) }
                }
            }
            let positions = portfolio.accounts.flatMap(\.positions)
            let allocation = Allocation(positions)
            if !positions.isEmpty { HoldingsCharts(allocation: allocation, accountID: nil, householdID: householdID) }
            ForEach(portfolio.accounts.filter { !$0.positions.isEmpty }, id: \.accountId) { account in
                Section {
                    ForEach(account.positions, id: \.security.id) { position in
                        RouteLink(.holding(securityID: position.security.id, accountID: account.accountId)) { PositionRow(position: position, hue: allocation.hue(of: position.security)) }
                    }
                } header: {
                    SectionTitle(title: "\(account.accountName)") { EmptyView() }
                }
                .listRowBackground(Color.card)
            }
        }
        .overlay {
            if let portfolio = loader.value, loader.key == AnyHashable(householdID), portfolio.accounts.allSatisfy(\.positions.isEmpty) {
                MessageState(look: Look("briefcase", .blue), title: .portfolioEmpty, message: .portfolioEmptyMessage)
            }
        }
        .scopedTitle(.wealthPortfolio, householdID: $householdID)
    }
}
