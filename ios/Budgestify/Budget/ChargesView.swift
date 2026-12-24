import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The Recurring charges, spending then income.
struct ChargesView: View {
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @State private var loader = Loader<Int>()
    @State private var showsArchived = false

    var body: some View {
        AppList(loader) {
            try await $0.listChargeSuggestions().ok.body.json.count
        } content: { suggestions in
            let active = directory.charges.filter { !$0.archived }
            let archived = directory.charges.filter(\.archived)
            if suggestions > 0 {
                Section {
                    RouteLink(.chargeSuggestions) {
                        Row(title: Text(.chargesSuggestions(count: suggestions)).fontWeight(.semibold), subtitle: Text(.chargesSuggestionsHint)) {
                            Image(systemName: "sparkles").font(.title3).accessibilityHidden(true)
                        } trailing: {
                            EmptyView()
                        }
                    }
                    .foregroundStyle(.onSoftTint)
                    .listRowBackground(Color.softTint)
                }
            }
            if active.isEmpty {
                Section { Text(.chargesNoneMessage).foregroundStyle(.secondaryInk).listRowBackground(Color.card) }
            }
            group(.txSpending, active.filter(\.amount.isNegative))
            group(.txIncome, active.filter { !$0.amount.isNegative })
            if !archived.isEmpty {
                Section { Toggle(isOn: $showsArchived.animation()) { Text(.chargesShowArchived) }.listRowBackground(Color.card) }
                if showsArchived { group(.chargesArchived, archived) }
            }
        }
        .screenTitle(.shortcutsCharges)
        .toolbar { ToolbarItem(placement: .topBarTrailing) { AddButton(sheet: .newCharge) } }
    }

    @ViewBuilder private func group(_ title: LocalizedStringResource, _ charges: [API.RecurringCharge]) -> some View {
        if !charges.isEmpty {
            Section {
                ForEach(charges, id: \.id) { charge in RouteLink(.charge(id: charge.id)) { ChargeRow(charge: charge) } }
            } header: {
                GroupTitle(title: String(localized: title))
            }
            .listRowBackground(Color.card)
        }
    }
}

private struct ChargeRow: View {
    let charge: API.RecurringCharge
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts

    var body: some View {
        Row(title: Text(charge.name), subtitle: subtitle) {
            IconTile(directory.category(charge.categoryId)?.look ?? .noCategory)
        } trailing: {
            AmountText(movement: charge.currentAmount)
        }
    }

    private var subtitle: Text {
        let when = charge.schedule.summary
        if let change = charge.priceChange {
            return Text("\(when) · \(String(localized: .chargesNowCosts(amount: amounts(change.amount))))").foregroundStyle(.danger)
        }
        if charge.setAside == true, let monthly = charge.monthlySetAside {
            return Text("\(when) · \(String(localized: .chargesSetAside(amount: amounts(monthly.magnitude))))")
        }
        return Text(charge.shared ? "\(when) · \(String(localized: .txShared))" : when)
    }
}

extension API.Schedule {
    /// "Le 15", "Toutes les 2 semaines", "Dernier jour du mois"
    var summary: String {
        switch unit {
        case .day: String(localized: .scheduleEveryDays(count: every))
        case .week: String(localized: .scheduleEveryWeeks(count: every))
        case .year: String(localized: .scheduleEveryYears(count: every))
        case .month where every > 1: String(localized: .scheduleEveryMonths(count: every))
        case .month:
            switch dayMode {
            case .lastDay: String(localized: .scheduleLastDay)
            case .lastBusinessDay: String(localized: .scheduleLastBusinessDay)
            default: String(localized: .scheduleOnThe(day: String(start.day)))
            }
        }
    }
}
