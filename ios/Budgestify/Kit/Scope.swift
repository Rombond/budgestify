import BudgestifyAPI
import BudgestifyValues
import SwiftUI

/// Whose figures a screen shows, and when.
struct Scope: Hashable {
    /// The User's own when nil.
    var householdID: String?
    var month: Day?

    /// The lines these figures are made of.
    func lines(categoryID: String? = nil, kind: TransactionFilter.Kind? = nil) -> TransactionFilter {
        TransactionFilter(
            categoryID: categoryID, householdID: householdID, from: month?.firstOfMonth, to: month?.lastOfMonth, isShared: householdID != nil, isMine: householdID == nil,
            kind: kind)
    }
}

/// "Pour": the User, or one of their Households.
struct ScopeChoice: View {
    @Binding var householdID: String?
    @Environment(Directory.self) private var directory

    var body: some View {
        Picker(selection: $householdID) {
            Text(.capFormMine).tag(String?.none)
            ForEach(directory.homes, id: \.id) { Text($0.name).tag(Optional($0.id)) }
        } label: {
            Text(.scopeLabel)
        }
    }
}

extension View {
    /// The title of a screen about the User or one of their Households: its menu chooses, the line under it says which.
    func scopedTitle(_ title: LocalizedStringResource, householdID: Binding<String?>) -> some View {
        modifier(ScopedTitle(title: title, householdID: householdID))
    }
}

private struct ScopedTitle: ViewModifier {
    let title: LocalizedStringResource
    @Binding var householdID: String?
    @Environment(Directory.self) private var directory

    func body(content: Content) -> some View {
        if directory.homes.isEmpty {
            content.screenTitle(title)
        } else {
            content.screenTitle(title)
                .navigationSubtitle(directory.household(householdID).map { Text($0.name) } ?? Text(.capFormMine))
                .toolbarTitleMenu { ScopeChoice(householdID: $householdID) }
        }
    }
}
