import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The spending of a Household, period after period.
struct ReportsView: View {
    enum Span: CaseIterable {
        case month, quarter, year

        var title: LocalizedStringResource {
            switch self {
            case .month: .reportsMonth
            case .quarter: .reportsQuarter
            case .year: .reportsYear
            }
        }
        var months: Int {
            switch self {
            case .month: 1
            case .quarter: 3
            case .year: 12
            }
        }
        /// How many periods the chart shows: the API reads 60 months at most.
        var count: Int { self == .year ? 5 : 6 }

        func start(_ day: Day) -> Day { day.firstOfMonth.adding(months: -((day.month - 1) % months)) }

        func name(_ start: Day) -> String {
            switch self {
            case .month: start.formatted(.dateTime.month(.wide))
            case .quarter: start.formatted(.dateTime.quarter(.wide))
            case .year: String(start.year)
            }
        }
        func shortName(_ start: Day) -> String {
            switch self {
            case .month: capitalizedFirst(start.formatted(.dateTime.month(.abbreviated)))
            case .quarter: start.formatted(.dateTime.quarter(.abbreviated))
            case .year: String(start.year)
            }
        }
    }

    /// The months of a period, added up.
    private struct Total {
        let start: Day
        let expenses: Money
        let categories: [String: Money]
    }

    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var loader = Loader<Content>()

    struct Content: Sendable {
        let spending: API.SpendingReport
        /// Of the last period; nil when it could not be read.
        let savings: API.SavingsReport?
    }
    @State private var span = Span.month

    private struct Key: Hashable {
        let household: String
        let span: Span
    }

    var body: some View {
        Group {
            if let household = directory.household {
                report(household, today: directory.today(in: household))
            } else {
                MessageState(look: Look("chart.bar", .pink), title: .reportsNoHousehold, message: .reportsNoHouseholdMessage)
            }
        }
        .screenTitle(.reportsTitle)
    }

    private func report(_ household: API.Household, today: Day) -> some View {
        let last = span.start(today)
        let first = last.adding(months: -span.months * (span.count - 1))
        return AppList(loader, key: Key(household: household.id, span: span)) { client in
            async let spending = client.getSpendingByCategory(query: .init(householdId: household.id, from: first.monthText, to: today.monthText)).ok.body.json
            async let savings = client.getSavings(query: .init(householdId: household.id, from: last.monthText, to: today.monthText)).ok.body.json
            let saved = try? await savings
            return try await Content(spending: spending, savings: saved)
        } header: {
            BareSection {
                Picker(selection: $span) {
                    ForEach(Span.allCases, id: \.self) { Text($0.title).tag($0) }
                } label: {
                    Text(.networthRange)
                }
                .pickerStyle(.segmented)
            }
        } content: { content in
            let totals = totals(content.spending, first: first)
            if let now = totals.last {
                let before = totals.dropLast().last
                Section {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("\(household.name) · \(String(localized: .reportsSpending))").font(.subheadline).foregroundStyle(.secondaryInk)
                        AmountText(now.expenses).font(.title.bold())
                        if let before, !before.expenses.isZero { Change(now: now.expenses, before: before.expenses, period: span.name(before.start)) }
                        MonthBars(bars: totals.map { .init(month: $0.start, amount: $0.expenses, label: span.shortName($0.start)) }, color: .accent).padding(.top, 8)
                    }
                    .padding(.vertical, 6)
                    .listRowBackground(Color.card)
                } footer: {
                    UnconvertedNote(count: content.spending.unconverted.count)
                }
                if let before {
                    let changes = changes(from: before, to: now)
                    if !changes.isEmpty {
                        Section {
                            ForEach(changes, id: \.category.id) { change in
                                Row(title: Text(change.category.name), subtitle: Text(.reportsComparedTo(period: span.name(before.start)))) {
                                    IconTile(change.category.look)
                                } trailing: {
                                    // spending less is the good news here, not a positive amount
                                    AmountText(change.amount, sign: .always, isIncomeGreen: false).foregroundStyle(change.amount.isNegative ? .income : .ink)
                                }
                            }
                        } header: {
                            SectionTitle(.reportsChanges)
                        }
                        .listRowBackground(Color.card)
                    }
                }
            }
            if let savings = content.savings { self.savings(savings, household) }
            Section {
                RouteLink(.planned) {
                    Row(title: Text(.reportsTabPlan), subtitle: Text(.plannedHint)) {
                        IconTile(Look("checklist", .blue))
                    } trailing: {
                        EmptyView()
                    }
                }
            }
            .listRowBackground(Color.card)
        }
    }

    /// What the User kept of their income: their own lines and their share of the common ones.
    @ViewBuilder private func savings(_ report: API.SavingsReport, _ household: API.Household) -> some View {
        let mine = report.months.flatMap(\.members).filter { $0.memberId == directory.me?.id }.map(\.total)
        if let income = Money.sum(mine.map(\.income)), let expenses = Money.sum(mine.map(\.expenses)), let saved = Money.sum(mine.map(\.savings)),
            !income.isZero || !expenses.isZero
        {
            Section {
                figure(.reportsSectionIncome, income)
                figure(.reportsColExpenses, expenses)
                LabeledContent {
                    VStack(alignment: .trailing, spacing: 0) {
                        AmountText(saved).fontWeight(.semibold).foregroundStyle(saved.isNegative ? .danger : .income)
                        if income.minor > 0 {
                            Text(.savingsRate(percent: saved.ratio(to: income).formatted(.percent.precision(.fractionLength(0))))).font(.footnote).foregroundStyle(.secondaryInk)
                        }
                    }
                } label: {
                    Text(.reportsColSavings)
                }
            } header: {
                SectionTitle(.savingsYours)
            } footer: {
                VStack(alignment: .leading, spacing: 8) {
                    UnconvertedNote(count: report.unconverted.count)
                    if !report.unattributed.isEmpty { Text(.reportsUnattributed(count: report.unattributed.count)).foregroundStyle(.danger) }
                    Text(.savingsScope(household: household.name))
                }
            }
            .listRowBackground(Color.card)
        }
    }

    private func figure(_ title: LocalizedStringResource, _ amount: Money) -> some View {
        LabeledContent {
            AmountText(amount).foregroundStyle(.ink)
        } label: {
            Text(title)
        }
    }

    private struct Change: View {
        let now: Money
        let before: Money
        let period: String

        var body: some View {
            let ratio = now.ratio(to: before) - 1
            let percent = abs(ratio).formatted(.percent.precision(.fractionLength(0)))
            Text(ratio <= 0 ? .reportsLess(percent: percent, period: period) : .reportsMore(percent: percent, period: period))
                .font(.subheadline).foregroundStyle(ratio <= 0 ? .income : .danger)
        }
    }

    private func totals(_ report: API.SpendingReport, first: Day) -> [Total] {
        (0..<span.count).map { index in
            let start = first.adding(months: index * span.months)
            let keys = Set((0..<span.months).map { start.adding(months: $0).monthText })
            let months = report.months.filter { keys.contains($0.month) }
            var categories: [String: Money] = [:]
            // a category at the top of the tree already counts those under it
            for item in months.flatMap(\.categories) where item.kind == .expense {
                guard let id = item.categoryId, directory.category(id)?.parentID == nil else { continue }
                categories[id] = Money.sum([categories[id], item.total].compactMap(\.self))
            }
            return Total(start: start, expenses: Money.sum(months.map(\.expenses)) ?? Money(minor: 0, currency: report.currency), categories: categories)
        }
    }

    /// The categories that moved the most.
    private func changes(from before: Total, to now: Total) -> [(category: CategoryInfo, amount: Money)] {
        Set(before.categories.keys).union(now.categories.keys).compactMap { id in
            guard let category = directory.category(id), let amount = Money.sum([now.categories[id], before.categories[id]?.negated].compactMap(\.self)), !amount.isZero
            else { return nil }
            return (category, amount)
        }
        .sorted { ($0.amount.magnitude.minor, $0.category.name) > ($1.amount.magnitude.minor, $1.category.name) }
        .prefix(6).map(\.self)
    }
}
