import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Adds or changes a Recurring charge, or corrects one the app found.
struct ChargeForm: View {
    enum Subject {
        case new
        case change(API.RecurringCharge)
        case suggestion(API.ChargeSuggestion)
    }

    let subject: Subject
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Runs.self) private var runs
    @State private var isIncome = false
    @State private var amount = ""
    @State private var name = ""
    @State private var categoryID: String?
    @State private var accountID: String?
    @State private var householdID: String?
    @State private var varies = false
    @State private var setsAside = false
    @State private var schedule: API.Schedule
    @State private var changedFrom: Day
    @State private var picksCategory = false
    /// What counts when no Account says it.
    @State private var ownCurrency = ""
    @State private var graceDays = 3
    /// Something that ends can be put aside from an earlier month.
    @State private var provisionFrom: Day?
    /// What to do with the lines a suggestion was found in.
    @State private var matchesPast = true
    @State private var createsRule = false
    private let former: Money?

    init(_ subject: Subject, today: Day) {
        self.subject = subject
        _changedFrom = State(initialValue: today)
        switch subject {
        case .new:
            former = nil
            _schedule = State(initialValue: API.Schedule(every: 1, unit: .month, start: today))
        case .change(let charge):
            // the last one planned: a rise already dated is not undone by changing the name
            former = charge.amount
            _schedule = State(initialValue: charge.schedule)
            _isIncome = State(initialValue: !charge.amount.isNegative)
            _amount = State(initialValue: charge.amount.magnitude.fieldText())
            _name = State(initialValue: charge.name)
            _categoryID = State(initialValue: charge.categoryId)
            _accountID = State(initialValue: charge.accountId)
            _householdID = State(initialValue: charge.shared ? charge.householdId : nil)
            _varies = State(initialValue: charge.amountVaries ?? false)
            _setsAside = State(initialValue: charge.setAside ?? false || charge.provisionFrom != nil)
            _graceDays = State(initialValue: charge.graceDays)
            _provisionFrom = State(initialValue: charge.provisionFrom)
            _ownCurrency = State(initialValue: charge.amount.currency)
        case .suggestion(let found):
            former = nil
            let charge = found.charge
            _schedule = State(initialValue: charge.schedule)
            _isIncome = State(initialValue: !charge.amount.isNegative)
            _amount = State(initialValue: charge.amount.magnitude.fieldText())
            _name = State(initialValue: charge.name)
            _categoryID = State(initialValue: charge.categoryId)
            _accountID = State(initialValue: charge.accountId)
            _householdID = State(initialValue: found.shared ? found.householdId : nil)
            _varies = State(initialValue: charge.amountVaries ?? false)
            _graceDays = State(initialValue: found.graceDays)
            _ownCurrency = State(initialValue: charge.amount.currency)
        }
    }

    private var account: API.Account? { directory.account(accountID) }
    private var currency: String { account?.currency ?? (ownCurrency.isEmpty ? directory.currency : ownCurrency) }
    /// Only what ends has a date to start putting aside from.
    private var ends: Bool { schedule.end != nil || schedule.count != nil }
    private var treeID: String? { account?.householdId ?? householdID ?? formerHouseholdID }
    /// A charge kept to oneself stays in its Household's set of categories.
    private var formerHouseholdID: String? {
        switch subject {
        case .new: nil
        case .change(let charge): charge.householdId
        case .suggestion(let found): found.householdId
        }
    }
    /// The former amounts are kept only next to one in the same currency and direction.
    private var keepsAmounts: Bool { typed?.currency == former?.currency && typed?.isNegative == former?.isNegative }
    /// The User's own charge in a Household's set of categories has no set of rules.
    private var canCreateRule: Bool { categoryID != nil && (account?.householdId != nil || householdID != nil || formerHouseholdID == nil) }
    /// An Account of another Member: which one it is stays as it is.
    private var isOnOthersAccount: Bool { accountID != nil && account == nil }
    private var accounts: [API.Account] {
        let usable = directory.usableAccounts
        guard let account, !usable.contains(where: { $0.id == account.id }) else { return usable }
        return [account] + usable
    }
    private var typed: Money? { Money(typed: amount, currency: currency).flatMap { $0.minor > 0 ? (isIncome ? $0 : $0.negated) : nil } }

    var body: some View {
        FormSheet(.chargeFormTitle, canSave: input != nil, typed: [amount, name], save: save) {
            BareSection {
                VStack(spacing: 16) {
                    Picker(selection: $isIncome) {
                        Text(.entryExpense).tag(false)
                        Text(.entryIncome).tag(true)
                    } label: {
                        Text(.chargeFormTitle)
                    }
                    .pickerStyle(.segmented)
                    AmountField(text: $amount, currency: currency)
                }
            }
            if let former, let typed, typed != former {
                if keepsAmounts {
                    Section {
                        DayPicker(title: .chargeFormChangedFrom, day: $changedFrom)
                    } footer: {
                        Text(.chargeFormChangedHint)
                    }.listRowBackground(Color.card)
                } else {
                    BareSection { Text(.chargeFormReplacedHint).font(.footnote).foregroundStyle(.secondaryInk) }
                }
            }
            Section {
                LabeledContent {
                    TextField(text: $name, prompt: Text(verbatim: "")) { Text(.chargeFormName) }.accessibilityLabel(Text(.chargeFormName)).multilineTextAlignment(.trailing)
                } label: {
                    Text(.chargeFormName)
                }
                Button {
                    picksCategory = true
                } label: {
                    FieldRow(title: .entryCategory, value: directory.category(categoryID)?.fullName ?? String(localized: .txNoCategory))
                }
                .foregroundStyle(.primary)
                if !isOnOthersAccount {
                    Picker(selection: $accountID) {
                        Text(.chargeFormAnyAccount).tag(String?.none)
                        ForEach(accounts, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                    } label: {
                        Text(.entryAccount)
                    }
                }
                if accountID == nil {
                    CurrencyPicker(
                        title: .accountsFieldCurrency,
                        currency: Binding {
                            currency
                        } set: {
                            ownCurrency = $0
                        })
                }
            }
            .listRowBackground(Color.card)
            if case .suggestion(let found) = subject { past(found) }
            ScheduleFields(schedule: $schedule)
            Section {
                if account?.householdId == nil { ShareField(householdID: $householdID) }
                Toggle(isOn: $varies) { Text(.chargeFormVaries) }
                if !isIncome { Toggle(isOn: $setsAside) { Text(.chargeFormSetAside) } }
                if !isIncome, setsAside, ends { provision }
            } footer: {
                if !isIncome, setsAside, ends, provisionFrom != nil { Text(.chargeFormProvisionHint) }
            }
            .listRowBackground(Color.card)
            Section {
                Stepper(value: $graceDays, in: 0...90) {
                    LabeledContent {
                        Text(.chargeFormGraceDays(count: graceDays))
                    } label: {
                        Text(.chargeFormGrace)
                    }
                }
            } footer: {
                Text(.chargeFormGraceHint)
            }
            .listRowBackground(Color.card)
        }
        .onChange(of: isIncome) { categoryID = nil }
        // nothing is put aside after the first payment
        .onChange(of: schedule.start) { if let from = provisionFrom, from > schedule.start { provisionFrom = schedule.start } }
        .onChange(of: treeID) { if directory.category(categoryID)?.householdID != treeID { categoryID = nil } }
        .sheet(isPresented: $picksCategory) {
            CategoryPicker(treeID: treeID, isIncome: isIncome, selected: categoryID, canRemove: categoryID != nil) { categoryID = $0 }.environment(directory)
        }
    }

    @ViewBuilder private var provision: some View {
        Toggle(
            isOn: Binding {
                provisionFrom != nil
            } set: {
                provisionFrom = $0 ? schedule.start.adding(months: -3) : nil
            }
        ) { Text(.chargeFormProvision) }
        if let from = provisionFrom {
            DayPicker(
                title: .chargeFormProvisionFrom,
                day: Binding {
                    from
                } set: {
                    provisionFrom = $0
                }, upTo: schedule.start)
        }
    }

    private func past(_ found: API.ChargeSuggestion) -> some View {
        Section {
            Toggle(isOn: $matchesPast) { Text(.suggestionsMatchPast) }
                // without them, it starts with what comes next
                .onChange(of: matchesPast) { schedule.start = matchesPast ? found.schedule.start : Day(found.nextStart) ?? directory.today }
            // the rule files in the category chosen here
            if canCreateRule {
                Toggle(isOn: $createsRule) { Text(.recurringSuggestedCreateRule) }
            }
        } footer: {
            Text(matchesPast ? .suggestionsMatchPastHint(count: found.pastLines) : .suggestionsFromNext)
        }
        .listRowBackground(Color.card)
    }

    private var input: API.RecurringChargeInput? {
        let name = name.trimmingCharacters(in: .whitespaces)
        guard let typed, !name.isEmpty, schedule.isValid else { return nil }
        var input = API.RecurringChargeInput(
            name: name, amount: typed, amountVaries: varies, setAside: setsAside && !isIncome, accountId: accountID, categoryId: categoryID, schedule: schedule)
        if account?.householdId == nil {
            input.shared = householdID != nil
            input.householdId = householdID ?? formerHouseholdID
        }
        if setsAside, !isIncome, ends, let provisionFrom, provisionFrom <= schedule.start { input.provisionFrom = provisionFrom }
        input.graceDays = graceDays
        if case .change = subject {
            input.amountFrom = typed == former || !keepsAmounts ? nil : changedFrom
        }
        return input
    }

    private func save() async throws {
        guard let input else { return }
        let accepted = try await connection.write { [subject, matchesPast, createsRule = createsRule && canCreateRule] client -> API.AcceptChargeSuggestionResult? in
            switch subject {
            case .new: _ = try await client.createRecurringCharge(body: .json(input)).created
            case .change(let charge): _ = try await client.updateRecurringCharge(path: .init(chargeId: charge.id), body: .json(input)).ok
            case .suggestion(let found):
                let acceptance = found.acceptance(input, matchesPast: matchesPast, createsRule: createsRule)
                return try await client.acceptChargeSuggestion(body: .json(acceptance)).created.body.json
            }
            return nil
        }
        if let accepted { Task { await runs.tell(accepted) } }
    }
}

extension API.ChargeSuggestion {
    /// The Recurring charge as the app understood it.
    var charge: API.RecurringChargeInput {
        var input = API.RecurringChargeInput(
            name: merchant, amount: amount, amountVaries: !amountFixed, accountId: accountId, categoryId: categoryId, schedule: schedule, graceDays: graceDays)
        // its category is of that Household even when the charge is the User's own
        input.shared = shared
        input.householdId = householdId
        return input
    }

    /// The lines already there settle its past Due items.
    func acceptance(_ charge: API.RecurringChargeInput, matchesPast: Bool = true, createsRule: Bool = false) -> API.AcceptChargeSuggestionInput {
        .init(scope: scope, merchantKey: merchantKey, sign: sign == ._in ? ._in : .out, accountId: accountId, charge: charge, matchPast: matchesPast, createRule: createsRule)
    }
}

/// The Merchants that come back regularly, to turn into Recurring charges.
struct ChargeSuggestionsView: View {
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.ChargeSuggestion]>()
    @State private var submitter = Submitter()
    @State private var changed: API.ChargeSuggestion?
    @Environment(Runs.self) private var runs

    var body: some View {
        AppList(loader) {
            try await $0.listChargeSuggestions().ok.body.json
        } content: { found in
            if !found.isEmpty { BareSection { Text(.suggestionsIntro).font(.subheadline).foregroundStyle(.secondaryInk).frame(maxWidth: .infinity, alignment: .leading) } }
            ForEach(found, id: \.self) { suggestion in
                Section { card(suggestion).listRowBackground(Color.card) }
            }
        }
        .overlay { if loader.value?.isEmpty == true { MessageState(look: Look("sparkles", .green), title: .suggestionsNone, message: .suggestionsNoneMessage) } }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.suggestionsTitle)
        .sheet(item: $changed) { ChargeForm(.suggestion($0), today: directory.today).environment(directory) }
    }

    private func card(_ suggestion: API.ChargeSuggestion) -> some View {
        VStack(spacing: 14) {
            Row(
                title: Text(suggestion.merchant),
                subtitle: Text(suggestion.amountFixed ? suggestion.schedule.summary : "\(suggestion.schedule.summary) · \(String(localized: .suggestionsVaries))")
            ) {
                IconTile(directory.category(suggestion.categoryId)?.look ?? .noCategory)
            } trailing: {
                AmountText(movement: suggestion.amount)
            }
            Reflow(spacing: 10) {
                PillButton(title: .actionConfirm, isMain: true) { accept(suggestion) }
                    .about(Text(suggestion.merchant))
                PillButton(title: .actionChange, isMain: false, isOnCard: true) { changed = suggestion }.about(Text(suggestion.merchant))
            }
            Button {
                ignore(suggestion)
            } label: {
                Text(.suggestionsIgnore).font(.subheadline).frame(minHeight: 44).contentShape(.rect)
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.secondaryInk)
            .about(Text(suggestion.merchant))
            .padding(.vertical, -10)
        }
        .padding(.vertical, 6)
    }

    private func accept(_ suggestion: API.ChargeSuggestion) {
        Task {
            await submitter.run {
                let accepted = try await connection.write { try await $0.acceptChargeSuggestion(body: .json(suggestion.acceptance(suggestion.charge))).created.body.json }
                Task { await runs.tell(accepted) }
            }
        }
    }

    private func ignore(_ suggestion: API.ChargeSuggestion) {
        run {
            _ = try await $0.dismissChargeSuggestion(
                body: .json(.init(scope: suggestion.scope, merchantKey: suggestion.merchantKey, sign: suggestion.sign == ._in ? ._in : .out, accountId: suggestion.accountId))
            ).noContent
        }
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}

extension API.ChargeSuggestion: @retroactive Identifiable {
    public var id: String { "\(scope)/\(merchantKey)/\(sign.rawValue)/\(accountId)" }
}
