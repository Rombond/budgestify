import BudgestifyAPI
import BudgestifyValues
import SwiftUI

/// A purchase the bank announced and has not posted: what is known of it, and why nothing can be changed yet.
struct PendingSheet: View {
    let line: API.PendingLine
    @Environment(Directory.self) private var directory

    var body: some View {
        let category = directory.category(line.categoryId)
        NavigationStack {
            List {
                BareSection {
                    VStack(spacing: 4) {
                        IconTile(category?.look ?? .noCategory, size: 64).padding(.bottom, 8)
                        AmountText(movement: line.amount).font(.largeTitle.bold())
                        Text(line.description).font(.headline)
                    }
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: .infinity)
                    .accessibilityElement(children: .combine)
                }
                Section { Text(.txPendingAbout).font(.subheadline) }.listRowBackground(Color.card)
                Section {
                    LabeledContent {
                        Text(line.date.formatted(.dateTime.day().month(.wide).year()))
                    } label: {
                        Text(.entryDate)
                    }
                    if let account = directory.account(line.accountId) {
                        LabeledContent {
                            Text(account.name)
                        } label: {
                            Text(.entryAccount)
                        }
                    }
                    if let category {
                        LabeledContent {
                            Text(category.fullName)
                        } label: {
                            Text(.txPendingCategory)
                        }
                    }
                }
                .listRowBackground(Color.card)
            }
            .scrollContentBackground(.hidden)
            .background(.appBackground)
            .screenTitle(.txPendingTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
    }
}
