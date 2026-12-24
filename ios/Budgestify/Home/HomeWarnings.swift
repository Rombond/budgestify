import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What needs someone before the figures can be trusted: an Account about to go below zero, a bank that stopped.
struct HomeWarnings: View {
    struct Shortfall: Sendable, Identifiable {
        let account: API.Account
        let balance: Money
        let date: Day
        var id: String { account.id }
    }
    struct Content: Sendable {
        var shortfalls: [Shortfall] = []
        var banks: [API.BankConnection] = []

        /// Never fails: the screen is complete without a warning.
        static func read(_ client: Client, accounts: [API.Account]) async -> Content {
            let held = accounts.filter { ($0._type == .checking || $0._type == .savings) && !$0.balance.isNegative }
            async let banks = try? client.listConnections().ok.body.json
            let shortfalls = await withTaskGroup(of: Shortfall?.self) { group in
                for account in held {
                    group.addTask {
                        guard let low = try? await client.getAccountProjection(path: .init(accountId: account.id)).ok.body.json.lowest, low.balance.isNegative else { return nil }
                        return Shortfall(account: account, balance: low.balance, date: low.date)
                    }
                }
                var found: [Shortfall] = []
                for await one in group { if let one { found.append(one) } }
                return found.sorted { ($0.date, $0.id) < ($1.date, $1.id) }
            }
            return await Content(shortfalls: shortfalls, banks: (banks ?? []).filter { $0.attention != nil })
        }
    }

    let content: Content
    @Environment(Router.self) private var router
    @Environment(\.amounts) private var amounts

    var body: some View {
        if !content.shortfalls.isEmpty || !content.banks.isEmpty {
            Section {
                ForEach(content.shortfalls) { low in
                    RouteLink(.account(id: low.account.id)) {
                        Row(title: Text(.projectionShort(account: low.account.name, amount: amounts(low.balance), date: low.date.short))) {
                            IconTile(Look("exclamationmark.triangle", .red))
                        } trailing: {
                            EmptyView()
                        }
                    }
                }
                ForEach(content.banks, id: \.id) { bank in
                    Button {
                        router.sheet = .settings(.banks)
                    } label: {
                        HStack {
                            Row(title: Text(title(bank)), subtitle: bank.lastSyncAt.map { Text(.homeBankSince(date: $0.formatted(date: .abbreviated, time: .omitted))) }) {
                                IconTile(Look("bolt.horizontal", .yellow))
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
        }
    }

    private func title(_ bank: API.BankConnection) -> LocalizedStringResource {
        switch bank.attention {
        case .loginRequired: .homeBankLoginRequired(bank: bank.institutionName)
        case .toMap: .homeBankToMap(bank: bank.institutionName)
        case .stale, nil: .homeBankStale(bank: bank.institutionName)
        }
    }
}
