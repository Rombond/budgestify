import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// Chooses a category of one tree: what is suggested, then all of them.
struct CategoryPicker: View {
    let treeID: String?
    let isIncome: Bool
    var suggestions: [String] = []
    var canRemove = false
    let pick: (String?) -> Void
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @Environment(Connection.self) private var connection
    @State private var search = ""
    @State private var submitter = Submitter()
    @ScaledMetric private var cell = 84.0

    var body: some View {
        let all = categories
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
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: cell), spacing: 10)], spacing: 10) {
                        ForEach(all) { category in Cell(category: category) { choose(category.id) } }
                    }
                    let new = search.trimmingCharacters(in: .whitespaces)
                    if !new.isEmpty, !all.contains(where: { $0.name.localizedCaseInsensitiveCompare(new) == .orderedSame }) {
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

    /// In the order of the tree, a category before those under it.
    private var categories: [CategoryInfo] {
        func flat(_ tree: [API.Category]) -> [CategoryInfo] { tree.flatMap { [directory.category($0.id)].compactMap(\.self) + flat($0.children) } }
        let words = search.trimmingCharacters(in: .whitespaces)
        return flat(directory.trees[treeID ?? ""] ?? []).filter { $0.isIncome == isIncome && (words.isEmpty || $0.fullName.localizedStandardContains(words)) }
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

    private struct Cell: View {
        let category: CategoryInfo
        let action: () -> Void

        var body: some View {
            Button(action: action) {
                VStack(spacing: 8) {
                    IconTile(category.look)
                    Text(category.name).font(.caption.weight(.medium)).multilineTextAlignment(.center).lineLimit(2, reservesSpace: true).minimumScaleFactor(0.8)
                }
                .padding(.horizontal, 4)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity)
                .background(.card, in: .rect(cornerRadius: 18))
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(category.fullName))
        }
    }
}
