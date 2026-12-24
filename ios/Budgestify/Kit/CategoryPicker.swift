import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// Chooses a category of one set. Categories nest to any depth: one goes down into them as into folders, each level the same screen.
struct CategoryPicker: View {
    let treeID: String?
    let isIncome: Bool
    /// Those of the other kind too, after: a refund goes back to the category of the expense.
    var hasBothKinds = false
    /// Those of every Household: to search with, not to file under.
    var hasAllTrees = false
    var suggestions: [String] = []
    /// The category there is now.
    var selected: String?
    var canRemove = false
    let pick: (String?) -> Void
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @Environment(Connection.self) private var connection
    /// The categories opened, from the first level down.
    @State private var path: [String] = []
    @State private var submitter = Submitter()

    var body: some View {
        NavigationStack(path: $path) {
            level(nil).navigationDestination(for: String.self) { level($0) }
        }
        .disabled(submitter.isBusy)
        .presentationDetents([.large])
        .failureAlert(submitter)
    }

    private func level(_ id: String?) -> some View {
        CategoryLevel(
            top: directory.category(id), groups: groups, suggestions: id == nil ? suggestions.compactMap(directory.category) : [], selected: directory.category(selected),
            canRemove: canRemove && id == nil, canCreate: !hasAllTrees, path: $path, choose: choose, create: create, close: { dismiss() })
    }

    /// Under a parent, or at the first level.
    private func create(_ name: String, under parent: CategoryInfo?) {
        Task {
            var created: String?
            await submitter.run {
                created = try await connection.write { [treeID, isIncome] in
                    try await $0.createCategory(
                        body: .json(
                            .init(
                                householdId: parent == nil ? treeID : parent?.householdID, parentId: parent?.id, name: name, kind: parent?.isIncome ?? isIncome ? .income : .expense))
                    ).created.body.json.id
                }
                await directory.load()
            }
            if let created { choose(created) }
        }
    }

    private func choose(_ id: String?) {
        pick(id)
        dismiss()
    }

    private var groups: [CategoryLevel.Group] {
        let kinds = [
            CategoryLevel.Group(id: "same", categories: tree(treeID) { $0 == isIncome }),
            .init(id: "other", title: String(localized: isIncome ? .entryExpense : .entryIncome), categories: hasBothKinds ? tree(treeID) { $0 != isIncome } : []),
        ]
        let trees =
            [CategoryLevel.Group(id: "", title: String(localized: .capFormMine), categories: tree(nil) { _ in true })]
            + (directory.homes + directory.trips).map { home in .init(id: home.id, title: home.name, categories: tree(home.id) { _ in true }) }
        return (hasAllTrees ? trees : kinds).filter { !$0.categories.isEmpty }
    }

    private func tree(_ id: String?, _ isWanted: (_ isIncome: Bool) -> Bool) -> [API.Category] {
        (directory.trees[id ?? ""] ?? []).filter { isWanted($0.kind == .income) }
    }
}

/// The first level, or what is in one category.
private struct CategoryLevel: View {
    struct Group: Identifiable {
        let id: String
        var title: String?
        let categories: [API.Category]
    }

    /// Nil at the first level.
    let top: CategoryInfo?
    /// The first level, which a search always starts from.
    let groups: [Group]
    let suggestions: [CategoryInfo]
    let selected: CategoryInfo?
    let canRemove: Bool
    let canCreate: Bool
    @Binding var path: [String]
    let choose: (String?) -> Void
    let create: (_ name: String, _ parent: CategoryInfo?) -> Void
    let close: () -> Void
    @Environment(Directory.self) private var directory
    @State private var search = ""
    @State private var asksName = false
    @State private var name = ""

    var body: some View {
        let words = search.trimmingCharacters(in: .whitespaces)
        List {
            if !words.isEmpty {
                results(words)
            } else if let top {
                inside(top)
            } else {
                firstLevel
            }
        }
        .scrollContentBackground(.hidden)
        .background(.appBackground)
        .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: Text(.categorySearch))
        .navigationTitle(top.map { Text($0.name) } ?? Text(.categoryTitle))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { ToolbarItem(placement: top == nil ? .cancellationAction : .topBarTrailing) { CloseButton(action: close) } }
        .alert(Text(.categoryNewInside(name: top?.name ?? "")), isPresented: $asksName) {
            TextField(text: $name) { Text(.categoryTitle) }
            Button(role: .cancel) {
            } label: {
                Text(.actionCancel)
            }
            Button {
                let typed = name.trimmingCharacters(in: .whitespaces)
                if !typed.isEmpty { create(typed, top) }
            } label: {
                Text(.actionAdd)
            }
        }
    }

    // MARK: First level

    @ViewBuilder private var firstLevel: some View {
        if !suggestions.isEmpty {
            BareSection {
                VStack(alignment: .leading, spacing: 8) {
                    GroupTitle(title: String(localized: .categorySuggested))
                    ScrollView(.horizontal) {
                        HStack { ForEach(suggestions) { category in Suggestion(category: category) { choose(category.id) } } }
                    }
                    .scrollIndicators(.hidden)
                    .scrollClipDisabled()
                }
            }
        }
        ForEach(groups) { group in
            Section {
                ForEach(group.categories, id: \.id) { row($0) }
            } header: {
                GroupTitle(title: group.title ?? String(localized: .categoryAllOf))
            }
            .listRowBackground(Color.card)
        }
        if canRemove {
            Section {
                Button {
                    choose(nil)
                } label: {
                    Text(.categoryRemove).frame(maxWidth: .infinity)
                }
            }
            .listRowBackground(Color.card)
        }
    }

    /// What a touch does shows at the end of the row: with an arrow it opens, without one it is chosen.
    @ViewBuilder private func row(_ node: API.Category) -> some View {
        if let category = directory.category(node.id) {
            if node.children.isEmpty {
                Button {
                    choose(category.id)
                } label: {
                    label(category, isChosen: category.id == selected?.id)
                }
                .foregroundStyle(.primary)
            } else {
                let below = way(from: category)
                NavigationLink(value: category.id) {
                    label(category, below, isChosen: category.id == selected?.id, count: node.children.count)
                }
                .accessibilityLabel(Text("\(category.name), \(String(localized: .categorySubs(count: node.children.count)))"))
                .accessibilityValue(below.map { Text($0) } ?? Text(verbatim: ""))
            }
        }
    }

    private func label(_ category: CategoryInfo, _ subtitle: String? = nil, isChosen: Bool, count: Int? = nil) -> some View {
        Row(title: Text(category.name), subtitle: subtitle.map { Text($0).foregroundStyle(.accent) }) {
            IconTile(category.look, size: 36)
        } trailing: {
            HStack(spacing: 10) {
                if isChosen { Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(.accent) }
                if let count { Text(count, format: .number).foregroundStyle(.secondaryInk) }
            }
        }
        .accessibilityAddTraits(isChosen ? .isSelected : [])
    }

    /// In line with the names above it.
    private func addLabel(_ title: LocalizedStringResource) -> some View {
        HStack(spacing: 12) {
            Image(systemName: "plus").fontWeight(.medium).frame(width: 36).accessibilityHidden(true)
            Text(title).fontWeight(.medium).multilineTextAlignment(.leading)
        }
        .frame(minHeight: 40)
    }

    /// From one category down to the chosen one, when it is somewhere inside.
    private func way(from category: CategoryInfo) -> String? {
        guard let selected, selected.id != category.id, line(to: selected).contains(where: { $0.id == category.id }) else { return nil }
        return selected.path.dropFirst(category.path.count).joined(separator: " › ")
    }

    /// From the first level down to a category, itself included.
    private func line(to category: CategoryInfo) -> [CategoryInfo] {
        Array(sequence(first: category) { directory.category($0.parentID) }).reversed()
    }

    // MARK: Inside a category

    @ViewBuilder private func inside(_ top: CategoryInfo) -> some View {
        BareSection { trail(line(to: top)) }.listSectionSpacing(8)
        Section {
            Button {
                choose(top.id)
            } label: {
                Row(title: Text(.categoryChoose(name: top.name)).foregroundStyle(.onSoftTint), subtitle: Text(.categoryChooseHint).foregroundStyle(.onSoftTint)) {
                    IconTile(top.look, size: 36)
                } trailing: {
                    if top.id == selected?.id { Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(.onSoftTint) }
                }
                .accessibilityAddTraits(top.id == selected?.id ? .isSelected : [])
            }
        }
        .listRowBackground(Color.softTint)
        Section {
            ForEach(children(of: top), id: \.id) { row($0) }
            if canCreate {
                Button {
                    name = ""
                    asksName = true
                } label: {
                    addLabel(.categoryNewInside(name: top.name))
                }
            }
        } header: {
            GroupTitle(title: String(localized: .categoryInside(name: top.name)))
        }
        .listRowBackground(Color.card)
    }

    /// Every level above, to go back to with one touch. The end shows first: it is where one is.
    private func trail(_ line: [CategoryInfo]) -> some View {
        ScrollView(.horizontal) {
            HStack(spacing: 6) {
                step(String(localized: .categoryAllOf), 0)
                ForEach(Array(line.enumerated()), id: \.element.id) { index, category in
                    Image(systemName: "chevron.forward").imageScale(.small).foregroundStyle(.secondaryInk).accessibilityHidden(true)
                    if index == line.count - 1 {
                        Text(category.name).fontWeight(.semibold).accessibilityAddTraits(.isSelected)
                    } else {
                        step(category.name, index + 1)
                    }
                }
            }
            .font(.subheadline)
        }
        .defaultScrollAnchor(.trailing, for: .initialOffset)
        .scrollIndicators(.hidden)
        .scrollClipDisabled()
    }

    private func step(_ title: String, _ depth: Int) -> some View {
        Button {
            path = Array(path.prefix(depth))
        } label: {
            Text(title).fontWeight(.medium).frame(minHeight: 44).contentShape(.rect)
        }
        .buttonStyle(.borderless)
        .foregroundStyle(.accent)
    }

    private func children(of top: CategoryInfo) -> [API.Category] {
        line(to: top).reduce(directory.trees[top.householdID ?? ""] ?? []) { level, category in level.first { $0.id == category.id }?.children ?? [] }
    }

    // MARK: Search

    /// Through every level, wherever it is typed: the names that match, then what is inside a category that does.
    @ViewBuilder private func results(_ words: String) -> some View {
        let found = groups.map { group in
            let all = flat(group.categories).filter { $0.fullName.localizedStandardContains(words) }
            return (group: group, categories: all.filter { $0.name.localizedStandardContains(words) } + all.filter { !$0.name.localizedStandardContains(words) })
        }.filter { !$0.categories.isEmpty }
        ForEach(found, id: \.group.id) { group, categories in
            Section {
                ForEach(categories) { category in
                    Button {
                        choose(category.id)
                    } label: {
                        Result(category: category, isChosen: category.id == selected?.id)
                    }
                    .foregroundStyle(.primary)
                }
            } header: {
                if let title = group.title { GroupTitle(title: title) }
            }
            .listRowBackground(Color.card)
        }
        // it goes to the first level: the same name further down is another category
        let isThere = groups.contains { $0.categories.contains { directory.category($0.id)?.name.localizedCaseInsensitiveCompare(words) == .orderedSame } }
        if canCreate, !isThere {
            Section {
                Button {
                    create(words, nil)
                } label: {
                    addLabel(.categoryCreate(name: words))
                }
            }
            .listRowBackground(Color.card)
        } else if found.isEmpty {
            ContentUnavailableView.search(text: words).listRowBackground(Color.clear)
        }
    }

    private func flat(_ tree: [API.Category]) -> [CategoryInfo] { tree.flatMap { [directory.category($0.id)].compactMap(\.self) + flat($0.children) } }

    /// A category and where it is: two can have the same name.
    private struct Result: View {
        let category: CategoryInfo
        let isChosen: Bool

        var body: some View {
            let above = category.path.dropLast()
            // the ends say the most: "Logement › … › Gaz"
            let short = above.count > 3 ? [above.first ?? "", "…", above.last ?? ""] : Array(above)
            Row(title: Text(category.name), subtitle: above.isEmpty ? nil : Text(short.joined(separator: " › "))) {
                IconTile(category.look, size: 36)
            } trailing: {
                if isChosen { Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(.accent) }
            }
            .accessibilityLabel(Text(category.fullName))
            .accessibilityAddTraits(isChosen ? .isSelected : [])
        }
    }

    private struct Suggestion: View {
        let category: CategoryInfo
        let action: () -> Void

        var body: some View {
            Button(action: action) {
                Label {
                    Text(category.name).foregroundStyle(.ink)
                } icon: {
                    Image(systemName: category.look.symbol).foregroundStyle(category.look.hue.ink)
                }
                .font(.subheadline.weight(.medium))
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
                .background(.card, in: .capsule)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(category.fullName))
        }
    }
}
