import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Adds an Account kept by hand, or changes one.
struct AccountForm: View {
    let account: API.Account?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var name = ""
    @State private var type = API.AccountType.checking
    @State private var subtype: API.InvestmentSubtype?
    @State private var currency = "CAD"
    @State private var balance = ""
    @State private var householdID: String?
    @State private var isHidden = false
    @State private var isArchived = false
    @State private var submitter = Submitter()
    @State private var asksToDelete = false
    /// The server refused to delete it: something was recorded on it.
    @State private var isUsed = false
    @Environment(\.dismiss) private var dismiss

    private var isDebt: Bool { [.creditCard, .loan, .lineOfCredit].contains(type) }

    private var opening: Money? {
        guard let typed = Money(typed: balance.isEmpty ? "0" : balance, currency: currency) else { return nil }
        // a new debt is typed as what is owed
        return account == nil && isDebt ? typed.magnitude.negated : typed
    }

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(account == nil ? .accountFormNew : .accountFormEdit, canSave: !trimmed.isEmpty && opening != nil, typed: [name, balance], save: { try await save(trimmed) }) {
            Section {
                TextField(text: $name) { Text(.newHouseholdName) }.accessibilityLabel(Text(.newHouseholdName))
                Picker(selection: $type) {
                    ForEach(API.AccountType.allCases, id: \.self) { Text($0.title).tag($0) }
                } label: {
                    Text(.accountsFieldType)
                }
                if type == .investment {
                    Picker(selection: $subtype) {
                        Text(.accountsSubtypeNone).tag(API.InvestmentSubtype?.none)
                        ForEach(API.InvestmentSubtype.allCases, id: \.self) { Text($0.title).tag(Optional($0)) }
                    } label: {
                        Text(.accountsFieldSubtype)
                    }
                }
            }
            .listRowBackground(Color.card)
            Section {
                if account == nil { CurrencyPicker(title: .newHouseholdCurrency, currency: $currency) }
                let title: LocalizedStringResource = account != nil ? .accountFormOpening : isDebt ? .accountFormOwed : .accountFormOwned
                LabeledContent {
                    HStack {
                        TextField(text: $balance, prompt: Text(verbatim: "0")) { Text(title) }.accessibilityLabel(Text(title))
                            .keyboardType(account == nil ? .decimalPad : .numbersAndPunctuation).multilineTextAlignment(.trailing)
                        Text(currency).foregroundStyle(.secondaryInk)
                    }
                } label: {
                    Text(title)
                }
                let homes = directory.homes.filter { directory.isAdmin(of: $0.id) }
                if account == nil, !homes.isEmpty {
                    Picker(selection: $householdID) {
                        Text(.accountFormPersonal).tag(String?.none)
                        ForEach(homes, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                    } label: {
                        Text(.accountFormJoint)
                    }
                }
            } footer: {
                if account == nil { Text(.accountFormHint) }
            }
            .listRowBackground(Color.card)
            if account != nil {
                Section {
                    Toggle(isOn: $isHidden) { Text(.accountFormHidden) }
                    Toggle(isOn: $isArchived) { Text(.accountFormArchived) }
                }
                .listRowBackground(Color.card)
                Section {
                    Button(role: .destructive) {
                        asksToDelete = true
                    } label: {
                        Text(.accountsDelete).frame(maxWidth: .infinity)
                    }
                    .foregroundStyle(.danger)
                    .confirmationDialog(Text(.accountDeleteQuestion), isPresented: $asksToDelete, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            delete()
                        } label: {
                            Text(.accountsDeleteConfirm)
                        }
                    }
                }
                .listRowBackground(Color.card)
            }
        }
        .failureAlert(submitter)
        .alert(Text(.accountsDeleteUsed), isPresented: $isUsed) {}
        .onAppear {
            currency = account?.currency ?? directory.currency
            guard let account else { return }
            name = account.name
            type = account._type
            subtype = account.investmentSubtype
            balance = account.openingBalance.fieldText()
            householdID = account.householdId
            isHidden = account.hidden
            isArchived = account.archived
        }
    }

    private func delete() {
        guard let account else { return }
        Task {
            let isDeleted = await submitter.run {
                _ = try await connection.write { [id = account.id] in try await $0.deleteAccount(path: .init(accountId: id)).noContent }
            }
            if isDeleted {
                dismiss()
            } else if case .refused(let refusal) = submitter.failure, refusal.code == "conflict" {
                submitter.failure = nil
                isUsed = true
            }
        }
    }

    private func save(_ name: String) async throws {
        guard let opening else { return }
        var input = API.AccountInput(
            householdId: householdID, name: name, _type: type, investmentSubtype: type == .investment ? subtype : nil, currency: currency, openingBalance: opening)
        if let account {
            input.hidden = isHidden
            input.archived = isArchived
            input.color = account.color
            input.icon = account.icon
        }
        _ = try await connection.write { [account, input] client in
            if let account {
                _ = try await client.updateAccount(path: .init(accountId: account.id), body: .json(input)).ok
            } else {
                _ = try await client.createAccount(body: .json(input)).created
            }
        }
    }
}

extension API.AccountType {
    var title: String { Bundle.main.localizedString(forKey: "accounts.type.\(rawValue)", value: rawValue, table: nil) }
}

extension API.InvestmentSubtype {
    var title: String { Bundle.main.localizedString(forKey: "accounts.subtype.\(rawValue)", value: rawValue, table: nil) }
}

/// Types what can be contributed this year to one kind of registered Account.
struct RoomForm: View {
    let rooms: [API.RoomStatus]
    let year: Int
    @Environment(Connection.self) private var connection
    @State private var subtype: API.RoomSubtype
    @State private var limit = ""

    init(rooms: [API.RoomStatus], year: Int, subtype: API.RoomSubtype) {
        self.rooms = rooms
        self.year = year
        _subtype = State(initialValue: subtype)
    }

    var body: some View {
        let room = rooms.first { $0.subtype == subtype }
        let currency = room?.used.currency ?? "CAD"
        let typed = Money(typed: limit, currency: currency).flatMap { $0.isNegative ? nil : $0 }
        FormSheet(.roomFormTitle, canSave: typed != nil, typed: [limit == known(subtype) ? "" : limit]) {
            guard let typed else { return }
            _ = try await connection.write { [subtype, year] in try await $0.setContributionRoom(path: .init(subtype: subtype, year: year), body: .json(.init(limit: typed))).ok }
        } content: {
            BareSection { AmountField(text: $limit, currency: currency) }
            Section {
                Picker(selection: $subtype) {
                    ForEach(rooms, id: \.subtype) { Text($0.subtype.title).tag($0.subtype) }
                } label: {
                    Text(.accountsFieldType)
                }
                LabeledContent {
                    Text(verbatim: String(year))
                } label: {
                    Text(.roomYear)
                }
            } footer: {
                Text(.roomFormHint)
            }
            .listRowBackground(Color.card)
        }
        .presentationDetents([.medium, .large])
        .onChange(of: subtype, initial: true) { limit = known(subtype) }
    }

    private func known(_ subtype: API.RoomSubtype) -> String { rooms.first { $0.subtype == subtype }?.limit?.fieldText() ?? "" }
}
