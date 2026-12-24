import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// How the Household splits its Shared charges when nothing else is said.
struct SharingView: View {
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<API.SplitRule>()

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
                }
            }
        }
        .screenTitle(.householdSharing)
    }
}
