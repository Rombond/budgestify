import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What the Left to live holds from other currencies, and what it leaves out for want of an exchange rate.
struct OtherCurrencies: View {
    let value: API.LeftToLive
    @Environment(\.amounts) private var amounts

    var body: some View {
        if let converted = value.converted, !converted.isEmpty { Text(.homeLtlConverted(amounts: list(converted))) }
        if let unconverted = value.unconverted, !unconverted.isEmpty { Text(.homeLtlUnconverted(amounts: list(unconverted))) }
    }

    private func list(_ totals: [API.ForecastTotals]) -> String {
        totals.map { amounts($0.leftToLive) }.formatted(.list(type: .and))
    }
}

/// How the Left to live of the month is worked out.
struct LeftToLiveView: View {
    /// Today's when nil.
    let month: Day?
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<API.LeftToLive>()
    @State private var householdID: String?

    var body: some View {
        let shown = month ?? directory.today
        let scope = Scope(householdID: householdID, month: shown)
        AppList(loader, key: scope) {
            try await $0.getLeftToLive(query: .init(householdId: scope.householdID, month: shown.monthText)).ok.body.json
        } content: { value in
            let all = value.together ?? value.totals
            if all.isEmpty { Section { Text(.budgetLtlEmpty).foregroundStyle(.secondaryInk).listRowBackground(Color.card) } }
            ForEach(all.main(directory.household(householdID)?.referenceCurrency ?? directory.currency).map { main in [main] + all.filter { $0 != main } } ?? [], id: \.currency) {
                totals in
                Calculation(totals: totals, month: shown, householdID: householdID, isNow: month == nil)
            }
            if let parts = value.parts, !parts.isEmpty { Parts(own: value.totals, parts: parts) }
            Section {
            } footer: {
                VStack(alignment: .leading, spacing: 8) {
                    OtherCurrencies(value: value)
                    let unresolved = (value.parts ?? []).reduce(0) { $0 + $1.unresolved }
                    if unresolved > 0 { Text(.ltlUnresolved(count: unresolved)).foregroundStyle(.danger) }
                    Text(directory.household(householdID).map { .ltlFooterHousehold(household: $0.name) } ?? .ltlFooter)
                }
            }
        }
        .scopedTitle(.budgetLtlTitle, householdID: $householdID)
    }

    private struct Calculation: View {
        let totals: API.ForecastTotals
        /// A day of the month, today in the current one.
        let month: Day
        let householdID: String?
        let isNow: Bool
        @Environment(\.amounts) private var amounts

        var body: some View {
            BareSection {
                Headline(caption: "\(month.monthName) · \(totals.currency)", money: totals.leftToLive) {
                    let last = month.lastOfMonth
                    if isNow, totals.leftToLive.minor > 0, let daily = totals.leftToLive.divided(by: month.days(to: last) + 1) {
                        Text(.ltlPerDay(amount: amounts(daily), day: last.formatted(.dateTime.day().month(.wide)))).font(.subheadline).foregroundStyle(.income)
                    } else if totals.leftToLive.isNegative {
                        Text(.budgetLtlNegative).font(.subheadline).foregroundStyle(.danger)
                    }
                }
            }
            Section {
                RouteLink(.transactions(lines(.income))) {
                    line(.budgetLtlIncome, AmountText(totals.income).foregroundStyle(.income))
                }
                RouteLink(.charges) { line(.budgetLtlCharges, AmountText(totals.charges.magnitude.negated)) }
                RouteLink(.transactions(lines(.spending))) {
                    line(.budgetLtlSpentOutside, AmountText(totals.spentOutsideCharges.magnitude.negated))
                }
                line(.budgetLtlTitle, AmountText(totals.leftToLive)).fontWeight(.semibold)
            } header: {
                SectionTitle(.ltlCalculation)
            }
            .listRowBackground(Color.card)
        }

        /// The User's figures hold their part of what is shared: its lines are listed with their own.
        private func lines(_ kind: TransactionFilter.Kind) -> TransactionFilter {
            TransactionFilter(householdID: householdID, from: month.firstOfMonth, to: month.lastOfMonth, isShared: householdID != nil, kind: kind)
        }

        private func line(_ title: LocalizedStringResource, _ amount: some View) -> some View {
            ViewThatFits(in: .horizontal) {
                HStack {
                    Text(title)
                    Spacer(minLength: 12)
                    amount
                }.lineLimit(1)
                VStack(alignment: .leading) {
                    Text(title)
                    amount
                }.frame(maxWidth: .infinity, alignment: .leading)
            }
            .accessibilityElement(children: .combine)
        }
    }

    private struct Parts: View {
        let own: [API.ForecastTotals]
        let parts: [API.HouseholdPart]
        @Environment(Directory.self) private var directory

        var body: some View {
            Section {
                row(Text(.homeLtlOwn), SolidTile("person", .hueGreenSolid), own)
                ForEach(parts, id: \.householdId) { part in
                    row(Text(.homeLtlPart(household: directory.household(part.householdId)?.name ?? "")), SolidTile("house", .hueBlueSolid), part.totals)
                }
            } header: {
                SectionTitle(.ltlYoursAndShared)
            }
            .listRowBackground(Color.card)
        }

        private func row(_ title: Text, _ icon: SolidTile, _ totals: [API.ForecastTotals]) -> some View {
            Row(title: title) {
                icon
            } trailing: {
                ForEach(totals, id: \.currency) { AmountText($0.leftToLive) }
                if totals.isEmpty { AmountText(Money(minor: 0, currency: directory.currency)) }
            }
        }
    }
}
