import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What converts the other currencies into the Household's Reference currency. Its admins can force a rate.
struct RatesView: View {
    private struct Edited: Identifiable {
        let rate: API.FxRate?
        var id: String { rate?.currency ?? "" }
    }

    let household: API.Household
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.FxRate]>()
    @State private var edited: Edited?

    var body: some View {
        let isAdmin = directory.isAdmin(of: household.id)
        AppList(loader) { [household] in
            try await $0.listHouseholdFxRates(path: .init(householdId: household.id)).ok.body.json
        } content: { rates in
            Section {
                if rates.isEmpty { Text(.fxEmpty).foregroundStyle(.secondaryInk) }
                ForEach(rates, id: \.currency) { rate in
                    Button {
                        edited = Edited(rate: rate)
                    } label: {
                        HStack {
                            Row(title: rate.title, subtitle: rate.staleDays(directory.today).map { Text(.fxStale(days: $0.formatted())).foregroundStyle(.danger) } ?? rate.subtitle)
                            {
                                EmptyView()
                            } trailing: {
                                EmptyView()
                            }
                            .fixedSize(horizontal: false, vertical: true)
                            if isAdmin { Chevron() }
                        }
                    }
                    .foregroundStyle(.primary)
                    .allowsHitTesting(isAdmin)
                }
            } footer: {
                Text(.fxDescription(currency: household.referenceCurrency, household: household.name))
            }
            .listRowBackground(Color.card)
        }
        .screenTitle(.fxTitle)
        .toolbar {
            if isAdmin {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        edited = Edited(rate: nil)
                    } label: {
                        Label {
                            Text(.fxForce)
                        } icon: {
                            Image(systemName: "plus")
                        }
                    }
                }
            }
        }
        .sheet(item: $edited) { RateForm(household: household, rate: $0.rate).environment(directory) }
    }
}

extension API.FxRate {
    fileprivate var title: Text {
        guard let rate else { return Text(currency) }
        // a forced rate as it was typed, an automatic one without its ten decimals
        let number = forced ? rate.typedDecimal : Decimal(string: rate)?.formatted(.number.precision(.significantDigits(1...6))) ?? rate
        return Text(.fxRate(currency: currency, rate: number, reference: reference))
    }

    fileprivate var subtitle: Text {
        let day = date.flatMap { Day($0) }?.formatted(.dateTime.day().month(.abbreviated).year()) ?? ""
        return switch source {
        case .manual: Text(.fxSourceManual)
        case .boc: Text(.fxSourceBoc(date: day))
        case .ecb: Text(.fxSourceEcb(date: day))
        case .cross: Text(.fxSourceCross(date: day))
        case .none: Text(.fxNone(currency: currency)).foregroundStyle(.danger)
        }
    }

    /// Banks publish a rate each working day: past four days something is wrong.
    fileprivate func staleDays(_ today: Day) -> Int? {
        guard !forced, let day = date.flatMap({ Day($0) }) else { return nil }
        let days = day.days(to: today)
        return days > 4 ? days : nil
    }
}

/// Forces the rate of a currency, for every date.
private struct RateForm: View {
    let household: API.Household
    let rate: API.FxRate?
    @Environment(Connection.self) private var connection
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var currency: String
    @State private var typed: String
    @FocusState private var isFocused: Bool

    init(household: API.Household, rate: API.FxRate?) {
        self.household = household
        self.rate = rate
        _currency = State(initialValue: rate?.currency ?? "")
        _typed = State(initialValue: rate?.forced == true ? rate?.rate?.typedDecimal ?? "" : "")
    }

    var body: some View {
        let value = typed.apiDecimal
        FormSheet(.fxForce, canSave: value != nil && !currency.isEmpty && currency != household.referenceCurrency, typed: [typed]) {
            guard let value else { return }
            _ = try await connection.write { [household, currency] in
                try await $0.putForcedFxRate(path: .init(householdId: household.id, currency: currency), body: .json(.init(rate: value))).ok
            }
        } content: {
            Section {
                if rate == nil { CurrencyPicker(title: .newHouseholdCurrency, currency: $currency) }
                if !currency.isEmpty {
                    LabeledContent {
                        HStack {
                            TextField(text: $typed, prompt: Text(verbatim: "0")) { Text(.fxFieldRate(currency: currency)) }.accessibilityLabel(
                                Text(.fxFieldRate(currency: currency))
                            )
                            .accessibilityLabel(Text(.fxFieldRate(currency: currency))).keyboardType(.decimalPad).multilineTextAlignment(.trailing).focused($isFocused)
                            Text(household.referenceCurrency).foregroundStyle(.secondaryInk)
                        }
                    } label: {
                        Text(verbatim: "1 \(currency) =")
                    }
                }
            } footer: {
                Text(.fxForceHint)
            }
            .listRowBackground(Color.card)
            if let rate, rate.forced {
                Section {
                    Button {
                        clear(rate)
                    } label: {
                        Text(.fxClear).frame(maxWidth: .infinity)
                    }
                    .disabled(submitter.isBusy)
                }
                .listRowBackground(Color.card)
            }
        }
        .presentationDetents([.medium, .large])
        .failureAlert(submitter)
        .onAppear { isFocused = rate != nil }
    }

    private func clear(_ rate: API.FxRate) {
        Task {
            let isCleared = await submitter.run {
                _ = try await connection.write { [household] in
                    try await $0.deleteForcedFxRate(path: .init(householdId: household.id, currency: rate.currency)).noContent
                }
            }
            if isCleared { dismiss() }
        }
    }
}
