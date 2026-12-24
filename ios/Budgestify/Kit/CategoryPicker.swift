import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// Chooses a category of one set: what is suggested, then all of them, each with those under it.
struct CategoryPicker: View {
    let treeID: String?
    let isIncome: Bool
    /// Those of the other kind too, after: a refund goes back to the category of the expense.
    var hasBothKinds = false
    /// Those of every Household: to search with, not to file under.
    var hasAllTrees = false
    var suggestions: [String] = []
    var canRemove = false
    let pick: (String?) -> Void
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @Environment(Connection.self) private var connection
    @State private var search = ""
    @State private var submitter = Submitter()

    var body: some View {
        let groups = groups
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    let suggested = suggestions.compactMap(directory.category)
                    if search.isEmpty, !suggested.isEmpty {
                        GroupTitle(title: String(localized: .categorySuggested))
                        ScrollView(.horizontal) {
                            HStack { ForEach(suggested) { category in Suggestion(category: category) { choose(category.id) } } }
                        }
                        .scrollIndicators(.hidden)
                        .scrollClipDisabled()
                        GroupTitle(title: String(localized: .categoryAllOf))
                    }
                    ForEach(groups) { group in
                        if let title = group.title { GroupTitle(title: title).padding(.top, 8) }
                        VStack(spacing: 8) { ForEach(group.branches) { branch in BranchCard(branch: branch) { choose($0) } } }
                    }
                    let new = search.trimmingCharacters(in: .whitespaces)
                    if hasAllTrees, groups.isEmpty, !new.isEmpty { ContentUnavailableView.search(text: new) }
                    if !new.isEmpty, !hasAllTrees, !groups.contains(where: { $0.branches.contains { $0.has(new) } }) {
                        Button {
                            create(new)
                        } label: {
                            Label {
                                Text(.categoryCreate(name: new))
                            } icon: {
                                Image(systemName: "plus")
                            }
                        }.buttonStyle(.soft)
                    }
                    if canRemove, search.isEmpty {
                        Button {
                            choose(nil)
                        } label: {
                            Text(.categoryRemove)
                        }.buttonStyle(.soft).padding(.top, 8)
                    }
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
            .background(.appBackground)
            .disabled(submitter.isBusy)
            .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: Text(.categorySearch))
            .screenTitle(.categoryTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.large])
        .failureAlert(submitter)
    }

    private func create(_ name: String) {
        Task {
            var created: String?
            await submitter.run {
                created = try await connection.write { [treeID, isIncome] in
                    try await $0.createCategory(body: .json(.init(householdId: treeID, name: name, kind: isIncome ? .income : .expense))).created.body.json.id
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

    private struct Group: Identifiable {
        let id: String
        var title: String?
        let branches: [Branch]
    }

    /// A category of the first level and all those under it, whatever their depth.
    private struct Branch: Identifiable {
        let top: CategoryInfo
        let others: [CategoryInfo]
        var id: String { top.id }

        func has(_ name: String) -> Bool { ([top] + others).contains { $0.name.localizedCaseInsensitiveCompare(name) == .orderedSame } }
    }

    private var groups: [Group] {
        let kinds = [
            Group(id: "same", branches: branches(of: treeID) { $0.isIncome == isIncome }),
            Group(
                id: "other", title: String(localized: isIncome ? .entryExpense : .entryIncome), branches: hasBothKinds ? branches(of: treeID) { $0.isIncome != isIncome } : []),
        ]
        let trees =
            [Group(id: "", title: String(localized: .capFormMine), branches: branches(of: nil) { _ in true })]
            + (directory.homes + directory.trips).map { home in Group(id: home.id, title: home.name, branches: branches(of: home.id) { _ in true }) }
        return (hasAllTrees ? trees : kinds).filter { !$0.branches.isEmpty }
    }

    /// In the order of the tree. A search keeps the top of a branch, to say where what it found belongs.
    private func branches(of tree: String?, _ isWanted: (CategoryInfo) -> Bool) -> [Branch] {
        func flat(_ tree: [API.Category]) -> [CategoryInfo] { tree.flatMap { [directory.category($0.id)].compactMap(\.self) + flat($0.children) } }
        let words = search.trimmingCharacters(in: .whitespaces)
        func isFound(_ category: CategoryInfo) -> Bool { words.isEmpty || category.fullName.localizedStandardContains(words) }
        return (directory.trees[tree ?? ""] ?? []).compactMap { root in
            guard let top = directory.category(root.id), isWanted(top) else { return nil }
            let others = flat(root.children).filter(isFound)
            return others.isEmpty && !isFound(top) ? nil : Branch(top: top, others: others)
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
        }
    }

    /// The category of the first level as a title that can be chosen too, then those under it.
    private struct BranchCard: View {
        let branch: Branch
        let choose: (String) -> Void
        @ScaledMetric private var width = 136.0

        var body: some View {
            VStack(spacing: 0) {
                Button {
                    choose(branch.top.id)
                } label: {
                    HStack(spacing: 12) {
                        IconTile(branch.top.look, size: 36)
                        Text(branch.top.name).font(.body.weight(.semibold)).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .contentShape(.rect)
                }
                if !branch.others.isEmpty {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: min(width, 260)), spacing: 8)], spacing: 8) {
                        ForEach(branch.others) { category in Cell(category: category) { choose(category.id) } }
                    }
                    .padding([.horizontal, .bottom], 12)
                }
            }
            .buttonStyle(.plain)
            .background(.card, in: .rect(cornerRadius: 18))
        }
    }

    private struct Cell: View {
        let category: CategoryInfo
        let action: () -> Void

        var body: some View {
            Button(action: action) {
                Label {
                    // its place under the first level: "Sport", "Sport › Vélo"
                    Text(category.path.dropFirst().joined(separator: " › ")).multilineTextAlignment(.leading).lineLimit(2)
                } icon: {
                    Image(systemName: category.look.symbol).foregroundStyle(category.look.hue.ink)
                }
                .font(.subheadline)
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, minHeight: 44, maxHeight: .infinity, alignment: .leading)
                .background(.appBackground, in: .rect(cornerRadius: 12))
                .contentShape(.rect)
            }
            .accessibilityLabel(Text(category.fullName))
        }
    }
}
