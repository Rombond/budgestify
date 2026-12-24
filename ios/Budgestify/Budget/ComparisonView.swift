import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What a scenario changes for each category and for the income of a month, and the amounts it sets for some categories.
struct ComparisonView: View {
    struct Content: Sendable {
        let scenario: API.Scenario
        let comparison: API.ScenarioComparison
    }
    /// A month to come is compared with a typical one, made of the last ones; the others with what happened.
    private struct Asked: Hashable {
        let month: Day
        let lookBack: Int
    }
    /// Opened with the scenario it changes.
    private struct Edited: Hashable, Identifiable {
        let scenario: API.Scenario
        let categoryID: String?
        let currency: String
        var id: Self { self }
    }

    let scenarioID: String
    @State var month: Day
    @State private var lookBack = 6
    @State private var loader = Loader<Content>()
    @State private var edited: Edited?
    @Environment(Directory.self) private var directory

    var body: some View {
        AppList(loader, key: Asked(month: month.firstOfMonth, lookBack: lookBack)) { [scenarioID, month = month.monthText, lookBack] client in
            async let scenario = client.getScenario(path: .init(scenarioId: scenarioID)).ok.body.json
            async let comparison = client.compareScenario(
                path: .init(scenarioId: scenarioID), body: .json(.init(month: month, baseline: .init(mode: .medians, months: lookBack)))
            ).ok.body.json
            return try await Content(scenario: scenario, comparison: comparison)
        } header: {
            BareSection { MonthPicker(month: $month) }
        } content: { content in
            totals(content.comparison)
            rows(content, of: .income, title: .budgetWhatifIncome)
            rows(content, of: .charge, title: .budgetWhatifSpending)
            BareSection {
                VStack(spacing: 12) {
                    Button {
                        edited = Edited(scenario: content.scenario, categoryID: nil, currency: currency(of: content))
                    } label: {
                        Text(.whatIfSetAmount)
                    }.buttonStyle(.soft)
                    Text(.whatIfByCategoryHint).font(.footnote).foregroundStyle(.secondaryInk).multilineTextAlignment(.center)
                }
            }
        }
        .screenTitle(.whatIfByCategory)
        .sheet(item: $edited) { edited in
            CategoryAmountForm(scenario: edited.scenario, categoryID: edited.categoryID, currency: edited.currency) { scenario in
                if let content = loader.value { loader.replace(Content(scenario: scenario, comparison: content.comparison)) }
            }
            .environment(directory)
        }
    }

    private func currency(of content: Content) -> String {
        content.comparison.currency ?? directory.household(content.scenario.householdId)?.referenceCurrency ?? directory.currency
    }

    @ViewBuilder private func totals(_ comparison: API.ScenarioComparison) -> some View {
        ForEach(comparison.totals, id: \.currency) { total in
            Section {
                Compared(title: Text(.budgetWhatifIncome), base: total.baseline.income, amount: total.scenario.income, delta: total.delta.income, isGoodUp: true)
                Compared(title: Text(.budgetWhatifSpending), base: total.baseline.spending, amount: total.scenario.spending, delta: total.delta.spending, isGoodUp: false)
                Compared(title: Text(.budgetWhatifLeftOver).bold(), base: total.baseline.leftOver, amount: total.scenario.leftOver, delta: total.delta.leftOver, isGoodUp: true)
            }
            .listRowBackground(Color.card)
        }
        Section {
            if comparison.basis == .medians {
                Picker(selection: $lookBack) {
                    ForEach([3, 6, 12, 24], id: \.self) { Text(.whatIfLookBackMonths(count: $0)).tag($0) }
                } label: {
                    Text(.whatIfLookBack)
                }
            }
            if comparison.totals.isEmpty { Text(.budgetWhatifEmpty).foregroundStyle(.secondaryInk) }
        } footer: {
            VStack(alignment: .leading, spacing: 8) {
                Text(comparison.basis == .medians ? .budgetWhatifBasisMedians(count: comparison.monthsUsed) : .budgetWhatifBasisActuals)
                let ignored = comparison.ignoredChargeIds.count + comparison.ignoredCategoryIds.count
                if ignored > 0 { Text(.whatIfIgnored(count: ignored)).foregroundStyle(.danger) }
            }
        }
        .listRowBackground(Color.card)
    }

    @ViewBuilder private func rows(_ content: Content, of kind: API.ScenarioLineKind, title: LocalizedStringResource) -> some View {
        let rows = content.comparison.rows.filter { $0.kind == kind }.sorted { $0.scenario.minor > $1.scenario.minor }
        if !rows.isEmpty {
            Section {
                ForEach(rows, id: \.self) { row in
                    let category = directory.category(row.categoryId)
                    let isSet = content.scenario.categories.contains { $0.categoryId == row.categoryId && $0.amount.currency == row.scenario.currency }
                    let compared = Compared(
                        title: Text(category?.name ?? String(localized: row.categoryId == nil ? .budgetWhatifUncategorised : .budgetWhatifUnknownCategory)),
                        look: category?.look ?? .noCategory, base: row.baseline, amount: row.scenario, delta: row.delta, isGoodUp: kind == .income, isSet: isSet)
                    if category == nil {
                        // no amount can be set without a category
                        compared
                    } else {
                        Button {
                            edited = Edited(scenario: content.scenario, categoryID: row.categoryId, currency: row.scenario.currency)
                        } label: {
                            compared
                        }
                        .foregroundStyle(.primary)
                    }
                }
            } header: {
                SectionTitle(title)
            }
            .listRowBackground(Color.card)
        }
    }
}

/// An amount with the scenario, and what it is without it.
private struct Compared: View {
    let title: Text
    var look: Look?
    let base: Money
    let amount: Money
    let delta: Money
    /// More income is good news, more spending is not.
    let isGoodUp: Bool
    var isSet = false
    @Environment(\.amounts) private var amounts

    /// Said only when it differs.
    private var subtitle: Text? { isSet ? Text(.whatIfBaseSet(amount: amounts(base))) : delta.isZero ? nil : Text(.whatIfBase(amount: amounts(base))) }

    var body: some View {
        Row(title: title, subtitle: subtitle) {
            if let look { IconTile(look) }
        } trailing: {
            AmountText(amount).fontWeight(.semibold)
            if !delta.isZero {
                Text(amounts(delta, sign: .always)).font(.footnote).monospacedDigit()
                    .foregroundStyle(delta.isNegative == isGoodUp ? AnyShapeStyle(.danger) : AnyShapeStyle(.accent))
            }
        }
        .accessibilityElement(children: .combine)
    }
}

/// Sets what a category comes to in the scenario, whatever it comes to without it.
private struct CategoryAmountForm: View {
    let scenario: API.Scenario
    let currency: String
    let isNew: Bool
    let saved: (API.Scenario) -> Void
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var categoryID: String?
    @State private var amount: String
    @State private var picksCategory = false
    @State private var submitter = Submitter()

    init(scenario: API.Scenario, categoryID: String?, currency: String, saved: @escaping (API.Scenario) -> Void) {
        self.scenario = scenario
        self.currency = currency
        self.saved = saved
        isNew = categoryID == nil
        _categoryID = State(initialValue: categoryID)
        _amount = State(initialValue: scenario.categories.first { $0.categoryId == categoryID && $0.amount.currency == currency }?.amount.fieldText() ?? "")
    }

    private var isSet: Bool { scenario.categories.contains(where: isThis) }
    private func isThis(_ change: API.ScenarioCategoryOverride) -> Bool { change.categoryId == categoryID && change.amount.currency == currency }

    var body: some View {
        let typed = Money(typed: amount, currency: currency).flatMap { $0.isNegative ? nil : $0 }
        FormSheet(.whatIfSetAmountTitle, canSave: typed != nil && categoryID != nil, typed: [amount]) {
            guard let typed, let categoryID else { return }
            try await save(.init(categoryId: categoryID, amount: typed))
        } content: {
            BareSection {
                VStack(spacing: 0) {
                    AmountField(text: $amount, currency: currency)
                    Text(.capFormEach).font(.subheadline).foregroundStyle(.secondaryInk)
                }
            }
            Section {
                Button {
                    picksCategory = true
                } label: {
                    let category = directory.category(categoryID)
                    HStack {
                        Row(title: Text(category?.fullName ?? String(localized: .txPickCategory))) {
                            IconTile(category?.look ?? .noCategory)
                        } trailing: {
                            EmptyView()
                        }
                        if isNew { Chevron() }
                    }
                }
                .foregroundStyle(.primary)
                .disabled(!isNew)
            } footer: {
                Text(.budgetScenarioCategoriesHint)
            }
            .listRowBackground(Color.card)
            if !isNew, isSet {
                Section {
                    Button(role: .destructive) {
                        Task { if await submitter.run({ try await save(nil) }) { dismiss() } }
                    } label: {
                        Text(.whatIfUnsetAmount).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .disabled(submitter.isBusy)
                }
                .listRowBackground(Color.card)
            }
        }
        .failureAlert(submitter)
        .sheet(isPresented: $picksCategory) {
            CategoryPicker(treeID: scenario.householdId, isIncome: false, hasBothKinds: true, selected: categoryID) { categoryID = $0 }.environment(directory)
        }
    }

    private func save(_ change: API.ScenarioCategoryOverride?) async throws {
        var input = try await scenario.input(connection, directory)
        input.categories = (input.categories ?? []).filter { !isThis($0) } + (change.map { [$0] } ?? [])
        saved(try await connection.update(scenario, input))
    }
}
