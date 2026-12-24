import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// How the Household splits its Shared charges when nothing else is said.
struct SharingView: View {
    @Environment(Directory.self) private var directory
    @Environment(Connection.self) private var connection
    @State private var loader = Loader<API.SplitRule>()
    @State private var isEditing = false

    var body: some View {
        Group {
            if let household = directory.household {
                let members = directory.members[household.id] ?? []
                AppList(loader, key: household.id) {
                    try await $0.getHouseholdSplitRule(path: .init(householdId: household.id)).ok.body.json
                } content: { rule in
                    Section {
                        LabeledContent {
                            Text(rule.title(among: members.count))
                        } label: {
                            Text(.sharingDefault)
                        }
                        ForEach(members, id: \.userId) { member in
                            Row(title: Text(member.displayName)) {
                                Avatar(member.displayName, hue: directory.hue(of: member.userId))
                            } trailing: {
                                if let share = rule.share(of: member.userId, among: members.count) { Text(share).fontWeight(.semibold) }
                            }
                        }
                    } footer: {
                        Text(rule.kind == .incomeProportional ? .sharingIncomeHint : .sharingFooter)
                    }
                    .listRowBackground(Color.card)
                    Section {
                        RouteLink(.sharingHistory(householdID: household.id)) { Text(.sharingHistoryTitle).frame(maxWidth: .infinity, alignment: .leading) }
                    }
                    .listRowBackground(Color.card)
                }
            }
        }
        .screenTitle(.householdSharing)
        .toolbar {
            // only the admins change it
            if let household = directory.household, directory.isAdmin(of: household.id) {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        isEditing = true
                    } label: {
                        Label {
                            Text(.sharingEdit)
                        } icon: {
                            Image(systemName: "pencil")
                        }
                    }.disabled(loader.value == nil || loader.key != AnyHashable(household.id))
                }
            }
        }
        .sheet(isPresented: $isEditing) {
            if let household = directory.household, loader.key == AnyHashable(household.id), let rule = loader.value {
                SplitSheet(household: household, rule: rule, hasUsual: false) { rule, _ in
                    guard let rule else { return }
                    _ = try await connection.write { try await $0.setHouseholdSplitRule(path: .init(householdId: household.id), body: .json(rule)).ok }
                }
                .environment(directory)
            }
        }
    }
}
