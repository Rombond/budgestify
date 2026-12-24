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
    @State private var toCategorise = Loader<Int>()

    init(filter: TransactionFilter? = nil) {
        start = filter
        _filter = State(initialValue: filter ?? TransactionFilter())
    }

    private struct LoadID: Hashable {
        let filter: TransactionFilter
        let revision: Int
    }

    var body: some View {
        List {
            OfflineBanner()
            if start == nil {
                BareSection { FilterChips(filter: $filter, uncategorised: toCategorise.value ?? 0) }
                if filter.isEmpty {
                    WaitingEntries()
                    PendingLines(lines: pending.value ?? [])
                }
            }
            // before the rows, not after: rows put above would leave the list scrolled
            if !feed.isLoaded, feed.failure == nil { SkeletonRows() }
            ForEach(feed.days) { day in
                Section {
                    ForEach(day.transactions, id: \.id) { transaction in
                        RouteLink(.transaction(id: transaction.id), hasChevron: false) { TransactionRow(transaction: transaction) }
                    }
                } header: {
                    GroupTitle(title: day.id.title(today: directory.today), amount: day.total)
                }
                .listRowBackground(Color.card)
            }
            if feed.hasMore {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
                    .task(id: feed.days.last?.transactions.last?.id) { await feed.loadMore(connection.client) }
            }
        }
        .appListStyle()
        .overlay { emptyState }
        .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: Text(.txSearchPrompt))
        .task(id: search) {
            // the server is asked once the typing stops
            if !search.isEmpty { try? await Task.sleep(for: .milliseconds(350)) }
            if !Task.isCancelled { filter.search = search }
        }
        .task(id: LoadID(filter: filter, revision: connection.revision)) { await feed.load(filter, connection.client) }
        .task(id: connection.revision) { await loadExtras() }
        .refreshable {
            await directory.load()
            await feed.load(filter, connection.client)
            await loadExtras()
        }
        .navigationTitle(Text(.tabTransactions))
        .navigationBarTitleDisplayMode(start == nil ? .large : .inline)
        .toolbar {
            if start == nil { RootToolbar { AddTransactionButton() } }
        }
    }

    private func loadExtras() async {
        guard start == nil else { return }
        await toCategorise.load(connection.client) { try await $0.listCategorySuggestions(query: .init(countOnly: true)).ok.body.json.uncategorised }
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
        } else if feed.isLoaded, feed.days.isEmpty {
            if filter.isEmpty || filter == start {
                if connection.offlineSince == nil {
                    MessageState(look: Look("arrow.left.arrow.right", .green), title: .txNoneTitle, message: .txNoneMessage).allowsHitTesting(false)
                }
            } else {
                MessageState(
                    look: Look("magnifyingglass", .slate), title: filter.search.isEmpty ? .txNoResultFiltered : .txNoResult(query: filter.search), message: .txNoResultHint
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

/// The filters used every day, one tap away.
private struct FilterChips: View {
    @Binding var filter: TransactionFilter
    let uncategorised: Int

    var body: some View {
        ScrollView(.horizontal) {
            GlassEffectContainer {
                HStack(spacing: 8) {
                    chip(.txAll, isOn: !filter.isUncategorised && !filter.isShared && filter.kind == nil) { _ in }
                    if uncategorised > 0 || filter.isUncategorised {
                        chip(.txUncategorisedCount(count: String(uncategorised)), isOn: filter.isUncategorised) { $0.isUncategorised = true }
                    }
                    chip(.txSharedOnes, isOn: filter.isShared) { $0.isShared = true }
                    chip(.txIncome, isOn: filter.kind == .income) { $0.kind = .income }
                    chip(.txSpending, isOn: filter.kind == .spending) { $0.kind = .spending }
                }
            }
        }
        .scrollIndicators(.hidden)
        .scrollClipDisabled()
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
    @Environment(Session.self) private var session
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory

    var body: some View {
        let entries = session.outbox.entries(of: connection)
        if !entries.isEmpty {
            Section {
                ForEach(entries) { entry in EntryRow(entry: entry) }
            } header: {
                GroupTitle(title: String(localized: .txWaiting))
            }
            .listRowBackground(Color.card)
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

    var body: some View {
        if !lines.isEmpty {
            Section {
                ForEach(lines, id: \.id) { line in
                    let category = directory.category(line.categoryId)
                    Row(
                        category?.look ?? .noCategory, line.description,
                        [line.date.brief(today: directory.today), directory.account(line.accountId)?.name].compactMap(\.self).joined(separator: " · "), movement: line.amount
                    )
                    .opacity(0.7)
                }
            } header: {
                GroupTitle(title: String(localized: .txPendingTitle))
            }
            .listRowBackground(Color.card)
        }
    }
}
