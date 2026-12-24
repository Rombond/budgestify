import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What opens above the app.
enum AppSheet: Identifiable, Hashable {
    case settings(SettingsRoute? = nil)
    case categorise
    case newTransaction(accountID: String? = nil, householdID: String? = nil)
    case waiting(Entry)
    case pending(API.PendingLine)
    /// Nil category: a new Cap.
    case cap(householdID: String?, categoryID: String?, amount: Money?)
    case newCharge, newAccount
    case settle(Payment)
    case invite(householdID: String)
    case newHousehold(API.HouseholdKind)
    case guest(householdID: String)
    case member(API.Household, API.Member)
    case editHousehold(API.Household)

    var id: Self { self }
}

struct SheetView: View {
    let sheet: AppSheet
    @Environment(Directory.self) private var directory

    var body: some View {
        switch sheet {
        case .settings(let route): SettingsView(path: route.map { [$0] } ?? [])
        case .categorise:
            NavigationStack { ReviewView().toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } } }
        case .newTransaction(let account, let household):
            TransactionForm(.new(TransactionDraft(today: directory.today, accountID: account ?? directory.defaultAccountID, householdID: household)), directory)
        case .pending(let line): PendingSheet(line: line)
        case .cap(let household, let category, let amount): CapForm(householdID: household, categoryID: category, cap: amount)
        case .newCharge: ChargeForm(.new, today: directory.today)
        case .newAccount: AccountForm(account: nil)
        case .settle(let payment): SettleSheet(payment: payment, today: directory.household(payment.householdID).map { directory.today(in: $0) } ?? directory.today)
        case .invite(let id): if let household = directory.household(id) { InviteSheet(household: household) }
        case .newHousehold(let kind): HouseholdForm(kind: kind)
        case .guest(let id): GuestForm(householdID: id)
        case .member(let household, let member): MemberSheet(household: household, member: member)
        case .editHousehold(let household): HouseholdForm(kind: household.kind, household: household)
        case .waiting(let entry): TransactionForm(.waiting(entry), directory)
        }
    }
}
