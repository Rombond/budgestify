import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What came in and went out in a month, and where it went.
struct CashflowView: View {
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<API.Cashflow>()
    @State private var month: Day?

    var body: some View {
        let shown = month ?? directory.today
        AppList(loader, key: shown.firstOfMonth) {
            try await $0.getCashflow(query: .init(month: shown.monthText)).ok.body.json
        } header: {
            BareSection {
                MonthPicker(
                    month: Binding {
                        shown
                    } set: {
                        month = $0
                    })
            }
        } content: { flow in
            if let income = flow.income, let expenses = flow.expenses, !income.isZero || !expenses.isZero {
                Section { InAndOut(income: income, expenses: expenses).listRowBackground(Color.card) }
                Section {
                    ForEach(flow.spending(directory)) { Destination(item: $0) }.listRowSeparator(.hidden)
                } header: {
                    SectionTitle(.cashflowWhere)
                }
                .listRowBackground(Color.card)
            } else {
                Section { Text(.cashflowEmpty).foregroundStyle(.secondaryInk).listRowBackground(Color.card) }
            }
            if !flow.unconverted.isEmpty { BareSection { UnconvertedNote(count: flow.unconverted.count).frame(maxWidth: .infinity, alignment: .leading) } }
        }
        .screenTitle(.cashflowTitle)
    }

    private struct InAndOut: View {
        let income: Money
        let expenses: Money
        @Environment(\.amounts) private var amounts

        var body: some View {
            let whole = income.magnitude.minor > expenses.magnitude.minor ? income.magnitude : expenses.magnitude
            VStack(alignment: .leading, spacing: 14) {
                line(.cashflowIn, income.magnitude, whole, .accent)
                line(.cashflowOut, expenses.magnitude, whole, .hueOrangeSolid)
                if let left = Money.sum([income.magnitude, expenses.magnitude.negated]) {
                    Text(left.isNegative ? .cashflowShortOf(amount: amounts(left.magnitude)) : .cashflowLeftOf(amount: amounts(left))).font(.subheadline.weight(.semibold))
                }
            }
            .padding(.vertical, 6)
        }

        private func line(_ title: LocalizedStringResource, _ amount: Money, _ whole: Money, _ color: Color) -> some View {
            VStack(spacing: 6) {
                Reflow {
                    Text(title).foregroundStyle(.secondaryInk).frame(maxWidth: .infinity, alignment: .leading)
                    AmountText(amount).fontWeight(.semibold)
                }
                UsageBar(ratio: amount.ratio(to: whole), color: color, height: 14)
            }
            .accessibilityElement(children: .combine)
        }
    }

    private struct Destination: View {
        let item: API.Cashflow.Spending

        var body: some View {
            HStack(spacing: 12) {
                IconTile(item.look)
                VStack(spacing: 6) {
                    Reflow {
                        Text(item.name).fontWeight(.medium).frame(maxWidth: .infinity, alignment: .leading)
                        AmountText(item.amount)
                    }
                    UsageBar(ratio: item.ratio, color: item.look.hue.solid)
                }
            }
            .padding(.vertical, 2)
            .accessibilityElement(children: .combine)
        }
    }
}

extension API.Cashflow {
    struct Spending: Identifiable {
        let id: String
        let name: String
        let look: Look
        let amount: Money
        /// Out of the largest one.
        let ratio: Double
    }

    /// The spending of each category, the largest first.
    func spending(_ directory: Directory) -> [Spending] {
        let nodes = Dictionary(uniqueKeysWithValues: nodes.map { ($0.id, $0) })
        let found = links.compactMap { link -> (CashflowNodeAndAmount)? in
            guard let node = nodes[link.target], node.kind == .expense || node.kind == .expenseOther else { return nil }
            return (node, link.amount)
        }
        .sorted { $0.1.minor > $1.1.minor }
        return found.map { node, amount in
            let category = directory.category(node.categoryId)
            let name = category?.name ?? String(localized: node.kind == .expenseOther ? .cashflowOthers : .txNoCategory)
            return Spending(id: node.id, name: name, look: category?.look ?? .noCategory, amount: amount, ratio: amount.ratio(to: found[0].1))
        }
    }

    private typealias CashflowNodeAndAmount = (API.CashflowNode, Money)
}
