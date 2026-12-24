import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

typealias Projection = Operations.GetAccountProjection.Output.Ok.Body.JsonPayload

/// What the Account should hold over the next weeks, from the Due items planned on it.
struct ProjectionSection: View {
    let projection: Projection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts

    var body: some View {
        let low = projection.lowest
        Section {
            VStack(alignment: .leading, spacing: 4) {
                Text(.projectionLowest(amount: amounts(low.balance), date: low.date.short)).font(.body.weight(.medium))
                    .foregroundStyle(low.balance.isNegative ? AnyShapeStyle(.danger) : AnyShapeStyle(.primary))
                Text(.projectionHint).font(.footnote).foregroundStyle(.secondaryInk)
            }
            ForEach(projection.items.prefix(5), id: \.self) { item in
                RouteLink(.charge(id: item.chargeId), hasChevron: false) { DueRow(item: item, subtitle: DueDate.near(item.date, today: directory.today)) }
            }
        } header: {
            SectionTitle(.projectionTitle)
        } footer: {
            VStack(alignment: .leading) {
                if projection.notIncluded > 0 { Text(.projectionNotIncluded(count: projection.notIncluded)) }
                if projection.overdue > 0 { Text(.projectionOverdue(count: projection.overdue)) }
            }
        }
        .listRowBackground(Color.card)
    }
}

/// What the bank says the Account holds, and how to agree with it again.
struct BankBalanceSection: View {
    let account: API.Account
    let align: () -> Void
    @Environment(\.amounts) private var amounts

    var body: some View {
        if let bank = account.bankBalance, let date = account.bankBalanceAsOf {
            Section {
                LabeledContent {
                    AmountText(bank)
                } label: {
                    Text(.accountBankSays)
                    Text(date.formatted(.relative(presentation: .named)))
                }
                if account.historyLoading == true {
                    Text(.accountsDriftLoading).font(.footnote).foregroundStyle(.secondaryInk)
                } else if let drift = account.drift, !drift.isZero {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(account.driftPersistent == true ? .accountsDriftTitle : .accountsDriftTitleSoft).font(.body.weight(.medium))
                        Text(.accountsDriftBody(bank: amounts(bank), ledger: amounts(account.balance), drift: amounts(drift))).font(.footnote).foregroundStyle(.secondaryInk)
                        if let opening = account.alignOpeningBalance, opening != account.openingBalance {
                            Text(.accountsDriftExplain(opening: amounts(opening))).font(.footnote).foregroundStyle(.secondaryInk)
                        } else {
                            Text(.accountsDriftRecentTyped).font(.footnote).foregroundStyle(.secondaryInk)
                        }
                    }
                    if let opening = account.alignOpeningBalance, opening != account.openingBalance {
                        Button(action: align) { Text(.accountsDriftAlign) }
                    }
                }
            }
            .listRowBackground(Color.card)
        }
    }
}

/// Gives an Account to a Household, or takes it back. Its lines follow it: the screen says who will see what.
struct AccountMoveSheet: View {
    let account: API.Account
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var householdID: String?
    @State private var understands = false

    private var targets: [API.Household] { directory.homes.filter { directory.isAdmin(of: $0.id) } }

    var body: some View {
        let household = directory.household(account.householdId ?? householdID)
        let name = household?.name ?? ""
        let isLeaving = account.householdId != nil
        FormSheet(isLeaving ? .accountsMoveConfirmOut : .accountsMoveConfirmIn, canSave: understands && household != nil) {
            _ = try await connection.write { [id = account.id, target = isLeaving ? nil : householdID] in
                try await $0.moveAccount(path: .init(accountId: id), body: .json(.init(householdId: target))).ok
            }
        } content: {
            Section {
                if !isLeaving, targets.count > 1 {
                    Picker(selection: $householdID) {
                        ForEach(targets, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                    } label: {
                        Text(.accountsMoveHousehold)
                    }
                }
                Text(isLeaving ? .accountsMoveConfirmOutTitle(name: account.name) : .accountsMoveConfirmInTitle(name: account.name, household: name)).font(.headline)
                if isLeaving {
                    point("eye.slash", .accountsMoveOut1(household: name))
                    point("chart.pie", .accountsMoveOut2)
                    point("tag", .accountsMoveOut3)
                } else {
                    point("eye", .accountsMoveIn1(household: name))
                    point("person.2", .accountsMoveIn2)
                    point("tag", .accountsMoveIn3)
                }
            } footer: {
                Text(.accountsMoveBlockers)
            }
            .listRowBackground(Color.card)
            Section { Toggle(isOn: $understands) { Text(.accountsMoveUnderstood) }.listRowBackground(Color.card) }
        }
        .onAppear { householdID = targets.first?.id }
    }

    private func point(_ symbol: String, _ text: LocalizedStringResource) -> some View {
        Label {
            Text(text).font(.subheadline)
        } icon: {
            Image(systemName: symbol).foregroundStyle(.accent)
        }
    }
}

extension Directory {
    /// The Caps of a Household are set by its admins.
    func canSetCaps(in householdID: String?) -> Bool { householdID.map(isAdmin) ?? true }

    func isAdmin(of householdID: String) -> Bool { members[householdID]?.contains { $0.userId == me?.id && $0.role == .admin } == true }

    /// A joint Account is changed by the admins of its Household only (ADR 0004).
    func canEdit(_ account: API.Account) -> Bool { account.householdId.map(isAdmin) ?? (account.ownerUserId == me?.id) }

    /// Whether the User may give this Account to a Household, or take it back from one.
    func canMove(_ account: API.Account) -> Bool { canEdit(account) && (account.householdId != nil || homes.contains { isAdmin(of: $0.id) }) }
}
