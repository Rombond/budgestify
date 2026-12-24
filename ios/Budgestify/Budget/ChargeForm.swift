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
        }
    }

    private var account: API.Account? { directory.account(accountID) }
    private var currency: String { account?.currency ?? former?.currency ?? directory.currency }
    private var treeID: String? { account?.householdId ?? householdID ?? formerHouseholdID }
    /// A charge kept to oneself stays in its Household's set of categories.
    private var formerHouseholdID: String? {
        switch subject {
        case .new: nil
        case .change(let charge): charge.householdId
        case .suggestion(let found): found.householdId
        }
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
                Section {
                    DayPicker(title: .chargeFormChangedFrom, day: $changedFrom)
                } footer: {
                    Text(.chargeFormChangedHint)
                }.listRowBackground(Color.card)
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
                Picker(selection: $accountID) {
                    Text(.chargeFormAnyAccount).tag(String?.none)
                    ForEach(directory.usableAccounts, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                } label: {
                    Text(.entryAccount)
                }
            }
            .listRowBackground(Color.card)
            ScheduleFields(schedule: $schedule)
            Section {
                if account?.householdId == nil { ShareField(householdID: $householdID) }
                Toggle(isOn: $varies) { Text(.chargeFormVaries) }
                if !isIncome { Toggle(isOn: $setsAside) { Text(.chargeFormSetAside) } }
            }
            .listRowBackground(Color.card)
        }
        .onChange(of: isIncome) { categoryID = nil }
        .onChange(of: treeID) { if directory.category(categoryID)?.householdID != treeID { categoryID = nil } }
        .sheet(isPresented: $picksCategory) {
            CategoryPicker(treeID: treeID, isIncome: isIncome, canRemove: categoryID != nil) { categoryID = $0 }.environment(directory)
        }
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
        if case .change(let charge) = subject {
            input.amountFrom = typed == former ? nil : changedFrom
            // only what ends has a date to start putting aside from
            let ends = schedule.end != nil || schedule.count != nil
            if setsAside, !isIncome, ends, let from = charge.provisionFrom, from <= schedule.start { input.provisionFrom = from }
        }
        if case .suggestion(let found) = subject { input.graceDays = found.graceDays }
        return input
    }

    private func save() async throws {
        guard let input else { return }
        _ = try await connection.write { [subject] client in
            switch subject {
            case .new: _ = try await client.createRecurringCharge(body: .json(input)).created
            case .change(let charge): _ = try await client.updateRecurringCharge(path: .init(chargeId: charge.id), body: .json(input)).ok
            case .suggestion(let found): _ = try await client.acceptChargeSuggestion(body: .json(found.acceptance(input))).created
            }
        }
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
    func acceptance(_ charge: API.RecurringChargeInput) -> API.AcceptChargeSuggestionInput {
        .init(scope: scope, merchantKey: merchantKey, sign: sign == ._in ? ._in : .out, accountId: accountId, charge: charge, matchPast: true)
    }
}

/// The Merchants that come back regularly, to turn into Recurring charges.
struct ChargeSuggestionsView: View {
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.ChargeSuggestion]>()
    @State private var submitter = Submitter()
    @State private var changed: API.ChargeSuggestion?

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
            HStack(spacing: 10) {
                PillButton(title: .actionConfirm, isMain: true) { run { _ = try await $0.acceptChargeSuggestion(body: .json(suggestion.acceptance(suggestion.charge))).created } }
                PillButton(title: .actionChange, isMain: false, isOnCard: true) { changed = suggestion }
            }
        }
        .padding(.vertical, 6)
        .swipeActions {
            Button {
                ignore(suggestion)
            } label: {
                Text(.suggestionsIgnore)
            }
        }
        .contextMenu {
            Button {
                ignore(suggestion)
            } label: {
                Label {
                    Text(.suggestionsIgnore)
                } icon: {
                    Image(systemName: "eye.slash")
                }
            }
        }
        .accessibilityAction(named: Text(.suggestionsIgnore)) { ignore(suggestion) }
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
