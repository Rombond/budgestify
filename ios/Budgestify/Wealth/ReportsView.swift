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
    @State private var loader = Loader<API.SpendingReport>()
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
        return AppList(loader, key: Key(household: household.id, span: span)) {
            try await $0.getSpendingByCategory(query: .init(householdId: household.id, from: first.monthText, to: today.monthText)).ok.body.json
        } header: {
            BareSection {
                Picker(selection: $span) {
                    ForEach(Span.allCases, id: \.self) { Text($0.title).tag($0) }
                } label: {
                    Text(.networthRange)
                }
                .pickerStyle(.segmented)
            }
        } content: { report in
            let totals = totals(report, first: first)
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
