import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// What opens above the app.
enum AppSheet: Identifiable, Hashable {
    case settings, categorise
    case newTransaction(accountID: String?)
    case waiting(Entry)

    var id: Self { self }
}

struct SheetView: View {
    let sheet: AppSheet
    @Environment(Directory.self) private var directory

    var body: some View {
        switch sheet {
        case .settings: Text(.settingsTitle)
        case .categorise:
            NavigationStack { ReviewView().toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } } }
        case .newTransaction(let accountID): TransactionForm(.new, today: directory.today, accountID: accountID ?? directory.defaultAccountID)
        case .waiting(let entry): TransactionForm(.waiting(entry), today: directory.today, accountID: nil)
        }
    }
}
