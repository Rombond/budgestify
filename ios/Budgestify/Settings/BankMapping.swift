import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// Where the transactions of each account of a bank go.
struct BankMapping: View {
    enum Choice: Hashable {
        case existing(String)
        case new, ignored
    }

    let bank: API.BankConnection
    /// Every connection of the User: an Account is fed by one of them only.
    let banks: [API.BankConnection]
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var choices: [String: Choice] = [:]
    @State private var names: [String: String] = [:]

    var body: some View {
        FormSheet(.bankMapTitle, canSave: bank.accounts.allSatisfy { choice($0) != nil }, save: save) {
            ForEach(bank.accounts, id: \.externalId) { source in
                Section {
                    Picker(
                        selection: Binding {
                            choice(source)
                        } set: {
                            choices[source.externalId] = $0
                        }
                    ) {
                        if choice(source) == nil { Text(.bankMapChoose).tag(Choice?.none) }
                        ForEach(accounts(for: source), id: \.id) { Text($0.name).tag(Optional(Choice.existing($0.id))) }
                        if source.currency != nil { Text(.bankMapNew).tag(Optional(Choice.new)) }
                        Text(.bankMapIgnore).tag(Optional(Choice.ignored))
                    } label: {
                        Text(source.title)
                    }
                    if choice(source) == .new {
                        TextField(
                            text: Binding {
                                names[source.externalId] ?? source.title
                            } set: {
                                names[source.externalId] = $0
                            }
                        ) { Text(.bankMapNewName) }
                    }
                } footer: {
                    if source.currency == nil {
                        Text(.bankMapNoCurrency)
                    } else if let shared = directory.account(source.sharedAccountId) {
                        Text(.bankMapSharedTwice(name: shared.name))
                    }
                }
                .listRowBackground(Color.card)
            }
            Section {
            } footer: {
                Text(.bankMapDescription)
            }
        }
    }

    /// What was picked, else what the server holds. An Account that is gone or no longer allowed is picked again.
    private func choice(_ source: API.BankConnectionAccount) -> Choice? {
        if let choice = choices[source.externalId] { return choice }
        if let id = source.accountId { return accounts(for: source).contains { $0.id == id } ? .existing(id) : nil }
        return source.ignored || source.currency == nil ? .ignored : nil
    }

    /// The Accounts the User may write to, in the same currency, that nothing else feeds.
    private func accounts(for source: API.BankConnectionAccount) -> [API.Account] {
        let fed = Set(banks.filter { $0.id != bank.id }.flatMap(\.accounts).compactMap(\.accountId))
        let taken = Set(
            choices.compactMap { id, choice -> String? in
                guard id != source.externalId, case .existing(let account) = choice else { return nil }
                return account
            })
        return directory.accounts.filter { !$0.archived && $0.currency == source.currency && directory.canEdit($0) && !fed.contains($0.id) && !taken.contains($0.id) }
    }

    private func save() async throws {
        let mappings = bank.accounts.map { source in
            var mapping = API.AccountMapping(externalId: source.externalId)
            switch choice(source) {
            case .existing(let id): mapping.accountId = id
            case .new:
                let name = names[source.externalId]?.trimmingCharacters(in: .whitespaces) ?? ""
                mapping.newAccount = .init(name: name.isEmpty ? source.title : name)
            case .ignored, nil: mapping.ignore = true
            }
            return mapping
        }
        try await connection.write { [bank] client in
            _ = try await client.mapConnectionAccounts(path: .init(connectionId: bank.id), body: .json(.init(mappings: mappings))).ok
            // the choice is kept whatever comes of it: the list of banks says when a sync failed
            if mappings.contains(where: { $0.ignore != true }) { _ = try? await client.syncConnection(path: .init(connectionId: bank.id)).ok }
        }
    }
}

extension API.BankConnectionAccount {
    /// As the server names a new Account after it.
    fileprivate var title: String { mask.map { "\(name) ··\($0)" } ?? name }
}
