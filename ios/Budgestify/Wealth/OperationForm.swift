import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What an Operation holds, by kind. The server computes what a buy or a sale comes to.
private struct OperationFields {
    let isTrade: Bool
    let hasSecurity: Bool
    let hasQuantity: Bool
    let hasAmount: Bool

    init(_ kind: API.OperationKind) {
        isTrade = kind == .buy || kind == .sell
        hasSecurity = isTrade || kind == .dividend || kind == .split
        hasQuantity = isTrade || kind == .split
        hasAmount = !hasQuantity
    }
}

/// Records an Operation on an investment Account, or changes one.
struct OperationForm: View {
    let account: API.Account
    var operation: API.Operation?
    let today: Day
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var kind = API.OperationKind.buy
    @State private var date: Day
    @State private var security: API.Security?
    @State private var quantity = ""
    @State private var price = ""
    @State private var amount = ""
    @State private var fees = ""
    @State private var picksSecurity = false
    @State private var asksToDelete = false
    @State private var submitter = Submitter()
    /// More would be sold than was held.
    @State private var isOversold = false
    /// The bank gives the holdings: they are neither bought nor sold by hand.
    @State private var source = Loader<Bool>()

    init(account: API.Account, operation: API.Operation? = nil, security: API.Security? = nil, today: Day) {
        self.account = account
        self.operation = operation
        self.today = today
        _date = State(initialValue: operation?.date ?? today)
        _security = State(initialValue: operation?.security ?? security)
        guard let operation else { return }
        _kind = State(initialValue: operation.kind)
        _quantity = State(initialValue: operation.quantity?.typedDecimal ?? "")
        _price = State(initialValue: operation.price?.typedDecimal ?? "")
        if OperationFields(operation.kind).hasAmount { _amount = State(initialValue: operation.amount.magnitude.fieldText()) }
        if !operation.fees.isZero { _fees = State(initialValue: operation.fees.fieldText()) }
    }

    private var fields: OperationFields { OperationFields(kind) }
    /// Interest or fees that were tied to a security elsewhere stay so.
    private var tied: API.Security? { kind == operation?.kind && (kind == .interest || kind == .fee) ? operation?.security : nil }
    private var currency: String { (fields.hasSecurity ? security : tied)?.currency ?? account.currency }

    var body: some View {
        let isFed = source.value ?? false
        FormSheet(.investOperation, canSave: input != nil, typed: [quantity, price, amount, fees], save: save) {
            Section {
                Picker(selection: $kind) {
                    ForEach(API.OperationKind.allCases.filter { !isFed || !OperationFields($0).hasQuantity || $0 == operation?.kind }, id: \.self) { Text($0.title).tag($0) }
                } label: {
                    Text(.investFieldKind)
                }
                DayPicker(title: .investFieldDate, day: $date, upTo: today)
                if fields.hasSecurity {
                    Button {
                        picksSecurity = true
                    } label: {
                        FieldRow(title: .investFieldSecurity, value: security?.symbol ?? String(localized: .actionChoose))
                    }
                    .foregroundStyle(.primary)
                }
                if let tied {
                    LabeledContent {
                        Text(tied.symbol)
                    } label: {
                        Text(.investFieldSecurity)
                    }
                }
            } footer: {
                if isFed { Text(.investSourceNote) }
            }
            .listRowBackground(Color.card)
            Section {
                if fields.hasQuantity { field(kind == .split ? .investRatio : .investFieldQuantity, $quantity) }
                if fields.isTrade {
                    field(.investFieldPrice, $price)
                    field(.investFieldFees, $fees)
                }
                if fields.hasAmount { field(.investFieldAmount, $amount) }
            } footer: {
                if kind == .split { Text(.investRatioHint) } else { Text(.investFieldCurrency(currency: currency)) }
            }
            .listRowBackground(Color.card)
            if operation != nil {
                Section {
                    Button(role: .destructive) {
                        asksToDelete = true
                    } label: {
                        Text(.actionDelete).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .confirmationDialog(Text(.investOpConfirmDelete), isPresented: $asksToDelete, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            delete()
                        } label: {
                            Text(.actionDelete)
                        }
                    }
                }
                .listRowBackground(Color.card)
            }
        }
        .failureAlert(submitter)
        .alert(Text(.investErrorOversell), isPresented: $isOversold) {}
        .sheet(isPresented: $picksSecurity) { SecurityPicker(currency: account.currency) { security = $0 } }
        .task {
            await source.load(connection.client) { [id = account.id] in
                try await $0.getAccountPortfolio(path: .init(accountId: id)).ok.body.json.positionsSource == .connector
            }
            if source.value == true, operation == nil, fields.hasQuantity { kind = .dividend }
        }
    }

    private func field(_ title: LocalizedStringResource, _ text: Binding<String>) -> some View {
        LabeledContent {
            TextField(text: text, prompt: Text(verbatim: "0")) { Text(title) }.accessibilityLabel(Text(title)).keyboardType(.decimalPad).multilineTextAlignment(.trailing)
        } label: {
            Text(title)
        }
    }

    /// What would be sent; nil while something is missing.
    private var input: API.OperationInput? {
        var input = API.OperationInput(kind: kind, date: date)
        input.securityId = tied?.id
        if fields.hasSecurity {
            guard let security else { return nil }
            input.securityId = security.id
        }
        if fields.hasQuantity {
            guard let quantity = quantity.apiDecimal else { return nil }
            input.quantity = quantity
        }
        if fields.isTrade {
            guard let price = price.apiDecimal else { return nil }
            input.price = price
            if !fees.trimmingCharacters(in: .whitespaces).isEmpty {
                guard let fees = Money(typed: fees, currency: currency), !fees.isNegative else { return nil }
                input.fees = fees
            }
        }
        if fields.hasAmount {
            guard let amount = Money(typed: amount, currency: currency), amount.minor > 0 else { return nil }
            input.amount = amount
        }
        return input
    }

    private func save() async throws {
        guard let input else { return }
        try await explaining {
            _ = try await connection.write { [account, operation] client in
                if let operation {
                    _ = try await client.updateOperation(path: .init(accountId: account.id, operationId: operation.id), body: .json(input)).ok
                } else {
                    _ = try await client.createOperation(path: .init(accountId: account.id), body: .json(input)).created
                }
            }
        }
    }

    private func delete() {
        guard let operation else { return }
        Task {
            let isDeleted = await submitter.run {
                try await explaining {
                    _ = try await connection.write { [account] in try await $0.deleteOperation(path: .init(accountId: account.id, operationId: operation.id)).noContent }
                }
            }
            if isDeleted { dismiss() }
        }
    }

    /// A conflict has its own words here.
    private func explaining(_ call: () async throws -> Void) async throws {
        do { try await Failure.unwrapping { try await call() } } catch Failure.refused(let refusal) where refusal.code == "conflict" {
            isOversold = true
            throw CancellationError()
        }
    }
}

/// Finds a security in the server's catalogue, or adds it.
private struct SecurityPicker: View {
    let currency: String
    let pick: (API.Security) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var search = ""
    @State private var words = ""
    @State private var loader = Loader<[API.Security]>()

    var body: some View {
        NavigationStack {
            AppList(loader, key: words) { [words] in
                try await $0.listSecurities(query: .init(q: words.isEmpty ? nil : words)).ok.body.json
            } header: {
                Section {
                    NavigationLink {
                        SecurityForm(symbol: words, currency: currency) { choose($0) }
                    } label: {
                        Label {
                            Text(.investSecurityNew)
                        } icon: {
                            Image(systemName: "plus")
                        }
                    }
                    .foregroundStyle(.accent)
                }
                .listRowBackground(Color.card)
            } content: { found in
                Section {
                    if found.isEmpty { Text(.investSecurityNoMatch).foregroundStyle(.secondaryInk) }
                    ForEach(found, id: \.id) { security in
                        Button {
                            choose(security)
                        } label: {
                            Row(title: Text(security.symbol), subtitle: Text(security.name)) {
                                SymbolBadge(security: security)
                            } trailing: {
                                Text(security.currency).foregroundStyle(.secondaryInk)
                            }
                        }
                        .foregroundStyle(.primary)
                    }
                }
                .listRowBackground(Color.card)
            }
            .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: Text(.investSecuritySearch))
            .task(id: search) {
                // the server is asked once the typing stops
                if !search.isEmpty { try? await Task.sleep(for: .milliseconds(350)) }
                if !Task.isCancelled { words = search.trimmingCharacters(in: .whitespaces) }
            }
            .screenTitle(.investFieldSecurity)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
    }

    private func choose(_ security: API.Security) {
        pick(security)
        dismiss()
    }
}

/// Adds a security to the catalogue every User of the server shares.
private struct SecurityForm: View {
    let created: (API.Security) -> Void
    @Environment(Connection.self) private var connection
    @State private var symbol: String
    @State private var name = ""
    @State private var currency: String
    @State private var kind = API.SecurityKind.stock
    @State private var submitter = Submitter()
    @State private var exists = false

    init(symbol: String, currency: String, created: @escaping (API.Security) -> Void) {
        self.created = created
        _symbol = State(initialValue: symbol)
        _currency = State(initialValue: currency)
    }

    var body: some View {
        let symbol = symbol.trimmingCharacters(in: .whitespaces).uppercased()
        let name = name.trimmingCharacters(in: .whitespaces)
        List {
            Section {
                TextField(text: $symbol) { Text(.investSecuritySymbol) }.accessibilityLabel(Text(.investSecuritySymbol)).textInputAutocapitalization(.characters)
                    .autocorrectionDisabled()
                TextField(text: $name) { Text(.investSecurityName) }.accessibilityLabel(Text(.investSecurityName))
                Picker(selection: $kind) {
                    ForEach(API.SecurityKind.allCases, id: \.self) { Text($0.title).tag($0) }
                } label: {
                    Text(.investSecurityKind)
                }
                CurrencyPicker(title: .investSecurityCurrency, currency: $currency)
            }
            .listRowBackground(Color.card)
        }
        .appListStyle()
        .screenTitle(.investSecurityNew)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                SaveButton(isBusy: submitter.isBusy) { save(symbol, name) }
                    .disabled(symbol.isEmpty || name.isEmpty || submitter.isBusy)
            }
        }
        .failureAlert(submitter)
        .alert(Text(.investErrorSecurityExists), isPresented: $exists) {}
    }

    private func save(_ symbol: String, _ name: String) {
        Task {
            var new: API.Security?
            await submitter.run { [currency, kind] in
                new = try await connection.client.createSecurity(body: .json(.init(symbol: symbol, name: name, currency: currency, kind: kind))).created.body.json
            }
            if case .refused(let refusal) = submitter.failure, refusal.code == "conflict" {
                submitter.failure = nil
                exists = true
            }
            if let new { created(new) }
        }
    }
}

extension API.SecurityKind {
    var title: LocalizedStringResource {
        switch self {
        case .stock: .investSecurityKindStock
        case .etf: .investSecurityKindEtf
        case .fund: .investSecurityKindFund
        case .crypto: .investSecurityKindCrypto
        case .cash: .investSecurityKindCash
        }
    }
}

/// Every Operation of an investment Account, the last one first.
struct OperationsView: View {
    let accountID: String
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.Operation]>()

    var body: some View {
        AppList(loader) { [accountID] in
            try await $0.listOperations(path: .init(accountId: accountID)).ok.body.json.reversed()
        } content: { operations in
            OperationsSection(operations: operations, title: nil)
        }
        .overlay { if loader.value?.isEmpty == true { MessageState(look: Look("arrow.left.arrow.right", .green), title: .investNoOperations) } }
        .screenTitle(.holdingOperations)
        .toolbar { ToolbarItem(placement: .topBarTrailing) { AddOperationButton(accountID: accountID) } }
    }
}

/// Some Operations; one opens to be corrected, by whoever may. Those a bank reported can only be read.
struct OperationsSection: View {
    let operations: [API.Operation]
    var title: LocalizedStringResource? = .holdingOperations
    /// Opens the whole list, when there is more.
    var seeAll: (() -> Void)?
    @Environment(Directory.self) private var directory
    @State private var edited: Edited?

    private struct Edited: Identifiable {
        let operation: API.Operation
        let account: API.Account
        var id: String { operation.id }
    }

    var body: some View {
        if !operations.isEmpty {
            Section {
                ForEach(operations, id: \.id) { operation in
                    if operation.externalId == nil, let account = directory.account(operation.accountId), !account.archived {
                        Button {
                            edited = Edited(operation: operation, account: account)
                        } label: {
                            OperationRow(operation: operation)
                        }
                        .foregroundStyle(.primary)
                    } else {
                        OperationRow(operation: operation)
                    }
                }
            } header: {
                if let title { SectionTitle(title: title) { if let seeAll { SeeAll(action: seeAll) } } }
            }
            .listRowBackground(Color.card)
            .sheet(item: $edited) { OperationForm(account: $0.account, operation: $0.operation, today: directory.today(for: $0.account)).environment(directory) }
        }
    }
}

struct AddOperationButton: View {
    let accountID: String
    var security: API.Security?
    @Environment(Directory.self) private var directory
    @State private var isAdding = false

    var body: some View {
        if let account = directory.account(accountID), account.isInvestment, !account.archived {
            Button {
                isAdding = true
            } label: {
                Label {
                    Text(.investOpNew)
                } icon: {
                    Image(systemName: "plus")
                }
            }
            .sheet(isPresented: $isAdding) { OperationForm(account: account, security: security, today: directory.today(for: account)).environment(directory) }
        }
    }
}

private struct OperationRow: View {
    let operation: API.Operation

    var body: some View {
        let shares = operation.kind == .split ? nil : operation.quantity.map { String(localized: .holdingShares(count: $0.decimalText)) }
        let day = operation.date.formatted(.dateTime.day().month(.abbreviated).year())
        let isOut = [.sell, .withdrawal, .fee].contains(operation.kind)
        let title = [operation.kind.title, operation.security?.symbol].compactMap(\.self).joined(separator: " · ")
        Row(title: Text(title), subtitle: Text([day, shares].compactMap(\.self).joined(separator: " · "))) {
            SolidTile(operation.kind == .split ? "arrow.triangle.branch" : isOut ? "arrow.up.right" : "arrow.down.left", isOut ? .hueOrangeSolid : .hueGreenSolid)
        } trailing: {
            if operation.kind == .split { Text(verbatim: "× \(operation.quantity?.decimalText ?? "")") } else { AmountText(operation.amount.magnitude) }
        }
    }
}

extension API.OperationKind {
    /// The web app has a word for each kind.
    var title: String { Bundle.main.localizedString(forKey: "invest.op.kind.\(rawValue)", value: rawValue, table: nil) }
}

extension String {
    /// A quantity or a price as typed ("1 234,5"), as the API takes it: "1234.5". Nil unless it is above zero.
    var apiDecimal: String? {
        var text = filter { !$0.isWhitespace }
        if text.contains("."), text.contains(","), let last = text.last(where: { ".,".contains($0) }) {
            text.removeAll { $0 == (last == "," ? "." : ",") }
        }
        text.replace(",", with: ".")
        if text.hasPrefix(".") { text = "0" + text }
        if text.hasSuffix(".") { text.removeLast() }
        text = String(text.replacing(/^0+(?=[0-9])/, with: ""))
        guard text.wholeMatch(of: /(0|[1-9][0-9]{0,14})(\.[0-9]{1,12})?/) != nil, text.contains(where: { "123456789".contains($0) }) else { return nil }
        return text
    }

    /// The reverse, whole: every decimal is kept.
    var typedDecimal: String { replacing(".", with: Locale.autoupdatingCurrent.decimalSeparator ?? ".") }
}
