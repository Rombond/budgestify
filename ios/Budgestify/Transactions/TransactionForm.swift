import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What is being typed: an expense, an income or a Transfer.
struct TransactionDraft {
    enum Kind: CaseIterable { case expense, income, transfer }

    var kind = Kind.expense
    var amount = ""
    var received = ""
    var accountID: String?
    var toAccountID: String?
    var categoryID: String?
    /// Picked by hand: a suggestion no longer replaces it.
    var isCategoryPicked = false
    var date: Day
    var description = ""
    var note = ""
    var householdID: String?
    /// On a joint Account, the Member whose own expense it is.
    var personalChargeUserID: String?

    init(today: Day, accountID: String?, householdID: String? = nil) {
        date = today
        self.accountID = accountID
        self.householdID = householdID
    }

    init(_ input: API.TransactionInput) {
        self.init(today: input.date, accountID: input.accountId)
        kind = input.amount.isNegative ? .expense : .income
        amount = input.amount.magnitude.fieldText()
        categoryID = input.categoryId
        isCategoryPicked = input.categoryId != nil
        description = input.description ?? ""
        note = input.note ?? ""
        householdID = input.shared == true ? input.householdId : nil
        personalChargeUserID = input.personalChargeUserId.flatMap { $0.isEmpty ? nil : $0 }
    }

    /// The currency of the Account that receives gives back the amount typed: only the rate is sent.
    init(_ input: API.TransferInput, received currency: String?) {
        self.init(today: input.date, accountID: input.fromAccountId)
        kind = .transfer
        amount = input.amount.magnitude.fieldText()
        toAccountID = input.toAccountId
        if let rate = input.rate, let currency { received = input.amount.magnitude.converted(at: rate, to: currency)?.fieldText() ?? "" }
        description = input.description ?? ""
        note = input.note ?? ""
    }
}

/// Types a Transaction. Without network it is kept on the device and sent later.
struct TransactionForm: View {
    enum Subject {
        case new(TransactionDraft)
        case change(API.Transaction, isRecordedByMe: Bool)
        case waiting(Entry)
    }

    let subject: Subject
    @Environment(Session.self) private var session
    @Environment(Connection.self) private var connection
    @Environment(Runs.self) private var runs
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.dismiss) private var dismiss
    @State private var draft: TransactionDraft
    @State private var suggestion = Loader<API.CategorySuggestResult>()
    @State private var picksCategory = false
    @State private var asksToDiscard = false
    @State private var isSaving = false
    @FocusState private var isAmountFocused: Bool

    init(_ subject: Subject, _ directory: Directory) {
        self.subject = subject
        let draft: TransactionDraft =
            switch subject {
            case .new(let draft): draft
            case .change(let transaction, _): TransactionDraft(transaction.input)
            case .waiting(let entry):
                switch entry.content {
                case .transaction(let input): TransactionDraft(input)
                case .transfer(let input): TransactionDraft(input, received: directory.account(input.toAccountId)?.currency)
                }
            }
        _draft = State(initialValue: draft)
    }

    var body: some View {
        let account = directory.account(draft.accountID)
        FormSheet(.entryTitle, canSave: content != nil && !isLocked, typed: [draft.amount, draft.received, draft.description, draft.note], save: save) {
            if isLocked { Section { Text(isGone ? .entryGone : .entryLocked).foregroundStyle(.secondaryInk).listRowBackground(Color.card) } }
            if directory.usableAccounts.isEmpty, case .new = subject {
                Section {
                    Text(.entryNoAccount).foregroundStyle(.secondaryInk)
                    Button {
                        router.sheet = .newAccount
                    } label: {
                        Text(.accountFormNew)
                    }
                }
                .listRowBackground(Color.card)
            }
            if case .waiting(let entry) = subject, let refusal = entry.refusal {
                Section { Text(.entryRefused(reason: String(localized: Failure.refused(refusal).message))).foregroundStyle(.danger).listRowBackground(Color.card) }
            }
            BareSection {
                VStack(spacing: 16) {
                    if changed?.transferId == nil {
                        Picker(selection: $draft.kind) {
                            Text(.entryExpense).tag(TransactionDraft.Kind.expense)
                            Text(.entryIncome).tag(TransactionDraft.Kind.income)
                            if !isChange { Text(.entryTransfer).tag(TransactionDraft.Kind.transfer) }
                        } label: {
                            Text(.entryTitle)
                        }
                        .pickerStyle(.segmented)
                    }
                    AmountField(text: $draft.amount, currency: currency).focused($isAmountFocused)
                }
            }
            if draft.kind == .transfer { transferRows } else { rows(account) }
            Section {
                TextField(text: $draft.description, prompt: Text(.entryDescription)) { Text(.entryDescription) }.accessibilityLabel(Text(.entryDescription))
                TextField(text: $draft.note, prompt: Text(.entryNote), axis: .vertical) { Text(.entryNote) }.accessibilityLabel(Text(.entryNote))
            }
            .listRowBackground(Color.card)
            if case .waiting(let entry) = subject, !isGone {
                Section {
                    Button(role: .destructive) {
                        asksToDiscard = true
                    } label: {
                        Text(.entryDiscard).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .listRowBackground(Color.card)
                    .confirmationDialog(Text(isLocked ? .entryDiscardLockedQuestion : .entryDiscardQuestion), isPresented: $asksToDiscard, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            session.outbox.remove(entry.id)
                            dismiss()
                        } label: {
                            Text(.entryDiscard)
                        }
                    }
                }
            }
        }
        .onAppear { if case .new = subject { isAmountFocused = true } }
        .onChange(of: draft.kind) {
            draft.categoryID = nil
            draft.isCategoryPicked = false
        }
        .task(id: suggestionKey) { await suggest() }
        .sheet(isPresented: $picksCategory) {
            CategoryPicker(treeID: treeID, isIncome: draft.kind == .income, hasBothKinds: true, suggestions: suggested, selected: draft.categoryID, canRemove: draft.categoryID != nil) { id in
                draft.categoryID = id
                draft.isCategoryPicked = true
            }
            .environment(directory)
        }
    }

    private struct SuggestionKey: Hashable {
        let description: String
        let accountID: String?
        let kind: TransactionDraft.Kind
        let householdID: String?
    }
    private var suggestionKey: SuggestionKey { SuggestionKey(description: draft.description, accountID: draft.accountID, kind: draft.kind, householdID: treeID) }
    /// What was suggested for other words is not for these.
    private var isSuggestionCurrent: Bool { suggestion.key == AnyHashable(suggestionKey) }

    /// The mark is set by whoever recorded the line; only an admin of the Household takes it away or gives it to someone else.
    private var keepsCharge: Bool {
        guard case .change(let changed, let isRecordedByMe) = subject, let household = directory.account(draft.accountID)?.householdId else { return false }
        return !directory.isAdmin(of: household) && (changed.personalChargeUserId != nil || !isRecordedByMe)
    }
    private var isChange: Bool { if case .change = subject { true } else { false } }
    /// It may have reached the server: another content under the same key is refused there.
    private var isLocked: Bool { if case .waiting = subject, !isSaving { isGone || waiting?.canChange == false } else { false } }
    /// The entry as it is now: it may leave while its form is open.
    private var waiting: Entry? { if case .waiting(let entry) = subject { session.outbox.entries.first { $0.id == entry.id } } else { nil } }
    private var isGone: Bool { if case .waiting = subject { waiting == nil } else { false } }

    /// The set of categories: the joint Account's Household, the one it is shared with, or the User's own.
    private var treeID: String? { directory.account(draft.accountID)?.householdId ?? draft.householdID ?? changed?.householdId }

    private var changed: API.Transaction? { if case .change(let transaction, _) = subject { transaction } else { nil } }
    /// The line is on the personal Account of another Member: that Account, and with whom it is shared, are theirs to change.
    private var isOnOthersAccount: Bool { changed.map { directory.account($0.accountId) == nil } ?? false }
    private var currency: String { directory.account(draft.accountID)?.currency ?? changed?.amount.currency ?? directory.currency }

    /// The Account the line is on stays in the list, archived or not, and another currency cannot take its amount.
    private var accounts: [API.Account] {
        guard let changed else { return directory.usableAccounts }
        return directory.accounts.filter { $0.id == changed.accountId || (!$0.archived && !$0.isInvestment && $0.currency == changed.amount.currency) }
    }

    private var suggested: [String] {
        guard isSuggestionCurrent, let result = suggestion.value else { return [] }
        return ([result.suggestion].compactMap(\.self) + result.alternatives).map(\.categoryId)
    }

    @ViewBuilder private func rows(_ account: API.Account?) -> some View {
        Section {
            Button {
                picksCategory = true
            } label: {
                let category = directory.category(draft.categoryID)
                HStack {
                    Row(
                        title: Text(category?.fullName ?? String(localized: .txPickCategory)),
                        subtitle: category != nil && !draft.isCategoryPicked ? Text(.entrySuggested) : nil
                    ) {
                        IconTile(category?.look ?? .noCategory)
                    } trailing: {
                        EmptyView()
                    }
                    Chevron()
                }
            }
            .foregroundStyle(.primary)
            if !isOnOthersAccount { AccountPicker(title: .entryAccount, selection: $draft.accountID, accounts: accounts) }
            DayPicker(title: .entryDate, day: $draft.date)
            if let account {
                if account.householdId != nil {
                    Row(title: Text(directory.household(account.householdId)?.name ?? ""), subtitle: Text(.entryJointAccount)) {
                        SolidTile("person.2.fill", .hueVioletSolid)
                    } trailing: {
                        EmptyView()
                    }
                    Picker(selection: $draft.personalChargeUserID) {
                        Text(.txPersonalChargeNone).tag(String?.none)
                        ForEach(directory.members[account.householdId ?? ""] ?? [], id: \.userId) { Text($0.displayName).tag(Optional($0.userId)) }
                    } label: {
                        Text(.txFieldPersonalCharge)
                    }
                    .disabled(keepsCharge)
                } else {
                    ShareField(householdID: $draft.householdID)
                }
            }
        } footer: {
            if draft.personalChargeUserID != nil {
                Text(keepsCharge ? .txPersonalChargeAdminOnly : .txPersonalChargeHint)
            } else if keepsCharge {
                Text(.txPersonalChargeRecorderOnly)
            }
        }
        .listRowBackground(Color.card)
        .onChange(of: treeID) {
            // a Member of another Household owes nothing here
            if directory.account(draft.accountID)?.householdId != changed?.householdId { draft.personalChargeUserID = nil }
            // a category belongs to one tree
            if directory.category(draft.categoryID)?.householdID != treeID {
                draft.categoryID = nil
                draft.isCategoryPicked = false
            }
        }
    }

    @ViewBuilder private var transferRows: some View {
        let from = directory.account(draft.accountID)
        let to = directory.account(draft.toAccountID)
        Section {
            AccountPicker(title: .entryFrom, selection: $draft.accountID, accounts: directory.usableAccounts)
            AccountPicker(title: .entryTo, selection: $draft.toAccountID, accounts: directory.usableAccounts.filter { $0.id != draft.accountID })
            if let from, let to, from.currency != to.currency {
                LabeledContent {
                    HStack {
                        TextField(text: $draft.received, prompt: Text(verbatim: "0")) { Text(.entryReceived) }.accessibilityLabel(Text(.entryReceived)).keyboardType(.decimalPad)
                            .multilineTextAlignment(.trailing)
                        Text(to.currency).foregroundStyle(.secondaryInk)
                    }
                } label: {
                    Text(.entryReceived)
                }
            }
            DayPicker(title: .entryDate, day: $draft.date)
        }
        .listRowBackground(Color.card)
    }

    private func suggest() async {
        let words = draft.description.trimmingCharacters(in: .whitespaces)
        guard draft.kind != .transfer, let account = draft.accountID, !draft.isCategoryPicked else { return }
        guard words.count >= 3 else {
            draft.categoryID = nil
            return
        }
        try? await Task.sleep(for: .milliseconds(400))
        guard !Task.isCancelled else { return }
        let amount = draft.kind == .income ? "1" : "-1"
        let household = treeID
        await suggestion.open(connection.client, key: suggestionKey) {
            try await $0.suggestCategory(query: .init(description: words, accountId: account, amount: amount, householdId: household)).ok.body.json
        }
        guard !Task.isCancelled, !draft.isCategoryPicked else { return }
        draft.categoryID = (isSuggestionCurrent ? suggestion.value : nil)?.suggestion.flatMap { directory.category($0.categoryId) }.flatMap {
            $0.isIncome == (draft.kind == .income) ? $0.id : nil
        }
    }

    /// What would be sent; nil while something is missing.
    private var content: Entry.Content? {
        guard let accountID = draft.accountID, let typed = Money(typed: draft.amount, currency: currency), typed.minor > 0 else { return nil }
        let account = directory.account(accountID)
        guard account != nil || isOnOthersAccount else { return nil }
        func text(_ value: String) -> String? {
            let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? nil : trimmed
        }
        if draft.kind == .transfer {
            guard let account, let to = directory.account(draft.toAccountID), to.id != account.id else { return nil }
            var rate: String?
            if to.currency != account.currency {
                guard let received = Money(typed: draft.received, currency: to.currency), received.minor > 0 else { return nil }
                rate = typed.rate(to: received)
            }
            return .transfer(
                .init(
                    fromAccountId: account.id, toAccountId: to.id, amount: typed, rate: rate, date: draft.date, description: text(draft.description), note: text(draft.note)))
        }
        var input = API.TransactionInput(
            accountId: accountID, amount: draft.kind == .expense ? typed.negated : typed, date: draft.date, description: text(draft.description),
            categoryId: draft.isCategoryPicked || isSuggestionCurrent ? draft.categoryID : nil,
            note: text(draft.note))
        if let changed, isOnOthersAccount {
            input.shared = changed.shared
            input.householdId = changed.householdId
        } else if account?.householdId == nil {
            input.shared = draft.householdID != nil
            input.householdId = draft.householdID
        }
        if let changed {
            input.tags = changed.tags
        }
        if account?.householdId != nil {
            // unsaid, the server keeps what it has; empty, it takes the mark away
            input.personalChargeUserId = draft.personalChargeUserID ?? (changed?.personalChargeUserId == nil ? nil : "")
        }
        return .transaction(input)
    }

    private func save() async throws {
        guard let content else { return }
        switch subject {
        case .new:
            if case .refused(let refusal) = try await session.outbox.submit(content, on: connection) { throw Failure.refused(refusal) }
            connection.changed()
        case .waiting(let entry):
            isSaving = true
            defer { isSaving = false }
            do { try session.outbox.replace(entry.id, with: content) } catch is Outbox.AlreadySent {
                throw Failure.refused(APIRefusal(status: 409, code: "already_sent"))
            }
            await session.outbox.sendForAWhile(on: connection)
            connection.changed()
            if let refusal = session.outbox.entries(of: connection).first(where: { $0.id == entry.id })?.refusal { throw Failure.refused(refusal) }
        case .change(let transaction, _):
            guard case .transaction(let input) = content else { return }
            let line = try await connection.write { try await $0.updateTransaction(path: .init(transactionId: transaction.id), body: .json(input)).ok.body.json }
            Task { await runs.offerSimilar(to: line, before: transaction.categoryId, on: connection) }
        }
    }
}

struct AccountPicker: View {
    let title: LocalizedStringResource
    @Binding var selection: String?
    let accounts: [API.Account]

    var body: some View {
        Picker(selection: $selection) {
            if selection == nil { Text(.actionChoose).tag(String?.none) }
            ForEach(accounts, id: \.id) { Text($0.name).tag(Optional($0.id)) }
        } label: {
            Text(title)
        }
    }
}

struct DayPicker: View {
    let title: LocalizedStringResource
    @Binding var day: Day
    var upTo: Day?

    var body: some View {
        let date = Binding {
            day.localNoon
        } set: {
            day = Day($0, in: .current)
        }
        if let upTo {
            DatePicker(selection: date, in: ...upTo.localNoon, displayedComponents: .date) { Text(title) }
        } else {
            DatePicker(selection: date, displayedComponents: .date) { Text(title) }
        }
    }
}

extension Day {
    /// Noon where the device is: the day a date picker shows.
    var localNoon: Date { Calendar(identifier: .gregorian).date(from: DateComponents(year: year, month: month, day: day, hour: 12)) ?? noon }
}

/// Shares with the one Household there is, or with one of several.
struct ShareField: View {
    @Binding var householdID: String?
    @Environment(Directory.self) private var directory

    var body: some View {
        let choices = directory.homes + directory.trips.filter { !$0.archived }
        if let only = choices.first, choices.count == 1 {
            Toggle(
                isOn: Binding {
                    householdID == only.id
                } set: {
                    householdID = $0 ? only.id : nil
                }
            ) { Text(.entryShareWith(household: only.name)) }
        } else if !choices.isEmpty {
            Picker(selection: $householdID) {
                Text(.entryNotShared).tag(String?.none)
                ForEach(choices, id: \.id) { Text($0.name).tag(Optional($0.id)) }
            } label: {
                Text(.entryShare)
            }
        }
    }
}

extension Directory {
    /// The Accounts a Transaction can be typed on.
    var usableAccounts: [API.Account] { accounts.filter { !$0.archived && !$0.isInvestment } }
    /// The one proposed first: the last used, else the first.
    var defaultAccountID: String? {
        let last = UserDefaults.standard.string(forKey: "lastAccount")
        return usableAccounts.first { $0.id == last }?.id ?? usableAccounts.first { $0.ownerUserId != nil && !$0.hidden }?.id ?? usableAccounts.first?.id
    }
}

extension API.Transaction {
    /// The same Transaction as something to send: an update replaces all of it.
    var input: API.TransactionInput {
        .init(
            accountId: accountId, amount: amount, date: date, description: description, householdId: householdId, shared: shared, personalChargeUserId: personalChargeUserId,
            categoryId: categoryId, note: note, tags: tags)
    }
}
