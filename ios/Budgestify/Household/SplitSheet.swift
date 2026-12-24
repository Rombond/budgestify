import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Someone who can take part in a split: a Member, or a Guest of a trip.
struct Participant: Identifiable, Hashable, Sendable {
    let id: String
    let name: String
}

/// How something is split: equally, by income, or with parts typed for each one.
struct SplitSheet: View {
    enum Kind: Hashable { case usual, equal, income, free }

    let household: API.Household
    /// What is split: it shows what each one pays.
    var amount: Money?
    /// False for the Household's default itself: it follows nothing, and always counts everyone in.
    var hasUsual = true
    /// The parts of one Transaction can be typed as amounts.
    var takesAmounts = false
    /// Who paid from a trip's joint Account can be said.
    var canSetPayer = false
    let save: (API.SplitRule?, String?) async throws -> Void
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var kind: Kind
    /// Who shares it, in equal parts or by income; nil for everyone.
    @State private var included: Set<String>?
    @State private var percents: [String: String]
    @State private var typed: [String: String]
    @State private var isInAmounts: Bool
    @State private var payer: String?
    @State private var guests = Loader<[API.Guest]>()

    init(
        household: API.Household, rule: API.SplitRule?, amount: Money? = nil, paidBy: String? = nil, hasUsual: Bool = true, takesAmounts: Bool = false,
        canSetPayer: Bool = false, save: @escaping (API.SplitRule?, String?) async throws -> Void
    ) {
        self.household = household
        self.amount = amount
        self.hasUsual = hasUsual
        self.takesAmounts = takesAmounts
        self.canSetPayer = canSetPayer
        self.save = save
        _payer = State(initialValue: paidBy)
        let shares = rule?.shares ?? []
        _percents = State(initialValue: Dictionary(shares.compactMap { share in share.basisPoints.map { (share.memberId, Self.text(points: $0)) } }) { first, _ in first })
        _typed = State(initialValue: Dictionary(shares.compactMap { share in share.amount.map { (share.memberId, $0.fieldText()) } }) { first, _ in first })
        _isInAmounts = State(initialValue: rule?.kind == .exactAmounts)
        _included = State(initialValue: rule?.memberIds.flatMap { $0.isEmpty ? nil : Set($0) })
        let kind: Kind =
            switch rule?.kind {
            case .none: hasUsual ? .usual : .equal
            case .equal: .equal
            case .incomeProportional: .income
            case .fixedShares, .exactAmounts: .free
            }
        _kind = State(initialValue: kind)
    }

    private var participants: [Participant] {
        (directory.members[household.id] ?? []).map { Participant(id: $0.userId, name: $0.displayName) } + (guests.value ?? []).map { Participant(id: $0.id, name: $0.name) }
    }

    /// A Guest who is not known yet would be left out of the split.
    private var knowsEveryone: Bool { household.kind != .trip || guests.value != nil }

    var body: some View {
        let people = participants
        FormSheet(.splitTitle, canSave: knowsEveryone && isComplete, typed: percents.values.sorted() + typed.values.sorted()) {
            try await save(newRule, payer)
        } content: {
            if knowsEveryone {
                rows(people)
            } else if let failure = guests.failure {
                Section { FailureState(failure: failure, retry: readGuests).listRowBackground(Color.clear) }
            } else {
                SkeletonRows()
            }
        }
        .presentationDetents([.medium, .large])
        .onChange(of: kind) { startEqually(people) }
        .onChange(of: isInAmounts) { startEqually(people) }
        .task { if household.kind == .trip { await readGuests() } }
    }

    private func readGuests() async {
        await guests.load(connection.client) { [household] in try await $0.listGuests(path: .init(householdId: household.id)).ok.body.json }
    }

    @ViewBuilder private func rows(_ people: [Participant]) -> some View {
        Section {
            Picker(selection: $kind) {
                if hasUsual { Text(.splitUsual).tag(Kind.usual) }
                Text(people.count == 2 && included == nil ? .splitHalf : .splitEqual).tag(Kind.equal)
                if household.kind != .trip { Text(.splitIncomeShort).tag(Kind.income) }
                Text(.splitFree).tag(Kind.free)
            } label: {
                Text(.splitTitle)
            }
            .pickerStyle(.segmented)
            if kind == .free, takesAmounts {
                Picker(selection: $isInAmounts) {
                    Text(.splitKindFixedShares).tag(false)
                    Text(.splitKindExactAmounts).tag(true)
                } label: {
                    Text(.splitParts)
                }
            }
            ForEach(people) { row($0, among: people) }
        } footer: {
            footer
        }
        .listRowBackground(Color.card)
        if canSetPayer {
            Section {
                Picker(selection: $payer) {
                    Text(.splitPayerNone).tag(String?.none)
                    ForEach(people) { Text($0.name).tag(Optional($0.id)) }
                } label: {
                    Text(.detailPaidBy)
                }
            } footer: {
                Text(.splitPayerHint)
            }
            .listRowBackground(Color.card)
        }
    }

    @ViewBuilder private func row(_ person: Participant, among people: [Participant]) -> some View {
        let isIn = included?.contains(person.id) ?? true
        let name = HStack(spacing: 12) {
            Avatar(person.name, hue: directory.hue(of: person.id))
            Text(person.name)
            Spacer()
        }
        switch kind {
        case .free:
            Reflow(spacing: 12) {
                name
                PartField(name: person.name, unit: isInAmounts ? currency : "%", text: part(of: person, among: people))
            }
        case .equal, .income:
            Button {
                toggle(person, among: people)
            } label: {
                HStack(spacing: 12) {
                    name
                    if isIn { Text(share(of: person, among: people)).foregroundStyle(.secondaryInk) }
                    if hasUsual, people.count > 1 {
                        Image(systemName: isIn ? "checkmark.circle.fill" : "circle").font(.title3).foregroundStyle(isIn ? AnyShapeStyle(.accent) : AnyShapeStyle(.secondaryInk))
                    }
                }
                .contentShape(.rect)
            }
            .foregroundStyle(.primary)
            .disabled(!hasUsual || people.count < 2)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(isIn ? .isSelected : [])
        case .usual: name
        }
    }

    @ViewBuilder private var footer: some View {
        switch kind {
        case .usual: Text(.splitUsualHint(household: household.name))
        case .income: Text(.sharingIncomeHint)
        case .free where isComplete: EmptyView()
        case .free where isInAmounts:
            Text(.splitAmountTotal(total: amounts(typedTotal ?? Money(minor: 0, currency: currency)), expected: amount.map { amounts($0) } ?? "")).foregroundStyle(.danger)
        case .free: Text(.splitSum(percent: (Double(points) / 10_000).formatted(.percent.precision(.fractionLength(0...2))))).foregroundStyle(.danger)
        case .equal: EmptyView()
        }
    }

    // MARK: Who takes part

    /// At least one person pays.
    private func toggle(_ person: Participant, among people: [Participant]) {
        var chosen = included ?? Set(people.map(\.id))
        if chosen.remove(person.id) == nil { chosen.insert(person.id) }
        chosen.formIntersection(people.map(\.id))
        guard !chosen.isEmpty else { return }
        included = chosen.count == people.count ? nil : chosen
    }

    private func share(of person: Participant, among people: [Participant]) -> String {
        let count = included?.count ?? people.count
        guard kind == .equal, count > 0 else { return "" }
        if let amount, let part = amount.divided(by: count) { return amounts(part) }
        return (1 / Double(count)).formatted(.percent.precision(.fractionLength(0...1)))
    }

    // MARK: Parts typed

    private var currency: String { amount?.currency ?? household.referenceCurrency }

    /// Equal parts to start from.
    private func startEqually(_ people: [Participant]) {
        guard kind == .free, !people.isEmpty else { return }
        if isInAmounts, typed.isEmpty, let amount, let part = amount.divided(by: people.count) {
            // the first ones pay the cents left over
            let left = Int(amount.minor - part.minor * Int64(people.count))
            for (index, person) in people.enumerated() {
                typed[person.id] = (index < left ? Money.sum([part, Money(minor: 1, currency: part.currency)]) ?? part : part).fieldText()
            }
        } else if !isInAmounts, points == 0 {
            for (index, person) in people.enumerated() { percents[person.id] = Self.text(points: 10_000 / people.count + (index < 10_000 % people.count ? 1 : 0)) }
        }
    }

    /// With two people, one part gives the other.
    private func part(of person: Participant, among people: [Participant]) -> Binding<String> {
        let other = people.count == 2 ? people.first { $0.id != person.id } : nil
        return isInAmounts
            ? Binding {
                typed[person.id] ?? ""
            } set: { text in
                typed[person.id] = text
                if let other, let amount, let part = Money(typed: text, currency: currency), let left = Money.sum([amount, part.negated]), !left.isNegative {
                    typed[other.id] = left.fieldText()
                }
            }
            : Binding {
                percents[person.id] ?? ""
            } set: { text in
                percents[person.id] = text
                if let other, let points = Self.points(text), (0...10_000).contains(points) { percents[other.id] = Self.text(points: 10_000 - points) }
            }
    }

    /// "33,5" as hundredths of a percent.
    private static func points(_ text: String) -> Int? { (try? Double(text, format: .number)).map { Int(($0 * 100).rounded()) } }
    private static func text(points: Int) -> String { (Double(points) / 100).formatted(.number.precision(.fractionLength(0...2)).grouping(.never)) }

    private var points: Int { participants.reduce(0) { $0 + (Self.points(percents[$1.id] ?? "") ?? 0) } }
    private var typedParts: [(id: String, amount: Money)] {
        participants.compactMap { person in Money(typed: typed[person.id] ?? "", currency: currency).flatMap { $0.minor > 0 ? (person.id, $0) : nil } }
    }
    private var typedTotal: Money? { Money.sum(typedParts.map(\.amount)) }
    private var isComplete: Bool { kind != .free || (isInAmounts ? amount != nil && typedTotal == amount : points == 10_000) }

    private var newRule: API.SplitRule? {
        // someone who left since is not named again
        let named = included.map { chosen in participants.map(\.id).filter(chosen.contains) }.flatMap { $0.isEmpty ? nil : $0 }
        return switch kind {
        case .usual: nil
        case .equal: API.SplitRule(kind: .equal, memberIds: named)
        case .income: API.SplitRule(kind: .incomeProportional, memberIds: named)
        case .free where isInAmounts: API.SplitRule(kind: .exactAmounts, shares: typedParts.map { .init(memberId: $0.id, amount: $0.amount) })
        case .free:
            API.SplitRule(
                kind: .fixedShares,
                shares: participants.compactMap { person in Self.points(percents[person.id] ?? "").flatMap { $0 > 0 ? .init(memberId: person.id, basisPoints: $0) : nil } })
        }
    }

    private struct PartField: View {
        let name: String
        let unit: String
        @Binding var text: String

        var body: some View {
            HStack(spacing: 4) {
                TextField(text: $text, prompt: Text(verbatim: "0")) { Text(.splitPercentOf(name: name)) }.accessibilityLabel(Text(.splitPercentOf(name: name)))
                    .accessibilityLabel(Text(.splitPercentOf(name: name)))
                    .keyboardType(.decimalPad).multilineTextAlignment(.trailing).frame(minWidth: 60).fixedSize()
                Text(unit).foregroundStyle(.secondaryInk)
            }
        }
    }
}
