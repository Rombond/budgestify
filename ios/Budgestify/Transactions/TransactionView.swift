import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// One Transaction: what it is, and everything that can be corrected on it.
struct TransactionView: View {
    struct Content: Sendable {
        let transaction: API.Transaction
        let sharing: API.TransactionSharing?
        /// The Recurring charge whose Due item it settles.
        let chargeID: String?
        /// Only the User who recorded a line, or an admin, says who paid it.
        let isRecordedByMe: Bool
    }

    let transactionID: String
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(Runs.self) private var runs
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var sheet: Sheet?
    @State private var asksToDelete = false

    private enum Sheet: Identifiable {
        case category, edit, note, tags, link, history, split, rule
        var id: Self { self }
    }

    var body: some View {
        AppList(loader) { [transactionID, me = directory.me?.id] client in
            let transaction = try await client.getTransaction(path: .init(transactionId: transactionID)).ok.body.json
            let sharing = transaction.shared ? try await client.getTransactionSharing(path: .init(transactionId: transactionID)).ok.body.json : nil
            let due = try await client.listDueItems(query: .init(from: transaction.date.adding(days: -45), to: transaction.date.adding(days: 45))).ok.body.json
            let history = transaction.shared ? try await client.getTransactionHistory(path: .init(transactionId: transactionID)).ok.body.json : []
            return Content(
                transaction: transaction, sharing: sharing, chargeID: due.first { $0.transactionId == transactionID }?.chargeId,
                isRecordedByMe: history.contains { $0.action == .create && $0.entityType == .transaction && $0.actorId == me })
        } content: { content in
            let transaction = content.transaction
            BareSection { Header(transaction: transaction) }
            if transaction.isCategorisedAutomatically, let category = directory.category(transaction.categoryId) {
                Section { AutomaticCategory(category: category, confirm: { save(transaction.input) }, change: { sheet = .category }) }
            }
            facts(content)
            if transaction.transferId == nil { sharing(content) }
            extras(transaction)
            Section {
                Button(role: .destructive) {
                    asksToDelete = true
                } label: {
                    Text(.actionDelete).frame(maxWidth: .infinity)
                }
                .tint(.danger)
                .confirmationDialog(Text(.detailDeleteQuestion), isPresented: $asksToDelete, titleVisibility: .visible) {
                    Button(role: .destructive) {
                        delete()
                    } label: {
                        Text(.actionDelete)
                    }
                    Button(role: .cancel) {
                    } label: {
                        Text(.actionCancel)
                    }
                } message: {
                    if transaction.transferId != nil { Text(.detailDeleteTransfer) } else if transaction.shared { Text(.detailDeleteShared) }
                }
                .listRowBackground(Color.card)
            }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.entryTitle)
        .toolbar { ToolbarItem(placement: .topBarTrailing) { if let transaction = loader.value?.transaction { menu(transaction) } } }
        .sheet(item: $sheet) { sheet in
            if let content = loader.value { sheetView(sheet, content).environment(directory) }
        }
    }

    // MARK: Rows

    @ViewBuilder private func facts(_ content: Content) -> some View {
        let transaction = content.transaction
        let account = directory.account(transaction.accountId)
        Section {
            if transaction.transferId == nil, let account {
                AccountPicker(
                    title: .entryAccount,
                    selection: Binding {
                        transaction.accountId
                    } set: { id in
                        guard let id, id != transaction.accountId else { return }
                        var input = transaction.input
                        input.accountId = id
                        save(input)
                    }, accounts: directory.usableAccounts.filter { $0.currency == transaction.amount.currency && $0.householdId == account.householdId })
            } else {
                LabeledContent {
                    Text(account?.name ?? String(localized: .txOtherMemberAccount))
                } label: {
                    Text(.entryAccount)
                }
            }
            if transaction.transferId == nil {
                // a Shared line is filed by any Member, whoever's Account it is on
                Button {
                    sheet = .category
                } label: {
                    FieldRow(title: .entryCategory, value: directory.category(transaction.categoryId)?.fullName ?? String(localized: .txNoCategory))
                }
                .foregroundStyle(.primary)
            } else {
                LabeledContent {
                    Text(.txTransfer)
                } label: {
                    Text(.entryCategory)
                }
            }
            if let member = transaction.personalChargeUserId {
                LabeledContent {
                    Text(directory.name(of: member) ?? String(localized: .splitFormer))
                } label: {
                    Text(.txFieldPersonalCharge)
                }
            }
            if let charge = directory.charge(content.chargeID) {
                RouteLink(.charge(id: charge.id)) { FieldRow(title: .detailCharge, value: charge.name, hasChevron: false) }
            }
        }
        .listRowBackground(Color.card)
    }

    @ViewBuilder private func sharing(_ content: Content) -> some View {
        let transaction = content.transaction
        let isJoint = directory.account(transaction.accountId)?.householdId != nil
        Section {
            // on the personal Account of someone else, only they choose with whom it is shared
            if directory.account(transaction.accountId)?.ownerUserId != nil {
                ShareField(
                    householdID: Binding {
                        transaction.shared ? transaction.householdId : nil
                    } set: {
                        share(transaction, with: $0)
                    })
            }
            if let household = directory.household(transaction.householdId), transaction.hasSplit(isJoint: isJoint, in: household) {
                Button {
                    sheet = .split
                } label: {
                    let count = (directory.members[household.id] ?? []).count
                    FieldRow(title: .detailSplit, value: String(localized: content.sharing?.splitRule?.title(among: count) ?? .detailSplitDefault))
                }
                .foregroundStyle(.primary)
            }
        }
        .listRowBackground(Color.card)
    }

    @ViewBuilder private func extras(_ transaction: API.Transaction) -> some View {
        let tags = transaction.tags.map { "#\($0)" }.joined(separator: " ")
        Section {
            // the server changes neither on a Transfer
            if transaction.transferId == nil {
                Button {
                    sheet = .tags
                } label: {
                    FieldRow(title: .detailTags, value: tags, hasChevron: false, placeholder: .actionAdd)
                }
                Button {
                    sheet = .note
                } label: {
                    FieldRow(title: .detailNote, value: transaction.note, hasChevron: false, placeholder: .actionAdd)
                }
            } else {
                if !tags.isEmpty { FieldRow(title: .detailTags, value: tags, hasChevron: false) }
                if !transaction.note.isEmpty { FieldRow(title: .detailNote, value: transaction.note, hasChevron: false) }
            }
        }
        .foregroundStyle(.primary)
        .listRowBackground(Color.card)
        Section {
            if let text = transaction.bankDescription, !text.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    Text(.detailBankText)
                    Text(text).font(.footnote).foregroundStyle(.secondaryInk).textSelection(.enabled)
                }
                .accessibilityElement(children: .combine)
            }
            Button {
                sheet = .history
            } label: {
                FieldRow(title: .detailHistory, value: "")
            }.foregroundStyle(.primary)
        }
        .listRowBackground(Color.card)
    }

    private func menu(_ transaction: API.Transaction) -> some View {
        Menu {
            if transaction.transferId == nil {
                Button {
                    sheet = .edit
                } label: {
                    Label {
                        Text(.actionEdit)
                    } icon: {
                        Image(systemName: "pencil")
                    }
                }
                Button {
                    sheet = .rule
                } label: {
                    Label {
                        Text(.ruleMakeOne)
                    } icon: {
                        Image(systemName: "wand.and.sparkles")
                    }
                }
                Button {
                    sheet = .link
                } label: {
                    Label {
                        Text(.detailLinkTransfer)
                    } icon: {
                        Image(systemName: "arrow.left.arrow.right")
                    }
                }
            } else {
                Button {
                    change { try await $0.unlinkTransfer(path: .init(transactionId: transaction.id)).noContent }
                } label: {
                    Label {
                        Text(.detailUnlinkTransfer)
                    } icon: {
                        Image(systemName: "arrow.left.arrow.right")
                    }
                }
            }
            Button(role: .destructive) {
                asksToDelete = true
            } label: {
                Label {
                    Text(.actionDelete)
                } icon: {
                    Image(systemName: "trash")
                }
            }
        } label: {
            Label {
                Text(.actionMore)
            } icon: {
                Image(systemName: "ellipsis")
            }
        }
    }

    @ViewBuilder private func sheetView(_ sheet: Sheet, _ content: Content) -> some View {
        let transaction = content.transaction
        switch sheet {
        case .category:
            CategoryPicker(treeID: transaction.householdId, isIncome: !transaction.amount.isNegative, hasBothKinds: true, selected: transaction.categoryId, canRemove: transaction.categoryId != nil) { id in
                var input = transaction.input
                input.categoryId = id
                save(input)
            }
        case .edit: TransactionForm(.change(transaction, isRecordedByMe: !transaction.shared || content.isRecordedByMe), directory)
        case .rule: RuleForm(like: transaction)
        case .note:
            TextSheet(title: .detailNote, text: transaction.note) { text in
                var input = transaction.input
                input.note = text
                try await update(input)
            }
        case .tags:
            TextSheet(title: .detailTags, text: transaction.tags.joined(separator: ", "), hint: .detailTagsHint) { text in
                var input = transaction.input
                input.tags = text.split(whereSeparator: { $0 == "," || $0 == "#" }).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                try await update(input)
            }
        case .link: LinkTransferView(transaction: transaction)
        case .history: HistoryView { try await $0.getTransactionHistory(path: .init(transactionId: transaction.id)).ok.body.json }
        case .split:
            if let household = directory.household(transaction.householdId) {
                SplitSheet(
                    household: household, rule: content.sharing?.splitRule, amount: transaction.amount.magnitude, paidBy: content.sharing?.paidByMemberId, takesAmounts: true,
                    canSetPayer: household.kind == .trip && directory.account(transaction.accountId)?.householdId != nil
                        && (content.isRecordedByMe || directory.isAdmin(of: household.id))
                ) { rule, payer in
                    _ = try await connection.write {
                        try await $0.setTransactionSharing(path: .init(transactionId: transaction.id), body: .json(.init(splitRule: rule, paidByMemberId: payer))).ok
                    }
                }
            }
        }
    }

    // MARK: Changes

    private func update(_ input: API.TransactionInput) async throws {
        let before = loader.value?.transaction.categoryId
        let line = try await connection.write { [transactionID] in try await $0.updateTransaction(path: .init(transactionId: transactionID), body: .json(input)).ok.body.json }
        Task { await runs.offerSimilar(to: line, before: before, on: connection) }
    }

    private func save(_ input: API.TransactionInput) {
        Task { await submitter.run { try await update(input) } }
    }

    private func share(_ transaction: API.Transaction, with household: String?) {
        save(transaction.shared(with: household))
    }

    private func change(_ call: @escaping (Client) async throws -> some Sendable) {
        Task { await submitter.run { _ = try await connection.write(call) } }
    }

    private func delete() {
        Task {
            let isDeleted = await submitter.run {
                _ = try await connection.write { [transactionID] in try await $0.deleteTransaction(path: .init(transactionId: transactionID)).noContent }
            }
            if isDeleted { router.close(.transaction(id: transactionID)) }
        }
    }
}

extension API.Transaction {
    /// Shared with a Household or not. A category belongs to one Household's set.
    func shared(with household: String?) -> API.TransactionInput {
        var input = input
        input.shared = household != nil
        input.householdId = household
        // unshared, or shared in the same Household, the line keeps its set of categories
        if let household, household != householdId { input.categoryId = nil }
        input.personalChargeUserId = nil
        return input
    }
}

/// A title and the value it has, as a row that opens something.
struct FieldRow: View {
    let title: LocalizedStringResource
    let value: String
    var hasChevron = true
    var placeholder: LocalizedStringResource?

    var body: some View {
        HStack(spacing: 8) {
            ViewThatFits(in: .horizontal) {
                HStack {
                    Text(title)
                    Spacer(minLength: 12)
                    end
                }.lineLimit(1)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                    end
                }.frame(maxWidth: .infinity, alignment: .leading)
            }
            if hasChevron { Chevron() }
        }
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder private var end: some View {
        if value.isEmpty, let placeholder { Text(placeholder).foregroundStyle(.accent) } else { Text(value).foregroundStyle(.secondaryInk) }
    }
}

private struct Header: View {
    let transaction: API.Transaction
    @Environment(Directory.self) private var directory

    var body: some View {
        VStack(spacing: 4) {
            IconTile(transaction.transferId != nil ? .transfer : directory.category(transaction.categoryId)?.look ?? .noCategory, size: 64).padding(.bottom, 8)
            AmountText(movement: transaction.amount).font(.largeTitle.bold())
            Text(transaction.title).font(.headline)
            Text(capitalizedFirst(transaction.date.formatted(.dateTime.weekday(.wide).day().month(.wide).year()))).font(.subheadline).foregroundStyle(.secondaryInk)
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .combine)
    }
}

/// Asks whether the category chosen by the app is the right one.
private struct AutomaticCategory: View {
    let category: CategoryInfo
    let confirm: () -> Void
    let change: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label {
                Text(.detailAuto(category: category.fullName)).font(.subheadline.weight(.semibold))
            } icon: {
                Image(systemName: "sparkles")
            }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) { buttons }
                VStack(spacing: 10) { buttons }
            }
        }
        .foregroundStyle(.onSoftTint)
        .padding(.vertical, 6)
        .listRowBackground(Color.softTint)
    }

    @ViewBuilder private var buttons: some View {
        PillButton(title: .actionConfirm, isMain: true, action: confirm)
        PillButton(title: .actionChange, isMain: false, action: change)
    }
}

/// Two choices side by side in a card.
struct PillButton: View {
    let title: LocalizedStringResource
    let isMain: Bool
    /// In a white card, the second button is grey; in a green one, white.
    var isOnCard = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(isMain ? AnyShapeStyle(.onAccent) : isOnCard ? AnyShapeStyle(.ink) : AnyShapeStyle(.onSoftTint))
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(isMain ? AnyShapeStyle(.accent) : isOnCard ? AnyShapeStyle(.appBackground) : AnyShapeStyle(.card), in: .capsule)
        }
        .buttonStyle(.plain)
    }
}

/// Changes one text: a note, the tags.
struct TextSheet: View {
    let title: LocalizedStringResource
    @State var text: String
    var hint: LocalizedStringResource?
    let save: (String) async throws -> Void
    @FocusState private var isFocused: Bool

    init(title: LocalizedStringResource, text: String, hint: LocalizedStringResource? = nil, save: @escaping (String) async throws -> Void) {
        self.title = title
        _text = State(initialValue: text)
        self.hint = hint
        self.save = save
    }

    var body: some View {
        FormSheet(title, canSave: true, typed: [text]) {
            try await save(text.trimmingCharacters(in: .whitespacesAndNewlines))
        } content: {
            Section {
                TextField(text: $text, axis: .vertical) { Text(title) }.accessibilityLabel(Text(title)).lineLimit(3...).focused($isFocused).listRowBackground(Color.card)
            } footer: {
                if let hint { Text(hint) }
            }
        }
        .presentationDetents([.medium, .large])
        .onAppear { isFocused = true }
    }
}

/// The lines of the other Accounts that look like the other side of a Transfer.
private struct LinkTransferView: View {
    let transaction: API.Transaction
    @Environment(Connection.self) private var connection
    @Environment(\.dismiss) private var dismiss
    @State private var loader = Loader<[API.Transaction]>()
    @State private var submitter = Submitter()

    var body: some View {
        NavigationStack {
            AppList(loader) { [transaction] in
                try await $0.listTransferCandidates(path: .init(transactionId: transaction.id)).ok.body.json
            } content: { candidates in
                Section {
                    if candidates.isEmpty { Text(.txLinkNone).foregroundStyle(.secondaryInk) }
                    ForEach(candidates, id: \.id) { candidate in
                        Button {
                            link(candidate.id)
                        } label: {
                            TransactionRow(transaction: candidate, subtitle: .date)
                        }.foregroundStyle(.primary)
                    }
                } header: {
                    GroupTitle(title: String(localized: .txLinkTitle))
                }
                .listRowBackground(Color.card)
                Section {
                    Button {
                        link(nil)
                    } label: {
                        Text(.linkElsewhere)
                    }.listRowBackground(Color.card)
                } footer: {
                    Text(.txLinkElsewhereHint)
                }
            }
            .screenTitle(.detailLinkTransfer)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
    }

    private func link(_ other: String?) {
        Task {
            let isLinked = await submitter.run {
                _ = try await connection.write { [transaction] in
                    try await $0.linkTransfer(path: .init(transactionId: transaction.id), body: .json(.init(otherTransactionId: other))).noContent
                }
            }
            if isLinked { dismiss() }
        }
    }
}

extension API.Transaction {
    /// Whether how it is divided changes anything: not a Transfer or a Personal charge, nor a line of a home's joint Account.
    fileprivate func hasSplit(isJoint: Bool, in household: API.Household) -> Bool {
        shared && transferId == nil && personalChargeUserId == nil && (!isJoint || household.kind == .trip)
    }
}
