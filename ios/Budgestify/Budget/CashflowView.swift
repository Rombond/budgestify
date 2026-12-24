import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What came in and went out in a month, and where it went.
struct CashflowView: View {
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var loader = Loader<API.Cashflow>()
    @State private var month: Day?
    @State private var householdID: String?

    var body: some View {
        let shown = month ?? directory.today
        let scope = Scope(householdID: householdID, month: shown.firstOfMonth)
        AppList(loader, key: scope) {
            try await $0.getCashflow(query: .init(householdId: scope.householdID, month: shown.monthText)).ok.body.json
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
                branches(flow.branches(.spending, directory), scope, .cashflowWhere)
                branches(flow.branches(.income, directory), scope, .cashflowFrom)
            } else {
                Section { Text(.cashflowEmpty).foregroundStyle(.secondaryInk).listRowBackground(Color.card) }
            }
            if let personal = flow.personalCharges {
                BareSection { Text(.cashflowPersonalCharges(amount: amounts(personal.magnitude))).font(.footnote).foregroundStyle(.secondaryInk) }
            }
            if !flow.unconverted.isEmpty { BareSection { UnconvertedNote(count: flow.unconverted.count).frame(maxWidth: .infinity, alignment: .leading) } }
        }
        .scopedTitle(.cashflowTitle, householdID: $householdID)
    }

    @ViewBuilder private func branches(_ all: [API.Cashflow.Branch], _ scope: Scope, _ title: LocalizedStringResource) -> some View {
        if !all.isEmpty {
            Section {
                ForEach(all) { branch in
                    if let lines = branch.lines(scope) {
                        RouteLink(.transactions(lines)) { BranchRow(branch: branch) }
                    } else {
                        HStack(spacing: 8) {
                            BranchRow(branch: branch)
                            // the bars keep the same length
                            Chevron().hidden()
                        }
                    }
                }.listRowSeparator(.hidden)
            } header: {
                SectionTitle(title)
            }
            .listRowBackground(Color.card)
        }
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

    private struct BranchRow: View {
        let branch: API.Cashflow.Branch

        var body: some View {
            HStack(spacing: 12) {
                IconTile(branch.look)
                VStack(spacing: 6) {
                    Reflow {
                        Text(branch.name).fontWeight(.medium).frame(maxWidth: .infinity, alignment: .leading)
                        Text(branch.share.formatted(.percent.precision(.fractionLength(0)))).font(.footnote).foregroundStyle(.secondaryInk)
                        AmountText(branch.amount)
                    }
                    UsageBar(ratio: branch.ratio, color: branch.look.hue.solid)
                }
            }
            .padding(.vertical, 2)
            .accessibilityElement(children: .combine)
        }
    }
}

extension API.Cashflow {
    enum Side { case income, spending }

    struct Branch: Identifiable {
        let id: String
        let side: Side
        /// Several small categories in one.
        let isRest: Bool
        let categoryID: String?
        let name: String
        let look: Look
        let amount: Money
        /// Out of the largest one.
        let ratio: Double
        /// Out of them all.
        let share: Double

        /// The Transactions it is made of; no list holds what is grouped.
        func lines(_ scope: Scope) -> TransactionFilter? {
            guard !isRest else { return nil }
            // a refund counts in the category of its expense: both directions are listed
            if let categoryID { return scope.lines(categoryID: categoryID) }
            var lines = scope.lines(kind: side == .income ? .income : .spending)
            lines.isUncategorised = true
            return lines
        }
    }

    /// What came from each category, or went to it, the largest first.
    func branches(_ side: Side, _ directory: Directory) -> [Branch] {
        let nodes = Dictionary(uniqueKeysWithValues: nodes.map { ($0.id, $0) })
        let kinds: Set<API.CashflowNodeKind> = side == .income ? [.income, .incomeOther] : [.expense, .expenseOther]
        let found = links.compactMap { link -> (node: API.CashflowNode, amount: Money)? in
            guard let node = nodes[side == .income ? link.source : link.target], kinds.contains(node.kind) else { return nil }
            return (node, link.amount)
        }
        .sorted { $0.amount.minor > $1.amount.minor }
        guard let largest = found.first?.amount, let whole = Money.sum(found.map(\.amount)) else { return [] }
        return found.map { node, amount in
            let category = directory.category(node.categoryId)
            let isRest = node.kind == .expenseOther || node.kind == .incomeOther
            return Branch(
                id: node.id, side: side, isRest: isRest, categoryID: node.categoryId, name: category?.name ?? String(localized: isRest ? .cashflowOthers : .txNoCategory),
                look: category?.look ?? .noCategory,
                amount: amount, ratio: amount.ratio(to: largest), share: amount.ratio(to: whole))
        }
    }
}
