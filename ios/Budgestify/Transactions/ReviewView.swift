import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The lines without a category, one Merchant after another.
struct ReviewView: View {
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.CategorySuggestionGroup]>()
    @State private var submitter = Submitter()
    /// The most lines a run takes by name.
    private static let mostLines = 500
    /// The Merchants put off or done since the screen opened.
    @State private var seen: Set<String> = []
    @State private var lastRun: String?
    /// The last run made a rule, which undoing does not remove.
    @State private var madeRule = false
    /// What the person should know once it is done.
    @State private var notice: LocalizedStringResource?
    @State private var showsIgnored = false
    @State private var showsRuns = false
    @State private var always = true
    @State private var picksCategory = false

    var body: some View {
        let groups = loader.value?.filter { !$0.ignored } ?? []
        let left = groups.filter { !seen.contains($0.key) }
        ScrollView {
            if let group = left.first {
                let done = seen.count
                VStack(spacing: 20) {
                    VStack(spacing: 6) {
                        UsageBar(ratio: Double(done + 1) / Double(max(done + left.count, 1)), color: .accent)
                        Text(.reviewProgress(index: String(done + 1), count: String(done + left.count))).font(.footnote).foregroundStyle(.secondaryInk)
                    }
                    MerchantCard(group: group)
                    if group.possibleTransfer {
                        Label {
                            Text(.reviewTransfer)
                        } icon: {
                            Image(systemName: "arrow.left.arrow.right")
                        }.foregroundStyle(.secondaryInk)
                    }
                    choices(group)
                }
                .padding(16)
                .frame(maxWidth: 560)
                .frame(maxWidth: .infinity)
                .disabled(submitter.isBusy)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(.appBackground)
        .overlay {
            if let failure = loader.failure, loader.value == nil {
                FailureState(failure: failure) { await load() }
            } else if loader.value == nil {
                ProgressView()
            } else if left.isEmpty {
                MessageState(look: Look("checkmark", .green), title: .reviewDone, message: .reviewDoneMessage)
            }
        }
        .task { await load() }
        .failureAlert(submitter)
        .sensoryFeedback(.success, trigger: seen.count)
        .screenTitle(.reviewTitle)
        .alert(
            notice.map { Text($0) } ?? Text(verbatim: ""),
            isPresented: Binding {
                notice != nil
            } set: {
                if !$0 { notice = nil }
            }
        ) {}
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Button {
                        showsRuns = true
                    } label: {
                        Label {
                            Text(.reviewRunsOpen)
                        } icon: {
                            Image(systemName: "clock.arrow.circlepath")
                        }
                    }
                    if let ignored, !ignored.isEmpty {
                        Button {
                            showsIgnored = true
                        } label: {
                            Label {
                                Text(.reviewIgnoredTitle)
                            } icon: {
                                Image(systemName: "eye.slash")
                            }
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
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    undo()
                } label: {
                    Label {
                        Text(.actionUndo)
                    } icon: {
                        Image(systemName: "arrow.uturn.backward")
                    }
                }.disabled(lastRun == nil || submitter.isBusy)
            }
        }
        .sheet(isPresented: $showsIgnored) { IgnoredMerchants(groups: ignored ?? []) { setIgnored($0, false) }.failureAlert(submitter).disabled(submitter.isBusy) }
        .sheet(isPresented: $showsRuns, onDismiss: { Task { await load() } }) { RunsSheet() }
        .sheet(isPresented: $picksCategory) {
            if let group = left.first {
                CategoryPicker(treeID: group.householdId, isIncome: group.sign == ._in, hasBothKinds: true, suggestions: suggestions(group)) {
                    if let id = $0 { file(group, in: id) }
                }
                .environment(directory)
            }
        }
    }

    @ViewBuilder private func choices(_ group: API.CategorySuggestionGroup) -> some View {
        let suggested = suggestions(group).compactMap(directory.category)
        // the usual ones make up for what the server does not guess
        let usual = directory.categories.values.filter { $0.householdID == group.householdId && $0.parentID == nil && $0.isIncome == (group.sign == ._in) }.sorted {
            $0.name < $1.name
        }
        let shown = Array((suggested + usual.filter { !suggested.contains($0) }).prefix(4))
        VStack(alignment: .leading, spacing: 10) {
            Text(.reviewWhat).font(.title3.bold()).accessibilityAddTraits(.isHeader)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 150), spacing: 10)], spacing: 10) {
                ForEach(shown) { category in
                    Button {
                        file(group, in: category.id)
                    } label: {
                        HStack(spacing: 10) {
                            IconTile(category.look)
                            Text(category.name).fontWeight(.medium).lineLimit(2).minimumScaleFactor(0.8)
                            Spacer(minLength: 0)
                        }
                        .padding(10)
                        .background(.card, in: .rect(cornerRadius: 20))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        Button {
            picksCategory = true
        } label: {
            Text(.reviewOther)
        }.buttonStyle(.soft)
        // no rule files the lines that look like a Transfer
        if !group.possibleTransfer {
            Toggle(isOn: $always) { Text(.reviewAlways(merchant: group.merchant)) }
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
                .background(.card, in: .rect(cornerRadius: 20))
        }
        VStack(spacing: 4) {
            Button {
                withAnimation { _ = seen.insert(group.key) }
            } label: {
                Text(.reviewLater).frame(minHeight: 44)
            }
            Button {
                setIgnored(group, true)
            } label: {
                Text(.reviewIgnore(merchant: group.merchant)).font(.footnote).frame(minHeight: 44)
            }
        }
    }

    private var ignored: [API.CategorySuggestionGroup]? { loader.value?.filter(\.ignored) }

    private func suggestions(_ group: API.CategorySuggestionGroup) -> [String] {
        ([group.suggestion].compactMap(\.self) + group.alternatives).map(\.categoryId)
    }

    private func load() async {
        await loader.load(connection.client) { try await $0.listCategorySuggestions().ok.body.json.groups }
    }

    private func file(_ group: API.CategorySuggestionGroup, in category: String) {
        Task {
            var run: API.CategorisationRunResult?
            let isSaved = await submitter.run {
                let result = try await connection.write { [always] client in
                    if group.possibleTransfer {
                        // a run never touches the lines that look like a transfer: they are filed by name
                        var lines: [String] = []
                        var cursor: String?
                        repeat {
                            let page = try await client.listTransactions(
                                query: .init(
                                    householdId: group.householdId, merchantKey: group.merchantKey, sign: group.sign == ._in ? ._in : .out, uncategorised: true, cursor: cursor,
                                    limit: 200)
                            ).ok.body.json
                            // without a Household the server lists every line, those of the others too
                            lines += page.transactions.filter { $0.householdId == group.householdId }.map(\.id)
                            cursor = page.nextCursor
                        } while cursor != nil && lines.count < Self.mostLines
                        return try await client.createCategorisationRun(
                            body: .json(.init(mode: .lines, householdId: group.householdId, transactionIds: Array(lines.prefix(Self.mostLines)), categoryId: category))
                        ).ok.body.json
                    }
                    return try await client.createCategorisationRun(
                        body: .json(
                            .init(
                                mode: .groups, householdId: group.householdId,
                                groups: [.init(merchantKey: group.merchantKey, sign: group.sign == ._in ? ._in : .out, categoryId: category, createRule: always)]))
                    ).ok.body.json
                }
                run = result
            }
            guard isSaved, let run else { return }
            lastRun = run.runId
            madeRule = (run.rulesCreated ?? 0) > 0
            if (run.rulesFailed ?? 0) > 0 { notice = .reviewRuleFailed } else if run.truncated == true { notice = .reviewTruncated }
            withAnimation { _ = seen.insert(group.key) }
        }
    }

    /// Puts a Merchant out of the review, or back into it.
    private func setIgnored(_ group: API.CategorySuggestionGroup, _ isIgnored: Bool) {
        Task {
            let isSaved = await submitter.run {
                _ = try await connection.write {
                    try await $0.ignoreReviewMerchants(
                        body: .json(
                            .init(ignored: isIgnored, merchants: [.init(householdId: group.householdId, merchantKey: group.merchantKey, sign: group.sign == ._in ? ._in : .out)]))
                    ).noContent
                }
            }
            guard isSaved else { return }
            withAnimation { if isIgnored { _ = seen.insert(group.key) } else { seen.remove(group.key) } }
            await load()
        }
    }

    private func undo() {
        guard let run = lastRun else { return }
        Task {
            let isUndone = await submitter.run { _ = try await connection.write { try await $0.undoCategorisationRun(path: .init(runId: run)).ok } }
            guard isUndone else { return }
            lastRun = nil
            if madeRule { notice = .reviewUndoRuleStays }
            await load()
            // what comes back is asked again
            seen = seen.subtracting((loader.value ?? []).map(\.key))
        }
    }
}

extension API.CategorySuggestionGroup {
    var key: String { "\(householdId ?? "")/\(merchantKey)/\(sign.rawValue)/\(possibleTransfer)" }
}

/// The Merchants the User no longer wants to be asked about.
private struct IgnoredMerchants: View {
    let groups: [API.CategorySuggestionGroup]
    let restore: (API.CategorySuggestionGroup) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(groups, id: \.key) { group in
                        Reflow {
                            Row(title: Text(group.merchant), subtitle: Text(.reviewLines(count: group.count))) {
                                EmptyView()
                            } trailing: {
                                EmptyView()
                            }
                            Button {
                                restore(group)
                            } label: {
                                Text(.reviewIgnoredRestore)
                            }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(Text(.reviewIgnoredRestoreLabel(merchant: group.merchant)))
                        }
                    }
                } footer: {
                    Text(.reviewIgnoredHint)
                }
                .listRowBackground(Color.card)
            }
            .appListStyle()
            .screenTitle(.reviewIgnoredTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
        .onChange(of: groups.isEmpty) { if groups.isEmpty { dismiss() } }
    }
}

private struct MerchantCard: View {
    let group: API.CategorySuggestionGroup
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts

    var body: some View {
        VStack(spacing: 6) {
            IconTile(.noCategory, size: 60)
            Text(group.merchant).font(.title2.bold())
            Text("\(String(localized: .reviewLines(count: group.count))) · \(account)").font(.subheadline).foregroundStyle(.secondaryInk)
            ForEach(group.totals, id: \.currency) { AmountText(movement: $0).font(.title.bold()) }
            Divider().padding(.vertical, 6)
            Text(group.samples.map { "\($0.date.short) \(amounts($0.amount))" }.joined(separator: "  ·  ")).font(.footnote).foregroundStyle(.secondaryInk)
        }
        .multilineTextAlignment(.center)
        .padding(20)
        .frame(maxWidth: .infinity)
        .background(.card, in: .rect(cornerRadius: 28))
        .accessibilityElement(children: .combine)
    }

    private var account: String {
        Set(group.samples.map(\.accountId)).compactMap { directory.account($0)?.name }.sorted().formatted(.list(type: .and))
    }
}
