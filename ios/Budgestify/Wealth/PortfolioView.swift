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
            let allocation = Allocation(portfolio)
            if allocation.shares.count > 1 { Section { AllocationView(allocation: allocation).listRowBackground(Color.card) } }
            ForEach(portfolio.accounts.filter { !$0.positions.isEmpty }, id: \.accountId) { account in
                Section {
                    ForEach(account.positions, id: \.security.id) { position in
                        RouteLink(.holding(securityID: position.security.id, accountID: account.accountId)) { PositionRow(position: position) }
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

    /// What the holdings are, by kind.
    struct Allocation {
        struct Share {
            let title: LocalizedStringResource
            let hue: Hue
            let ratio: Double
        }
        let shares: [Share]

        init(_ portfolio: API.Portfolio) {
            var sums: [API.SecurityKind: Double] = [:]
            for position in portfolio.accounts.flatMap(\.positions) {
                sums[position.security.kind, default: 0] += position.referenceValue?.plotted ?? 0
            }
            let whole = max(sums.values.reduce(0, +), 0.01)
            shares = sums.filter { $0.value > 0 }.sorted { $0.value > $1.value }.map { kind, value in
                switch kind {
                case .stock: Share(title: .portfolioStocks, hue: .blue, ratio: value / whole)
                case .etf: Share(title: .portfolioEtfs, hue: .teal, ratio: value / whole)
                case .fund: Share(title: .portfolioFunds, hue: .green, ratio: value / whole)
                case .crypto: Share(title: .portfolioCrypto, hue: .orange, ratio: value / whole)
                case .cash: Share(title: .portfolioCash, hue: .slate, ratio: value / whole)
                }
            }
        }
    }

    private struct AllocationView: View {
        let allocation: Allocation

        var body: some View {
            VStack(alignment: .leading, spacing: 12) {
                Text(.portfolioAllocation).font(.headline).accessibilityAddTraits(.isHeader)
                GeometryReader { geometry in
                    HStack(spacing: 3) {
                        ForEach(allocation.shares, id: \.hue) { share in
                            Capsule().fill(share.hue.solid).frame(width: max((geometry.size.width - 12) * share.ratio, 4))
                        }
                    }
                }
                .frame(height: 12)
                .accessibilityHidden(true)
                Text(allocation.shares.map { "\(String(localized: $0.title)) \($0.ratio.formatted(.percent.precision(.fractionLength(0...1))))" }.joined(separator: "  ·  "))
                    .font(.footnote).foregroundStyle(.secondaryInk)
            }
            .padding(.vertical, 6)
        }
    }
}
