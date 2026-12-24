import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What a Categorisation rule looks for and does, while it is typed.
private struct RuleDraft: Hashable {
    struct Conditions: Hashable {
        var contains = ""
        var startsWith = ""
        var merchant = ""
        var accountID: String?
        var sign = API.RuleSign.any
        var min = ""
        var max = ""
        var currency: String
    }

    var name = ""
    var conditions: Conditions
    var categoryID: String?
    /// The Household it also shares the line with.
    var shareWith: String?
    var chargeID: String?
}

extension RuleDraft {
    init(_ rule: API.CategorisationRule, currency: String) {
        name = rule.name
        conditions = Conditions(
            contains: rule.contains ?? "", startsWith: rule.startsWith ?? "", merchant: rule.merchantKey ?? "", accountID: rule.accountId, sign: rule.sign,
            min: rule.amountMin?.fieldText() ?? "", max: rule.amountMax?.fieldText() ?? "", currency: (rule.amountMin ?? rule.amountMax)?.currency ?? currency)
        categoryID = rule.categoryId
        shareWith = rule.shareWithHouseholdId
        chargeID = rule.chargeId
    }

    /// Lines like this one.
    init(like line: API.Transaction) {
        conditions = Conditions(sign: line.amount.isNegative ? .out : ._in, currency: line.amount.currency)
        // the Merchant holds however the bank writes it
        if let merchant = line.merchantKey { conditions.merchant = merchant } else { conditions.contains = line.description }
        categoryID = line.categoryId
        name = line.merchant ?? line.description
    }
}

extension RuleDraft.Conditions {
    private static func clean(_ text: String) -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespaces)
        return trimmed.isEmpty ? nil : trimmed
    }

    var text: String? { Self.clean(contains) }
    var start: String? { Self.clean(startsWith) }
    var merchantKey: String? { Self.clean(merchant) }
    var least: Money? { Self.clean(min).flatMap { Money(typed: $0, currency: currency) } }
    var most: Money? { Self.clean(max).flatMap { Money(typed: $0, currency: currency) } }

    /// Amounts that can be read, not negative, the smallest first.
    var hasGoodAmounts: Bool {
        guard (Self.clean(min) == nil) == (least == nil), (Self.clean(max) == nil) == (most == nil) else { return false }
        guard least?.isNegative != true, most?.isNegative != true else { return false }
        guard let least, let most else { return true }
        return least.minor <= most.minor
    }

    /// The direction alone is not one.
    var isEmpty: Bool { text == nil && start == nil && merchantKey == nil && accountID == nil && least == nil && most == nil }
    var hasMore: Bool { start != nil || accountID != nil || least != nil || most != nil }
}

/// A Categorisation rule: what it looks for, what it matches today, and what it does.
struct RuleForm: View {
    let rule: API.CategorisationRule?
    let householdID: String?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var draft: RuleDraft
    @State private var showsMore: Bool
    @State private var picksCategory = false
    @State private var asksToDelete = false
    @State private var submitter = Submitter()
    /// What the conditions match today.
    @State private var preview = Loader<API.CategorisationRulePreview>()

    init(rule: API.CategorisationRule?, householdID: String?, currency: String) {
        self.rule = rule
        self.householdID = householdID
        let draft = rule.map { RuleDraft($0, currency: currency) } ?? RuleDraft(conditions: .init(currency: currency))
        _draft = State(initialValue: draft)
        _showsMore = State(initialValue: draft.conditions.hasMore)
    }

    init(like line: API.Transaction) {
        rule = nil
        householdID = line.householdId
        _draft = State(initialValue: RuleDraft(like: line))
        _showsMore = State(initialValue: false)
    }

    var body: some View {
        let conditions = draft.conditions
        let isReady = !conditions.isEmpty && conditions.hasGoodAmounts
        FormSheet(
            rule == nil ? .rulesNew : .ruleTitle, canSave: isReady && draft.categoryID != nil,
            typed: [draft.name, conditions.contains, conditions.startsWith, conditions.merchant, conditions.min, conditions.max], save: save
        ) {
            Section {
                field(.ruleMerchant, $draft.conditions.merchant)
                field(.ruleContains, $draft.conditions.contains)
                Picker(selection: $draft.conditions.sign) {
                    Text(.ruleAnyDirection).tag(API.RuleSign.any)
                    Text(.rulesSignOut).tag(API.RuleSign.out)
                    Text(.rulesSignIn).tag(API.RuleSign._in)
                } label: {
                    Text(.ruleDirection)
                }
                DisclosureGroup(isExpanded: $showsMore) {
                    more
                } label: {
                    Text(.ruleMore)
                }
            } header: {
                GroupTitle(title: String(localized: .ruleIf))
            } footer: {
                if !conditions.hasGoodAmounts { Text(.ruleBadAmounts).foregroundStyle(.danger) }
            }
            .listRowBackground(Color.card)
            if isReady, preview.key == AnyHashable(conditions), let found = preview.value { matches(found) }
            Section {
                actions
            } header: {
                GroupTitle(title: String(localized: .rulesAction))
            }.listRowBackground(Color.card)
            Section {
                TextField(text: $draft.name, prompt: Text(fallbackName ?? String(localized: .ruleName))) { Text(.ruleName) }.accessibilityLabel(Text(.ruleName))
            } header: {
                GroupTitle(title: String(localized: .ruleName))
            }
            .listRowBackground(Color.card)
            if let rule { deletion(rule) }
        }
        .failureAlert(submitter)
        .task(id: conditions) {
            // the server is asked once the typing stops
            try? await Task.sleep(for: .milliseconds(500))
            guard isReady, !Task.isCancelled else { return }
            await preview.open(connection.client, key: conditions) { [householdID] in
                try await $0.previewCategorisationRule(
                    body: .json(
                        .init(
                            householdId: householdID, contains: conditions.text, startsWith: conditions.start, merchantKey: conditions.merchantKey, accountId: conditions.accountID,
                            sign: conditions.sign, amountMin: conditions.least, amountMax: conditions.most))
                ).ok.body.json
            }
        }
        .sheet(isPresented: $picksCategory) {
            CategoryPicker(
                treeID: householdID ?? draft.shareWith, isIncome: directory.category(draft.categoryID)?.isIncome ?? (conditions.sign == ._in), hasBothKinds: true,
                selected: draft.categoryID
            ) { draft.categoryID = $0 }
            .environment(directory)
        }
    }

    // MARK: Sections

    @ViewBuilder private var more: some View {
        field(.ruleStarts, $draft.conditions.startsWith)
        Picker(selection: $draft.conditions.accountID) {
            Text(.rulesAnyAccount).tag(String?.none)
            ForEach(accounts, id: \.id) { Text($0.name).tag(Optional($0.id)) }
        } label: {
            Text(.rulesFieldAccount)
        }
        field(.rulesFieldAmountMin, $draft.conditions.min, isAmount: true)
        field(.rulesFieldAmountMax, $draft.conditions.max, isAmount: true)
        if draft.conditions.least != nil || draft.conditions.most != nil { CurrencyPicker(title: .rulesFieldCurrency, currency: $draft.conditions.currency) }
    }

    private func field(_ title: LocalizedStringResource, _ text: Binding<String>, isAmount: Bool = false) -> some View {
        Reflow {
            Text(title).accessibilityHidden(true)
            Spacer(minLength: 0)
            TextField(text: text, prompt: Text(isAmount ? .ruleNoLimit : .ruleNoText)) { Text(title) }
                .accessibilityLabel(Text(title))
                .keyboardType(isAmount ? .decimalPad : .default)
                .autocorrectionDisabled()
                .multilineTextAlignment(.trailing)
        }
    }

    private func matches(_ found: API.CategorisationRulePreview) -> some View {
        Section {
            ForEach(found.samples.prefix(3), id: \.id) { TransactionRow(transaction: $0, subtitle: .date) }
        } header: {
            GroupTitle(title: String(localized: .rulesPreviewMatches(count: found.matches)))
        } footer: {
            VStack(alignment: .leading, spacing: 2) {
                if found.matches > 0 { Text(.rulePreviewWithout(count: found.uncategorised)) }
                if found.truncated == true { Text(.rulesPreviewTruncated) }
            }
        }
        .listRowBackground(Color.card)
    }

    @ViewBuilder private var actions: some View {
        Button {
            picksCategory = true
        } label: {
            FieldRow(title: .ruleThen, value: directory.category(draft.categoryID)?.fullName ?? String(localized: .actionChoose))
        }.foregroundStyle(.primary)
        if householdID == nil, !directory.homes.isEmpty || draft.shareWith != nil {
            Picker(selection: $draft.shareWith) {
                Text(.rulesShareNo).tag(String?.none)
                ForEach(directory.households.filter { !$0.archived || $0.id == draft.shareWith }, id: \.id) { Text(.txSelectShareWith(household: $0.name)).tag(Optional($0.id)) }
            } label: {
                Text(.rulesFieldShare)
            }
            // the category is one of where the line goes
            .onChange(of: draft.shareWith) { if directory.category(draft.categoryID)?.householdID != draft.shareWith { draft.categoryID = nil } }
        }
        let charges = directory.charges.filter { $0.id == draft.chargeID || !$0.archived && ($0.shared ? $0.householdId : nil) == householdID }
        if draft.shareWith == nil, !charges.isEmpty {
            Picker(selection: $draft.chargeID) {
                Text(.ruleNoCharge).tag(String?.none)
                ForEach(charges, id: \.id) { Text($0.name).tag(Optional($0.id)) }
            } label: {
                Text(.ruleCharge)
            }
        }
    }

    private func deletion(_ rule: API.CategorisationRule) -> some View {
        Section {
            Button(role: .destructive) {
                asksToDelete = true
            } label: {
                Text(.rulesDelete).frame(maxWidth: .infinity)
            }
            .tint(.danger)
            .confirmationDialog(Text(.rulesConfirmDelete), isPresented: $asksToDelete, titleVisibility: .visible) {
                Button(role: .destructive) {
                    delete(rule)
                } label: {
                    Text(.rulesDelete)
                }
            }
        }
        .listRowBackground(Color.card)
    }

    /// Those it can name: the User's own, or the joint ones of its Household.
    private var accounts: [API.Account] {
        directory.accounts.filter { $0.id == draft.conditions.accountID || !$0.archived && $0.householdId == householdID }
    }

    // MARK: Saving

    private var fallbackName: String? { draft.conditions.merchantKey ?? draft.conditions.text ?? draft.conditions.start }

    private func save() async throws {
        guard let categoryID = draft.categoryID else { return }
        let conditions = draft.conditions
        let typed = draft.name.trimmingCharacters(in: .whitespaces)
        let account = directory.account(conditions.accountID)?.name
        let input = API.CategorisationRuleInput(
            householdId: householdID, name: typed.isEmpty ? fallbackName ?? account ?? directory.category(categoryID)?.name ?? "" : typed, contains: conditions.text,
            startsWith: conditions.start, merchantKey: conditions.merchantKey, accountId: conditions.accountID, sign: conditions.sign, amountMin: conditions.least,
            amountMax: conditions.most, categoryId: categoryID, shareWithHouseholdId: draft.shareWith, chargeId: draft.shareWith == nil ? draft.chargeID : nil)
        _ = try await connection.write { [rule] client in
            if let rule {
                _ = try await client.updateCategorisationRule(path: .init(ruleId: rule.id), body: .json(input)).ok
            } else {
                _ = try await client.createCategorisationRule(body: .json(input)).created
            }
        }
    }

    private func delete(_ rule: API.CategorisationRule) {
        Task {
            if await submitter.run({ _ = try await connection.write { try await $0.deleteCategorisationRule(path: .init(ruleId: rule.id)).noContent } }) { dismiss() }
        }
    }
}
