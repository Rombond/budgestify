import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// Whose categories, rules or scenario it is: the User's own, or a Household's.
struct ScopePicker: View {
    @Binding var householdID: String?
    @Environment(Directory.self) private var directory

    var body: some View {
        if !directory.homes.isEmpty {
            Section {
                Picker(selection: $householdID) {
                    Text(.capFormMine).tag(String?.none)
                    ForEach(directory.homes, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                } label: {
                    Text(.capFormWhose)
                }
                .listRowBackground(Color.card)
            }
        }
    }
}

/// The tree of categories: a card for each first level and what is under it.
struct CategoriesView: View {
    private struct Edited: Identifiable {
        let category: API.Category?
        var id: String { category?.id ?? "" }
    }

    @Environment(Directory.self) private var directory
    @State private var isIncome = false
    @State private var householdID: String?
    @State private var edited: Edited?
    /// Kinds of spending the server found inside a category; without them the screen is still whole.
    @State private var found = Loader<[API.SubcategorySuggestion]>()
    @State private var submitter = Submitter()
    @Environment(Connection.self) private var connection

    var body: some View {
        List {
            BareSection {
                Picker(selection: $isIncome) {
                    Text(.catsSpending).tag(false)
                    Text(.catsIncome).tag(true)
                } label: {
                    Text(.categoriesFieldKind)
                }
                .pickerStyle(.segmented)
            }
            ScopePicker(householdID: $householdID)
            if !isIncome, found.key == AnyHashable(householdID), let suggestions = found.value, !suggestions.isEmpty { proposals(suggestions) }
            ForEach((directory.trees[householdID ?? ""] ?? []).filter { ($0.kind == .income) == isIncome }, id: \.id) { top in
                Section { ForEach(flat(top), id: \.category.id) { item in row(item.category, item.depth) } }.listRowBackground(Color.card)
            }
        }
        .appListStyle()
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .task(id: householdID) {
            await found.open(connection.client, key: householdID) { [householdID] in
                // without a Household, the server lists those of them all
                try await $0.listSubcategorySuggestions(query: .init(householdId: householdID)).ok.body.json.filter { $0.householdId == householdID }
            }
        }
        .screenTitle(.categoriesTitle)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    edited = Edited(category: nil)
                } label: {
                    Label {
                        Text(.categoriesAdd)
                    } icon: {
                        Image(systemName: "plus")
                    }
                }
            }
        }
        .sheet(item: $edited) { CategoryForm(category: $0.category, householdID: householdID, isIncome: isIncome).environment(directory) }
    }

    private func proposals(_ suggestions: [API.SubcategorySuggestion]) -> some View {
        Section {
            ForEach(suggestions, id: \.key) { suggestion in
                let name = Bundle.main.localizedString(forKey: "category.seed.\(suggestion.key)", value: suggestion.name, table: nil)
                SubcategoryProposal(
                    title: name,
                    details: [directory.category(suggestion.parentId)?.name, String(localized: .reviewLines(count: suggestion.count))].compactMap(\.self),
                    merchants: suggestion.merchants, look: directory.category(suggestion.parentId)?.look
                ) {
                    answer(suggestion, true)
                } decline: {
                    answer(suggestion, false)
                }
            }
        } header: {
            GroupTitle(title: String(localized: .reviewSubTitle))
        } footer: {
            Text(.reviewSubHint)
        }
        .listRowBackground(Color.card)
    }

    private func answer(_ suggestion: API.SubcategorySuggestion, _ accept: Bool) {
        Task {
            await submitter.run {
                _ = try await connection.write {
                    try await $0.answerSubcategorySuggestion(body: .json(.init(householdId: suggestion.householdId, key: suggestion.key, accept: accept))).ok
                }
            }
            await found.load(connection.client, key: householdID) { [householdID] in
                try await $0.listSubcategorySuggestions(query: .init(householdId: householdID)).ok.body.json.filter { $0.householdId == householdID }
            }
        }
    }

    private func flat(_ category: API.Category, _ depth: Int = 0) -> [(category: API.Category, depth: Int)] {
        [(category, depth)] + category.children.flatMap { flat($0, depth + 1) }
    }

    private func row(_ category: API.Category, _ depth: Int) -> some View {
        Button {
            edited = Edited(category: category)
        } label: {
            HStack {
                Row(title: Text(directory.category(category.id)?.name ?? category.name).fontWeight(depth == 0 ? .semibold : .regular)) {
                    IconTile(directory.category(category.id)?.look ?? .noCategory)
                } trailing: {
                    EmptyView()
                }
                Chevron()
            }
            // the card already groups the first two levels
            .padding(.leading, CGFloat(max(depth - 1, 0)) * 24)
        }
        .foregroundStyle(.primary)
        // the indent says to the eye what it is under
        .accessibilityLabel(Text(directory.category(category.id)?.fullName ?? category.name))
    }
}

/// A subcategory the server proposes: nothing is made before it is accepted.
private struct SubcategoryProposal: View {
    let title: String
    let details: [String]
    let merchants: [String]
    let look: Look?
    let accept: () -> Void
    let decline: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Row(title: Text(title), subtitle: Text(details.joined(separator: " · "))) {
                IconTile(look ?? .noCategory)
            } trailing: {
                EmptyView()
            }
            .fixedSize(horizontal: false, vertical: true)
            if !merchants.isEmpty { Text(merchants.formatted(.list(type: .and))).font(.footnote).foregroundStyle(.secondaryInk) }
            Reflow(spacing: 10) {
                PillButton(title: .reviewSubCreate, isMain: true, action: accept).accessibilityLabel(Text(.reviewSubCreateLabel(name: title)))
                PillButton(title: .reviewSubDecline, isMain: false, action: decline).accessibilityLabel(Text(.reviewSubDeclineLabel(name: title)))
            }
        }
        .padding(.vertical, 4)
    }
}

private struct CategoryForm: View {
    let category: API.Category?
    let householdID: String?
    let isIncome: Bool
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var name = ""
    @State private var parentID: String?
    @State private var asksToDelete = false
    /// What deleting it would change, one sentence each.
    @State private var consequences: [String] = []

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(category == nil ? .categoriesAdd : .catsEdit, canSave: !trimmed.isEmpty, typed: [name]) {
            let input = API.CategoryInput(householdId: householdID, parentId: parentID, name: trimmed, kind: isIncome ? .income : .expense)
            _ = try await connection.write { [category] client in
                if let category {
                    _ = try await client.updateCategory(path: .init(categoryId: category.id), body: .json(input)).ok
                } else {
                    _ = try await client.createCategory(body: .json(input)).created
                }
            }
        } content: {
            Section {
                TextField(text: $name) { Text(.categoriesFieldName) }.accessibilityLabel(Text(.categoriesFieldName))
                Picker(selection: $parentID) {
                    Text(.categoriesTopLevel).tag(String?.none)
                    ForEach(parents) { Text($0.fullName).tag(Optional($0.id)) }
                } label: {
                    Text(.categoriesFieldParent)
                }
            }
            .listRowBackground(Color.card)
            if let category {
                Section {
                    Button(role: .destructive) {
                        askToDelete()
                    } label: {
                        Text(.actionDelete).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .disabled(!category.children.isEmpty || submitter.isBusy)
                    .confirmationDialog(Text(.categoriesConfirmDelete(name: name)), isPresented: $asksToDelete, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            delete()
                        } label: {
                            Text(.actionDelete)
                        }
                    } message: {
                        if !consequences.isEmpty { Text(consequences.joined(separator: " ")) }
                    }
                } footer: {
                    if !category.children.isEmpty { Text(.categoriesHasChildren) }
                }
                .listRowBackground(Color.card)
            }
        }
        .presentationDetents([.medium, .large])
        .failureAlert(submitter)
        .onAppear {
            guard name.isEmpty, let category else { return }
            name = directory.category(category.id)?.name ?? category.name
            parentID = directory.category(category.id)?.parentID
        }
    }

    /// Neither itself nor what is under it.
    private var parents: [CategoryInfo] {
        func ids(_ category: API.Category) -> [String] { [category.id] + category.children.flatMap(ids) }
        let excluded = Set(category.map(ids) ?? [])
        return directory.categories.values.filter { $0.householdID == householdID && $0.isIncome == isIncome && !excluded.contains($0.id) }.sorted {
            $0.fullName.localizedStandardCompare($1.fullName) == .orderedAscending
        }
    }

    /// Asks once what would change is known.
    private func askToDelete() {
        guard let category else { return }
        Task {
            asksToDelete = await submitter.run {
                let usage = try await Failure.unwrapping { try await connection.client.getCategoryUsage(path: .init(categoryId: category.id)).ok.body.json }
                consequences = [
                    usage.transactions > 0 ? String(localized: .categoriesUsageTransactions(count: usage.transactions)) : nil,
                    usage.recurringCharges > 0 ? String(localized: .categoriesUsageCharges(count: usage.recurringCharges)) : nil,
                    usage.rules > 0 ? String(localized: .categoriesUsageRules(count: usage.rules)) : nil,
                    usage.capped ? String(localized: .categoriesUsageCapped) : nil,
                ].compactMap(\.self)
            }
        }
    }

    private func delete() {
        guard let category else { return }
        Task { if await submitter.run({ _ = try await connection.write { try await $0.deleteCategory(path: .init(categoryId: category.id)).noContent } }) { dismiss() } }
    }
}

/// Automatic filing, and the rules that come before it.
struct RulesView: View {
    private struct Edited: Identifiable {
        let rule: API.CategorisationRule?
        var id: String { rule?.id ?? "" }
    }
    struct Content: Sendable {
        let settings: API.CategorisationSettings
        let rules: [API.CategorisationRule]
        let suggested: [API.SuggestedRule]
    }

    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var householdID: String?
    @State private var edited: Edited?
    @State private var deleted: API.CategorisationRule?
    /// What running the rules just did.
    @State private var applied: API.CategorisationRuleResult?
    @State private var showsRuns = false

    var body: some View {
        AppList(loader, key: householdID) { [householdID] client in
            async let settings = client.getCategorisationSettings(query: .init(householdId: householdID)).ok.body.json
            async let rules = client.listCategorisationRules(query: .init(householdId: householdID)).ok.body.json
            async let suggested = client.listSuggestedRules(query: .init(householdId: householdID)).ok.body.json
            // the screen is complete without them
            let proposals = (try? await suggested) ?? []
            // without a Household, the server lists the rules of them all
            return try await Content(
                settings: settings, rules: rules.filter { $0.householdId == householdID }.sorted { $0.position < $1.position },
                suggested: proposals.filter { $0.householdId == householdID })
        } header: {
            ScopePicker(householdID: $householdID)
        } content: { content in
            Section {
                Toggle(
                    isOn: Binding {
                        content.settings.autoApply != .off
                    } set: {
                        file($0 ? .all : .off)
                    }
                ) {
                    Row(title: Text(.ruleAuto), subtitle: Text(.ruleAutoHint)) {
                        IconTile(Look("sparkles", .violet))
                    } trailing: {
                        EmptyView()
                    }
                }
                if content.settings.autoApply != .off {
                    Toggle(
                        isOn: Binding {
                            content.settings.autoApply == .high
                        } set: {
                            file($0 ? .high : .all)
                        }
                    ) { Text(.ruleAutoSure) }
                }
            }
            .listRowBackground(Color.card)
            Section {
                if content.rules.isEmpty { Text(.rulesEmpty).foregroundStyle(.secondaryInk) }
                ForEach(content.rules, id: \.id) { rule in
                    Button {
                        edited = Edited(rule: rule)
                    } label: {
                        let category = directory.category(rule.categoryId)
                        HStack {
                            Row(title: Text(rule.name), subtitle: Text(.ruleGoesTo(category: category?.name ?? ""))) {
                                IconTile(category?.look ?? .noCategory)
                            } trailing: {
                                EmptyView()
                            }
                            Chevron()
                        }
                    }
                    .foregroundStyle(.primary)
                    // without the destructive role: the row would leave before the answer, and take the question with it
                    .swipeActions(allowsFullSwipe: false) {
                        Button {
                            deleted = rule
                        } label: {
                            Label {
                                Text(.actionDelete)
                            } icon: {
                                Image(systemName: "trash")
                            }
                        }
                        .tint(.danger)
                    }
                    .confirmationDialog(Text(.rulesConfirmDelete), isPresented: $deleted.isSet(to: rule), titleVisibility: .visible) {
                        Button(role: .destructive) {
                            run { _ = try await $0.deleteCategorisationRule(path: .init(ruleId: rule.id)).noContent }
                        } label: {
                            Text(.actionDelete)
                        }
                    }
                }
                .onMove { from, to in
                    var ids = content.rules.map(\.id)
                    ids.move(fromOffsets: from, toOffset: to)
                    run { [householdID, ids] in _ = try await $0.reorderCategorisationRules(body: .json(.init(householdId: householdID, ruleIds: ids))).ok }
                }
            } header: {
                GroupTitle(title: String(localized: .ruleYours))
            } footer: {
                Text(.ruleFooter)
            }
            .listRowBackground(Color.card)
            if !content.rules.isEmpty {
                Section {
                    Button {
                        apply()
                    } label: {
                        Text(.rulesApply)
                    }
                } footer: {
                    Text(.rulesApplyHint)
                }
                .listRowBackground(Color.card)
            }
            if !content.suggested.isEmpty { proposals(content.suggested) }
            Section {
                Button {
                    showsRuns = true
                } label: {
                    FieldRow(title: .reviewRunsOpen, value: "")
                }.foregroundStyle(.primary)
            }
            .listRowBackground(Color.card)
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.setRules)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    edited = Edited(rule: nil)
                } label: {
                    Label {
                        Text(.rulesNew)
                    } icon: {
                        Image(systemName: "plus")
                    }
                }
            }
        }
        .alert(
            Text(.rulesApplied(count: applied?.categorised ?? 0)),
            isPresented: Binding {
                applied != nil
            } set: {
                if !$0 { applied = nil }
            }
        ) {
            Button(role: .close) {
            } label: {
                Text(.actionClose)
            }
            if let runID = applied?.runId {
                Button {
                    run { _ = try await $0.undoCategorisationRun(path: .init(runId: runID)).ok }
                } label: {
                    Text(.reviewUndo)
                }
            }
        } message: {
            if let settled = applied?.settled, settled > 0 { Text(.rulesAppliedSettled(count: settled)) }
        }
        .sheet(isPresented: $showsRuns) { RunsSheet() }
        .sheet(item: $edited) {
            RuleForm(rule: $0.rule, householdID: householdID, currency: directory.household(householdID)?.referenceCurrency ?? directory.currency).environment(directory)
        }
    }

    private func proposals(_ suggested: [API.SuggestedRule]) -> some View {
        Section {
            ForEach(suggested, id: \.self) { rule in
                let category = directory.category(rule.categoryId)
                let details =
                    [String(localized: .rulesSuggestedDetail(count: rule.count.formatted(), percent: rule.agreement.formatted(), category: category?.name ?? ""))]
                    + (rule.uncategorised > 0 ? [String(localized: .rulesSuggestedWaiting(count: rule.uncategorised))] : [])
                Button {
                    run {
                        _ = try await $0.createCategorisationRule(
                            body: .json(
                                .init(
                                    householdId: rule.householdId, name: rule.merchant, merchantKey: rule.merchantKey, sign: rule.sign == ._in ? ._in : .out,
                                    categoryId: rule.categoryId))
                        ).created
                    }
                } label: {
                    Row(title: Text(rule.merchant), subtitle: Text(details.joined(separator: " · "))) {
                        IconTile(category?.look ?? .noCategory)
                    } trailing: {
                        Image(systemName: "plus.circle.fill").font(.title2).foregroundStyle(.accent)
                    }
                }
                .foregroundStyle(.primary)
                .accessibilityHint(Text(.rulesSuggestedCreate))
            }
        } header: {
            GroupTitle(title: String(localized: .rulesSuggestedTitle))
        } footer: {
            Text(.rulesSuggestedHint)
        }
        .listRowBackground(Color.card)
    }

    private func file(_ mode: API.CategorisationSettingsInput.AutoApplyPayload) {
        run { [householdID] in _ = try await $0.setCategorisationSettings(query: .init(householdId: householdID), body: .json(.init(autoApply: mode))).ok }
    }

    private func apply() {
        Task { await submitter.run { applied = try await connection.write { try await $0.applyCategorisationRules().ok.body.json } } }
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}
