import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

struct TransactionsView: View {
    /// Set when another screen opens the list on something: an Account, a category.
    let start: TransactionFilter?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var filter: TransactionFilter
    @State private var search = ""
    @State private var feed = TransactionFeed()
    @State private var pending = Loader<[API.PendingLine]>()
    @State private var isFiltering = false
    @State private var isSelecting = false
    @State private var selected: Set<String> = []
    /// The server takes no more in one go.
    private static let mostSelected = 500

    init(filter: TransactionFilter? = nil) {
        start = filter
        _filter = State(initialValue: filter ?? TransactionFilter())
    }

    private struct LoadID: Hashable {
        let filter: TransactionFilter
        let revision: Int
    }

    var body: some View {
        List(selection: $selected) {
            OfflineBanner()
            if start == nil {
                BareSection { FilterChips(filter: $filter) }
                if filter.isEmpty, !isSelecting {
                    WaitingEntries()
                    PendingLines(lines: pending.value ?? [])
                }
            }
            ForEach(feed.days) { day in
                Section {
                    ForEach(day.transactions, id: \.id) { transaction in
                        if isSelecting {
                            // a Transfer has no category and is not shared
                            TransactionRow(transaction: transaction).selectionDisabled(
                                transaction.transferId != nil || selected.count >= Self.mostSelected && !selected.contains(transaction.id))
                        } else {
                            TransactionActions(transaction: transaction)
                        }
                    }
                } header: {
                    GroupTitle(title: day.id.title(today: directory.today), amount: day.total)
                }
                .listRowBackground(Color.card)
            }
            if feed.hasMore {
                Group {
                    if feed.failure == nil {
                        ProgressView().task(id: feed.days.last?.transactions.last?.id) { await feed.loadMore(connection.client) }
                    } else {
                        Button {
                            Task { await feed.loadMore(connection.client) }
                        } label: {
                            Text(.errorRetry).frame(minHeight: 44)
                        }
                    }
                }
                .frame(maxWidth: .infinity)
                .listRowBackground(Color.clear)
            }
        }
        .appListStyle()
        .environment(\.editMode, .constant(isSelecting ? .active : .inactive))
        .overlay { emptyState }
        .modifier(SelectionBar(lines: isSelecting ? feed.transactions.filter { selected.contains($0.id) } : [], isSelecting: isSelecting) { stopSelecting() })
        // other lines are shown: the ticks no longer mean what they did
        .onChange(of: filter) { selected = [] }
        // read again, the list may be shorter: what is ticked is what is there
        .onChange(of: feed.transactions.map(\.id)) { _, ids in selected.formIntersection(ids) }
        .environment(\.isStale, feed.isStale)
        .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: Text(.txSearchPrompt))
        .task(id: search) {
            // the server is asked once the typing stops
            if !search.isEmpty { try? await Task.sleep(for: .milliseconds(350)) }
            if !Task.isCancelled { filter.search = search }
        }
        .task(id: LoadID(filter: filter, revision: connection.revision)) { await feed.load(filter, connection.client) }
        .task(id: connection.revision) { await loadExtras() }
        .sheet(isPresented: $isFiltering) { FiltersSheet(filter: $filter, today: directory.today).environment(directory) }
        .refreshable {
            await directory.load()
            await feed.load(filter, connection.client)
            await loadExtras()
        }
        .navigationTitle(isSelecting ? Text(selected.count >= Self.mostSelected ? .txSelectFull : .txSelectTitle(count: selected.count)) : Text(.tabTransactions))
        .navigationBarTitleDisplayMode(start == nil && !isSelecting ? .large : .inline)
        .toolbar {
            if isSelecting {
                ToolbarItem(placement: .topBarLeading) {
                    let all = Set(feed.transactions.filter { $0.transferId == nil }.prefix(Self.mostSelected).map(\.id))
                    Button {
                        selected = selected == all ? [] : all
                    } label: {
                        Text(selected == all ? .actionSelectNone : .actionSelectAll)
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(role: .confirm) {
                        stopSelecting()
                    } label: {
                        Label {
                            Text(.actionDone)
                        } icon: {
                            Image(systemName: "checkmark")
                        }
                    }
                }
            } else if start == nil {
                ToolbarItem(placement: .topBarLeading) { filterButton }
                ToolbarItem(placement: .topBarLeading) { selectButton }
                RootToolbar { AddTransactionButton() }
            } else {
                ToolbarItem(placement: .topBarTrailing) { selectButton }
                ToolbarItem(placement: .topBarTrailing) { filterButton }
            }
        }
    }

    private var selectButton: some View {
        Button {
            withAnimation { isSelecting = true }
        } label: {
            Label {
                Text(.actionSelect)
            } icon: {
                Image(systemName: "checklist")
            }
        }
        .disabled(feed.days.isEmpty)
    }

    private func stopSelecting() {
        withAnimation {
            isSelecting = false
            selected = []
        }
    }

    private var filterButton: some View {
        Button {
            isFiltering = true
        } label: {
            Label {
                Text(.filtersTitle)
            } icon: {
                Image(systemName: filter.hasMore ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease")
            }
        }
        .accessibilityValue(filter.hasMore ? Text(.filtersActive) : Text(verbatim: ""))
    }

    private func loadExtras() async {
        guard start == nil else { return }
        let homes = directory.homes.map(\.id)
        await pending.load(connection.client) { client in
            var lines = try await client.listPending().ok.body.json
            for id in homes { lines += try await client.listPending(query: .init(householdId: id)).ok.body.json }
            return lines
        }
    }

    @ViewBuilder private var emptyState: some View {
        if let failure = feed.failure, !feed.isLoaded {
            FailureState(failure: failure) { await feed.load(filter, connection.client) }
        } else if !feed.isLoaded {
            // over the list, not in it: rows that leave would leave it scrolled, its title folded
            List { SkeletonRows() }.appListStyle().scrollDisabled(true).allowsHitTesting(false).padding(.top, start == nil ? 60 : 0)
        } else if feed.isLoaded, feed.days.isEmpty {
            if filter.isEmpty || filter == start {
                if connection.offlineSince == nil {
                    MessageState(look: Look("arrow.left.arrow.right", .green), title: .txNoneTitle, message: .txNoneMessage).allowsHitTesting(false)
                }
            } else {
                MessageState(
                    look: Look("magnifyingglass", .slate), title: filter.search.isEmpty ? .txNoResultFiltered : .txNoResult(query: filter.search), message: .txNoResultHint,
                    background: .clear
                ) {
                    Button {
                        search = ""
                        filter = start ?? TransactionFilter()
                    } label: {
                        Text(.txClearFilters).mainAction()
                    }
                    .buttonStyle(.main)
                }
            }
        }
    }
}

/// What can be done with the lines that are ticked, all at once.
private struct SelectionBar: ViewModifier {
    let lines: [API.Transaction]
    let isSelecting: Bool
    let done: () -> Void
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Runs.self) private var runs
    @Environment(\.tabBarPlacement) private var tabs
    @State private var picksCategory = false
    /// Chosen in the picker, filed once it is closed.
    @State private var category: String?
    @State private var asksToReplace = false

    /// Those whose category the User set.
    private var ownChoices: Int { lines.count { $0.categoryId != nil && $0.categorySource == .user } }

    func body(content: Content) -> some View {
        content
            // at the top or on the side, the tabs leave room for the bar of the selection
            .toolbar(isSelecting && tabs == .bottomBar ? .hidden : .automatic, for: .tabBar)
            .toolbar {
                if isSelecting {
                    ToolbarItem(placement: .bottomBar) {
                        Button {
                            // one chosen before and not confirmed is forgotten
                            category = nil
                            picksCategory = true
                        } label: {
                            Text(.swipeCategory)
                        }
                        .disabled(lines.isEmpty || runs.submitter.isBusy)
                        .confirmationDialog(Text(.txSelectReplaceUser(count: ownChoices)), isPresented: $asksToReplace, titleVisibility: .visible) {
                            Button {
                                file(replacesOwn: true)
                            } label: {
                                Text(.txSelectReplaceMine)
                            }
                            Button {
                                file(replacesOwn: false)
                            } label: {
                                Text(.txSelectKeepMine)
                            }
                        }
                    }
                    ToolbarSpacer(.flexible, placement: .bottomBar)
                    ToolbarItem(placement: .bottomBar) { shareMenu.disabled(lines.isEmpty || runs.submitter.isBusy) }
                }
            }
            .sheet(isPresented: $picksCategory, onDismiss: afterPicking) {
                let trees = Set(lines.map(\.householdId))
                CategoryPicker(treeID: trees.first ?? nil, isIncome: lines.allSatisfy { !$0.amount.isNegative }, hasBothKinds: true, hasAllTrees: trees.count > 1) { category = $0 }
                    .environment(directory)
            }
    }

    private var shareMenu: some View {
        Menu {
            ForEach(directory.homes + directory.trips.filter { !$0.archived }, id: \.id) { household in
                Button {
                    start(.init(mode: .share, transactionIds: lines.map(\.id), shareWithHouseholdId: household.id), .sharing(with: household.name))
                } label: {
                    Text(.txSelectShareWith(household: household.name))
                }
            }
            Button {
                start(.init(mode: .share, transactionIds: lines.map(\.id)), .sharing(with: nil))
            } label: {
                Text(.txSelectPrivate)
            }
        } label: {
            Text(.swipeShare)
        }
    }

    private func afterPicking() {
        guard category != nil else { return }
        if ownChoices > 0 { asksToReplace = true } else { file(replacesOwn: false) }
    }

    private func file(replacesOwn: Bool) {
        guard let category else { return }
        self.category = nil
        start(.init(mode: .lines, transactionIds: lines.map(\.id), categoryId: category, replaceAutomatic: true, replaceUser: replacesOwn), .categories)
    }

    private func start(_ input: API.CategorisationRunInput, _ kind: Runs.Kind) {
        Task { if await runs.start(input, kind, on: connection) { done() } }
    }
}

/// The filters used every day, one tap away.
private struct FilterChips: View {
    @Binding var filter: TransactionFilter

    var body: some View {
        ScrollView(.horizontal) {
            GlassEffectContainer {
                HStack(spacing: 8) {
                    chip(.txAll, isOn: !filter.isUncategorised && !filter.isShared && filter.kind == nil) { _ in }
                    chip(.txFilterUncategorised, isOn: filter.isUncategorised) { $0.isUncategorised = true }
                    chip(.txSharedOnes, isOn: filter.isShared) { $0.isShared = true }
                    chip(.txIncome, isOn: filter.kind == .income) { $0.kind = .income }
                    chip(.txSpending, isOn: filter.kind == .spending) { $0.kind = .spending }
                }
            }
        }
        .scrollIndicators(.hidden)
        .scrollClipDisabled()
        // they slide up to the margin of the list, never under what the system puts beside it (iPhone Duo)
        .clipShape(Rectangle().inset(by: -16))
    }

    private func chip(_ title: LocalizedStringResource, isOn: Bool, _ set: @escaping (inout TransactionFilter) -> Void) -> some View {
        Button {
            filter.isUncategorised = false
            filter.isShared = false
            filter.kind = nil
            set(&filter)
        } label: {
            Text(title)
                .font(.subheadline.weight(.medium))
                .foregroundStyle(isOn ? AnyShapeStyle(.onAccent) : AnyShapeStyle(.ink))
                .padding(.horizontal, 14)
                .frame(minHeight: 36)
                .background(isOn ? AnyShapeStyle(.accent) : AnyShapeStyle(.card), in: .capsule)
                .frame(minHeight: 44)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isOn ? .isSelected : [])
    }
}

/// What was typed without network and is not on the server yet.
private struct WaitingEntries: View {
    @Environment(Router.self) private var router
    @Environment(Session.self) private var session
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var submitter = Submitter()

    var body: some View {
        let entries = session.outbox.entries(of: connection)
        let elsewhere = session.outbox.entriesElsewhere(than: connection)
        if let first = elsewhere.first {
            Section {
                Reflow {
                    Row(title: Text(.txWaitingElsewhere(count: elsewhere.count, address: first.server.name)), subtitle: Text(.txWaitingElsewhereHint)) {
                        SolidTile("tray.full", .hueOrangeSolid)
                    } trailing: {
                        EmptyView()
                    }
                    Button {
                        bring()
                    } label: {
                        Text(.txWaitingBring)
                    }
                    .buttonStyle(.borderless)
                }
            }
            .listRowBackground(Color.card)
            .disabled(submitter.isBusy)
            .failureAlert(submitter)
        }
        if !entries.isEmpty {
            Section {
                ForEach(entries) { entry in
                    Button {
                        router.sheet = .waiting(entry)
                    } label: {
                        EntryRow(entry: entry)
                    }.foregroundStyle(.primary)
                }
            } header: {
                GroupTitle(title: String(localized: .txWaiting))
            }
            .listRowBackground(Color.card)
        }
    }

    private func bring() {
        Task {
            await submitter.run {
                try session.outbox.bring(to: connection)
                await session.outbox.send(on: connection)
                connection.changed()
            }
        }
    }

    private struct EntryRow: View {
        let entry: Entry
        @Environment(Directory.self) private var directory

        var body: some View {
            let subtitle = entry.refusal.map { Text(Failure.refused($0).message).foregroundStyle(.danger) } ?? Text(.txWaitingHint)
            switch entry.content {
            case .transaction(let input):
                Row(title: Text(input.description ?? ""), subtitle: subtitle) {
                    IconTile(directory.category(input.categoryId)?.look ?? .noCategory)
                } trailing: {
                    AmountText(movement: input.amount)
                }
            case .transfer(let input):
                Row(title: Text(input.description ?? String(localized: .txTransfer)), subtitle: subtitle) {
                    IconTile(.transfer)
                } trailing: {
                    AmountText(input.amount)
                }
            }
        }
    }
}

/// Purchases a bank announced and has not posted: they count nowhere yet.
private struct PendingLines: View {
    let lines: [API.PendingLine]
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router

    var body: some View {
        if !lines.isEmpty {
            Section {
                ForEach(lines, id: \.id) { line in
                    let category = directory.category(line.categoryId)
                    Button {
                        router.sheet = .pending(line)
                    } label: {
                        Row(
                            category?.look ?? .noCategory, line.description,
                            [line.date.brief(today: directory.today), directory.account(line.accountId)?.name].compactMap(\.self).joined(separator: " · "), movement: line.amount
                        )
                        .opacity(0.7)
                    }
                    .foregroundStyle(.primary)
                }
            } header: {
                GroupTitle(title: String(localized: .txPendingTitle))
            }
            .listRowBackground(Color.card)
        }
    }
}

/// A row with what can be done on it without opening it: a swipe, or a long press.
private struct TransactionActions: View {
    let transaction: API.Transaction
    @Environment(\.isStale) private var isStale
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Runs.self) private var runs
    @State private var submitter = Submitter()
    @State private var picksCategory = false
    @State private var asksToDelete = false

    /// Nil when it cannot be shared: a Transfer, a joint Account, or no Household.
    private var shareWith: API.Household? {
        guard transaction.transferId == nil, directory.account(transaction.accountId)?.ownerUserId != nil else { return nil }
        return directory.household(transaction.householdId) ?? directory.household
    }

    var body: some View {
        RouteLink(.transaction(id: transaction.id), hasChevron: false) { TransactionRow(transaction: transaction) }
            // the rows of the filter before, until those asked for arrive
            .opacity(isStale ? 0.4 : 1)
            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                if let household = shareWith {
                    Button {
                        share(household)
                    } label: {
                        Label {
                            Text(transaction.shared ? .swipeUnshare : .swipeShare)
                        } icon: {
                            Image(systemName: "person.2")
                        }
                    }.tint(.accent)
                }
                if transaction.transferId == nil {
                    Button {
                        picksCategory = true
                    } label: {
                        Label {
                            Text(.swipeCategory)
                        } icon: {
                            Image(systemName: "tag")
                        }
                    }.tint(.hueBlueSolid)
                }
            }
            .swipeActions(edge: .leading) {
                if transaction.isCategorisedAutomatically {
                    Button {
                        save(transaction.input)
                    } label: {
                        Label {
                            Text(.actionConfirm)
                        } icon: {
                            Image(systemName: "checkmark")
                        }
                    }.tint(.accent)
                }
            }
            .contextMenu {
                if transaction.transferId == nil {
                    Button {
                        picksCategory = true
                    } label: {
                        Label {
                            Text(.swipeCategory)
                        } icon: {
                            Image(systemName: "tag")
                        }
                    }
                }
                if let household = shareWith {
                    Button {
                        share(household)
                    } label: {
                        Label {
                            Text(transaction.shared ? .swipeUnshare : .entryShareWith(household: household.name))
                        } icon: {
                            Image(systemName: "person.2")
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
            }
            .confirmationDialog(Text(.detailDeleteQuestion), isPresented: $asksToDelete, titleVisibility: .visible) {
                Button(role: .destructive) {
                    delete()
                } label: {
                    Text(.actionDelete)
                }
            } message: {
                if transaction.transferId != nil { Text(.detailDeleteTransfer) } else if transaction.shared { Text(.detailDeleteShared) }
            }
            .sheet(isPresented: $picksCategory) {
                CategoryPicker(treeID: transaction.householdId, isIncome: !transaction.amount.isNegative, hasBothKinds: true, selected: transaction.categoryId, canRemove: transaction.categoryId != nil) { id in
                    var input = transaction.input
                    input.categoryId = id
                    save(input)
                }
                .environment(directory)
            }
            .failureAlert(submitter)
    }

    private func share(_ household: API.Household) { save(transaction.shared(with: transaction.shared ? nil : household.id)) }

    private func save(_ input: API.TransactionInput) {
        Task {
            await submitter.run {
                let line = try await connection.write { [transaction] in try await $0.updateTransaction(path: .init(transactionId: transaction.id), body: .json(input)).ok.body.json
                }
                Task { await runs.offerSimilar(to: line, before: transaction.categoryId, on: connection) }
            }
        }
    }

    private func delete() {
        Task { await submitter.run { _ = try await connection.write { [transaction] in try await $0.deleteTransaction(path: .init(transactionId: transaction.id)).noContent } } }
    }
}

extension EnvironmentValues {
    @Entry fileprivate var isStale = false
}
