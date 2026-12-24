import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// One Recurring charge: what it costs, its Due items, and what can be changed.
struct ChargeView: View {
    let chargeID: String
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @Environment(Router.self) private var router
    @State private var loader = Loader<[API.DueItem]>()
    @State private var submitter = Submitter()
    @State private var isEditing = false
    @State private var isSplitting = false
    @State private var showsHistory = false
    @State private var asksToDelete = false

    var body: some View {
        let today = directory.today
        AppList(loader, key: today) { [chargeID] client in
            try await client.listDueItems(query: .init(from: today.adding(months: -3), to: today.adding(months: 6), chargeId: chargeID)).ok.body.json
        } content: { items in
            if let charge = directory.charge(chargeID) {
                BareSection { header(charge) }
                if let change = charge.priceChange { priceChange(change) }
                facts(charge)
                Section {
                    if items.isEmpty { Text(.chargeNone).foregroundStyle(.secondaryInk) }
                    ForEach(items.sorted { $0.date < $1.date }.filter { $0.state != .upcoming } + items.filter { $0.state == .upcoming }.prefix(3), id: \.self) { item in
                        DueActions(item: item, alwaysShowsMenu: true) {
                            Row(title: Text(item.date.title(today: today)), subtitle: item.stateTitle.map { Text($0) }) {
                                EmptyView()
                            } trailing: {
                                AmountText(movement: item.amount)
                            }
                        }
                    }
                } header: {
                    SectionTitle(.chargeUpcoming)
                }
                .listRowBackground(Color.card)
                if let past = charge.amounts, past.count > 1 { AmountsOverTime(amounts: past) }
            }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.chargeFormTitle)
        .toolbar { ToolbarItem(placement: .topBarTrailing) { if let charge = directory.charge(chargeID) { menu(charge) } } }
        .confirmationDialog(Text(.chargeDeleteQuestion), isPresented: $asksToDelete, titleVisibility: .visible) {
            Button(role: .destructive) {
                Task {
                    let isDeleted = await submitter.run {
                        _ = try await connection.write { [chargeID] in try await $0.deleteRecurringCharge(path: .init(chargeId: chargeID)).noContent }
                    }
                    if isDeleted { router.close(.charge(id: chargeID)) }
                }
            } label: {
                Text(.actionDelete)
            }
        } message: {
            Text(.chargeDeleteMessage)
        }
        .sheet(isPresented: $isEditing) { if let charge = directory.charge(chargeID) { ChargeForm(.change(charge), today: today).environment(directory) } }
        .sheet(isPresented: $showsHistory) {
            HistoryView { [chargeID] in try await $0.getRecurringChargeHistory(path: .init(chargeId: chargeID)).ok.body.json }.environment(directory)
        }
        .sheet(isPresented: $isSplitting) {
            if let charge = directory.charge(chargeID), let household = directory.household(charge.householdId) {
                ChargeSplit(charge: charge, household: household).environment(directory)
            }
        }
    }

    private func header(_ charge: API.RecurringCharge) -> some View {
        VStack(spacing: 4) {
            IconTile(directory.category(charge.categoryId)?.look ?? .noCategory, size: 64).padding(.bottom, 8)
            AmountText(movement: charge.currentAmount).font(.largeTitle.bold())
            Text(charge.name).font(.headline)
            Text(charge.schedule.summary).font(.subheadline).foregroundStyle(.secondaryInk)
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .combine)
    }

    private func priceChange(_ change: API.PriceChange) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(.chargePriceNow(amount: amounts(change.amount), date: change.since.short)).font(.subheadline.weight(.semibold))
                    Text(.chargePriceYear(amount: amounts(change.yearly, sign: .always))).font(.footnote)
                }
                Reflow(spacing: 10) {
                    PillButton(title: .chargePriceTake, isMain: true) { run { [chargeID] in _ = try await $0.acceptPriceChange(path: .init(chargeId: chargeID)).ok } }
                    PillButton(title: .chargePriceKeep, isMain: false) { run { [chargeID] in _ = try await $0.ignorePriceChange(path: .init(chargeId: chargeID)).noContent } }
                }
            }
            .foregroundStyle(.onSoftTint)
            .padding(.vertical, 6)
            .listRowBackground(Color.softTint)
        }
    }

    private func facts(_ charge: API.RecurringCharge) -> some View {
        Section {
            LabeledContent {
                Text(directory.category(charge.categoryId)?.fullName ?? String(localized: .txNoCategory))
            } label: {
                Text(.entryCategory)
            }
            LabeledContent {
                Text(directory.account(charge.accountId)?.name ?? String(localized: .chargeFormAnyAccount))
            } label: {
                Text(.entryAccount)
            }
            if charge.setAside == true, let monthly = charge.monthlySetAside {
                LabeledContent {
                    AmountText(monthly.magnitude)
                } label: {
                    Text(.chargeFormSetAside)
                }
            }
            if charge.shared, directory.household(charge.householdId) != nil {
                Button {
                    isSplitting = true
                } label: {
                    FieldRow(title: .detailSplit, value: directory.household(charge.householdId)?.name ?? "")
                }.foregroundStyle(.primary)
            }
        }
        .listRowBackground(Color.card)
    }

    private func menu(_ charge: API.RecurringCharge) -> some View {
        Menu {
            Button {
                isEditing = true
            } label: {
                Label {
                    Text(.actionEdit)
                } icon: {
                    Image(systemName: "pencil")
                }
            }
            Button {
                var input = charge.input
                input.archived = !charge.archived
                run { [chargeID, input] in _ = try await $0.updateRecurringCharge(path: .init(chargeId: chargeID), body: .json(input)).ok }
            } label: {
                Label {
                    Text(charge.archived ? .chargeUnarchive : .chargeArchive)
                } icon: {
                    Image(systemName: "archivebox")
                }
            }
            Button {
                showsHistory = true
            } label: {
                Label {
                    Text(.detailHistory)
                } icon: {
                    Image(systemName: "clock.arrow.circlepath")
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

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}

/// What a Recurring charge cost, and what is planned, the latest first.
private struct AmountsOverTime: View {
    let amounts: [API.ChargeAmount]

    var body: some View {
        Section {
            ForEach(Array(amounts.reversed()), id: \.self) { step in
                LabeledContent {
                    AmountText(movement: step.amount)
                } label: {
                    Text(step.from.map { .chargeAmountFrom(date: $0.formatted(.dateTime.day().month(.abbreviated).year())) } ?? .chargeAmountFirst)
                }
            }
        } header: {
            SectionTitle(.chargeAmounts)
        }
        .listRowBackground(Color.card)
    }
}

/// The split of one Recurring charge, read before it is changed.
private struct ChargeSplit: View {
    let charge: API.RecurringCharge
    let household: API.Household
    @Environment(Connection.self) private var connection
    @State private var loader = Loader<API.SplitOverride>()

    var body: some View {
        Group {
            if let value = loader.value {
                SplitSheet(household: household, rule: value.rule, amount: charge.currentAmount.magnitude) { rule, _ in
                    try await connection.write { [charge] client in
                        if let rule {
                            _ = try await client.setChargeSplitRule(path: .init(chargeId: charge.id), body: .json(rule)).ok
                        } else {
                            _ = try await client.clearChargeSplitRule(path: .init(chargeId: charge.id)).noContent
                        }
                    }
                }
            } else if let failure = loader.failure {
                FailureState(failure: failure) { await load() }
            } else {
                ProgressView()
            }
        }
        .task { await load() }
    }

    private func load() async {
        await loader.load(connection.client) { [charge] in try await $0.getChargeSplitRule(path: .init(chargeId: charge.id)).ok.body.json }
    }
}

extension API.RecurringCharge {
    var input: API.RecurringChargeInput {
        .init(
            name: name, amount: amount, amountVaries: amountVaries, setAside: setAside, accountId: accountId, householdId: householdId, shared: shared,
            categoryId: categoryId, schedule: schedule, provisionFrom: provisionFrom, graceDays: graceDays, archived: archived)
    }
}

extension API.DueItem {
    var stateTitle: LocalizedStringResource? {
        switch state {
        case .matched: .dueStatePaid
        case .skipped: .dueStateSkipped
        case .overdue: .dueStateLate
        case .due: .dueStateDue
        case .upcoming: nil
        }
    }
}

/// A Due item that can be marked as paid or skipped: from a menu, a swipe or a long press.
struct DueActions<Content: View>: View {
    let item: API.DueItem
    /// Everywhere on the page of the charge; elsewhere only where something is to be settled.
    var alwaysShowsMenu = false
    @ViewBuilder let content: Content
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var submitter = Submitter()
    @State private var isMatching = false

    var body: some View {
        HStack {
            content
            if alwaysShowsMenu || item.state == .due || item.state == .overdue {
                MoreMenu(subject: "\(item.chargeName), \(item.date.formatted(.dateTime.day().month(.wide)))") { buttons }
            }
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: false) { buttons }
        .contextMenu { buttons }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .sheet(isPresented: $isMatching) { MatchView(item: item).environment(directory) }
    }

    @ViewBuilder private var buttons: some View {
        let path = (item.chargeId, item.date)
        switch item.state {
        case .matched: button(.dueUnlink, "link.badge.plus", .hueBlueSolid) { _ = try await $0.unmatchDueItem(path: .init(chargeId: path.0, date: path.1)).ok }
        case .skipped: button(.dueUnskip, "arrow.uturn.backward", .hueBlueSolid) { _ = try await $0.unskipDueItem(path: .init(chargeId: path.0, date: path.1)).ok }
        case .upcoming, .due, .overdue:
            Button {
                isMatching = true
            } label: {
                Label {
                    Text(.duePay)
                } icon: {
                    Image(systemName: "checkmark")
                }
            }.tint(.accent)
            button(.dueSkip, "forward.end", .hueOrangeSolid) { _ = try await $0.skipDueItem(path: .init(chargeId: path.0, date: path.1)).ok }
        }
    }

    private func button(_ title: LocalizedStringResource, _ symbol: String, _ color: Color, call: @escaping (Client) async throws -> Void) -> some View {
        Button {
            Task { await submitter.run { try await connection.write(call) } }
        } label: {
            Label {
                Text(title)
            } icon: {
                Image(systemName: symbol)
            }
        }.tint(color)
    }
}

nonisolated extension API.Transaction {
    /// Same owner, currency and direction as the charge, and not a Transfer.
    fileprivate func canSettle(_ item: API.DueItem, of charge: API.RecurringCharge?) -> Bool {
        guard amount.currency == item.amount.currency, amount.isNegative == item.amount.isNegative, transferId == nil else { return false }
        guard let charge else { return true }
        return charge.shared ? shared && householdId == charge.householdId : !shared && ownerUserId == charge.ownerUserId
    }
}

/// Chooses the Transaction that settled a Due item.
private struct MatchView: View {
    struct Content: Sendable {
        let suggestions: [API.MatchSuggestion]
        /// The other lines around that day that could settle it.
        let recent: [API.Transaction]
    }

    let item: API.DueItem
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var isAdding = false

    var body: some View {
        NavigationStack {
            let charge = directory.charge(item.chargeId)
            AppList(loader) { [item] client in
                async let suggested = client.listDueItemSuggestions(path: .init(chargeId: item.chargeId, date: item.date)).ok.body.json
                async let around = client.listTransactions(
                    query: .init(
                        householdId: charge?.shared == true ? charge?.householdId : nil, owner: charge.map { $0.shared ? .shared : .me },
                        sign: item.amount.isNegative ? .out : ._in,
                        from: item.date.adding(days: -14), to: item.graceEnd.adding(days: 14), limit: 200)
                ).ok.body.json
                let suggestions = try await suggested
                let known = Set(suggestions.map(\.transaction.id))
                return try await Content(suggestions: suggestions, recent: around.transactions.filter { !known.contains($0.id) && $0.canSettle(item, of: charge) })
            } content: { content in
                let found = content.suggestions
                Section { DueRow(item: item, subtitle: item.date.title(today: directory.today)) }.listRowBackground(Color.card)
                Section {
                    if found.isEmpty { Text(.dueMatchNone).foregroundStyle(.secondaryInk) }
                    ForEach(found, id: \.transaction.id) { match in
                        Button {
                            pay(with: match.transaction.id)
                        } label: {
                            TransactionRow(transaction: match.transaction, subtitle: .date)
                        }.foregroundStyle(.primary)
                    }
                    Button {
                        isAdding = true
                    } label: {
                        Label {
                            Text(.dueMatchAdd)
                        } icon: {
                            Image(systemName: "plus")
                        }
                    }
                } header: {
                    GroupTitle(title: String(localized: .dueMatchTitle))
                } footer: {
                    Text(.dueMatchHint)
                }
                .listRowBackground(Color.card)
                if !content.recent.isEmpty {
                    Section {
                        ForEach(content.recent, id: \.id) { transaction in
                            Button {
                                pay(with: transaction.id)
                            } label: {
                                TransactionRow(transaction: transaction, subtitle: .date)
                            }.foregroundStyle(.primary)
                        }
                    } header: {
                        GroupTitle(title: String(localized: .dueRecent))
                    }
                    .listRowBackground(Color.card)
                }
            }
            .screenTitle("\(item.chargeName)")
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .sheet(isPresented: $isAdding) { TransactionForm(.new(prefilled), directory).environment(directory) }
    }

    /// What the Due item says, to be corrected before saving.
    private var prefilled: TransactionDraft {
        let charge = directory.charge(item.chargeId)
        var draft = TransactionDraft(today: min(item.date, directory.today), accountID: charge?.accountId ?? directory.defaultAccountID)
        draft.kind = item.amount.isNegative ? .expense : .income
        draft.amount = item.amount.magnitude.fieldText()
        draft.description = item.chargeName
        draft.categoryID = charge?.categoryId
        draft.isCategoryPicked = charge?.categoryId != nil
        draft.householdID = charge?.shared == true ? charge?.householdId : nil
        return draft
    }

    private func pay(with transaction: String) {
        Task {
            let isSaved = await submitter.run {
                _ = try await connection.write { [item] in
                    try await $0.matchDueItem(path: .init(chargeId: item.chargeId, date: item.date), body: .json(.init(transactionId: transaction))).ok
                }
            }
            if isSaved { dismiss() }
        }
    }
}
