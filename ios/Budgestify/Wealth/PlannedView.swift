import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What a Household's Recurring charges and Caps planned for a month, against what happened.
struct PlannedView: View {
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<API.PlannedVsActualReport>()
    /// Any day of the month shown; the current one when nil.
    @State private var chosen: Day?

    private struct Key: Hashable {
        let household: String
        let month: String
    }

    var body: some View {
        Group {
            if let household = directory.household {
                let month = chosen ?? directory.today(in: household)
                AppList(loader, key: Key(household: household.id, month: month.monthText)) {
                    try await $0.getPlannedVsActual(query: .init(householdId: household.id, from: month.monthText, to: month.monthText)).ok.body.json
                } header: {
                    BareSection {
                        MonthPicker(
                            month: Binding {
                                month
                            } set: {
                                chosen = $0
                            })
                    }
                } content: { report in
                    if let month = report.months.first { content(month, household, unconverted: report.unconverted.count) }
                }
            } else {
                MessageState(look: Look("chart.bar", .pink), title: .reportsNoHousehold, message: .reportsNoHouseholdMessage)
            }
        }
        .screenTitle(.reportsTabPlan)
    }

    @ViewBuilder private func content(_ report: API.PlannedVsActualMonth, _ household: API.Household, unconverted: Int) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 8) {
                Text("\(household.name) · \(String(localized: .reportsSpending))").font(.subheadline).foregroundStyle(.secondaryInk)
                AmountText(report.actualExpenses).font(.title.bold())
                PlannedLine(planned: report.plannedExpenses, actual: report.actualExpenses, color: .accent)
            }
            .padding(.vertical, 6)
            .accessibilityElement(children: .combine)
        } footer: {
            UnconvertedNote(count: unconverted)
        }
        .listRowBackground(Color.card)
        section(.reportsSectionExpense, report, .expense)
        section(.reportsSectionIncome, report, .income)
    }

    @ViewBuilder private func section(_ title: LocalizedStringResource, _ report: API.PlannedVsActualMonth, _ kind: API.PlanRow.KindPayload) -> some View {
        // a category at the top of the tree already counts those under it
        let rows = report.rows.filter { $0.kind == kind && directory.category($0.categoryId)?.parentID == nil && !($0.planned.isZero && $0.actual.isZero) }
        if !rows.isEmpty {
            Section {
                ForEach(rows, id: \.self) { row in
                    let category = directory.category(row.categoryId)
                    VStack(spacing: 8) {
                        Row(title: Text(category?.name ?? String(localized: .reportsUncategorised))) {
                            IconTile(category?.look ?? .noCategory)
                        } trailing: {
                            AmountText(row.actual)
                        }
                        PlannedLine(planned: row.planned, actual: row.actual, color: category?.look.hue.solid ?? .accent, isIncome: kind == .income)
                    }
                    .padding(.vertical, 4)
                    .accessibilityElement(children: .combine)
                }
            } header: {
                SectionTitle(title)
            }
            .listRowBackground(Color.card)
        }
    }
}

/// How far the plan was followed: a bar, and what was planned.
private struct PlannedLine: View {
    let planned: Money
    let actual: Money
    let color: Color
    /// Receiving more than planned is no overrun.
    var isIncome = false
    @Environment(\.amounts) private var amounts
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        if planned.isZero {
            Text(.plannedNothing).font(.footnote).foregroundStyle(.secondaryInk).frame(maxWidth: .infinity, alignment: .leading)
        } else {
            let gap = Money.sum([actual, planned.negated])
            let isOver = !isIncome && gap.map { $0.minor > 0 } == true
            VStack(alignment: .leading, spacing: 6) {
                UsageBar(ratio: actual.ratio(to: planned), color: isOver ? .danger : color)
                let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout())
                layout {
                    Text(.plannedOf(amount: amounts(planned))).frame(maxWidth: .infinity, alignment: .leading)
                    if let gap, !gap.isZero { Text(amounts(gap, sign: .always)).foregroundStyle(isOver ? AnyShapeStyle(.danger) : AnyShapeStyle(.secondaryInk)) }
                }
                .font(.footnote).foregroundStyle(.secondaryInk)
            }
        }
    }
}
