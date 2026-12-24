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
    /// Nil follows the Household's default; nothing to follow when it is the default being changed.
    let amount: Money?
    let hasUsual: Bool
    let save: (API.SplitRule?, String?) async throws -> Void
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var kind: Kind
    @State private var parts: [String: String]
    @State private var payer: String?
    @State private var guests = Loader<[API.Guest]>()
    private let rule: API.SplitRule?

    init(
        household: API.Household, rule: API.SplitRule?, amount: Money? = nil, paidBy: String? = nil, hasUsual: Bool = true,
        save: @escaping (API.SplitRule?, String?) async throws -> Void
    ) {
        self.household = household
        self.rule = rule
        self.amount = amount
        self.hasUsual = hasUsual
        self.save = save
        _payer = State(initialValue: paidBy)
        var parts: [String: String] = [:]
        for share in rule?.shares ?? [] {
            let ratio = share.basisPoints.map { Double($0) / 100 } ?? amount.flatMap { whole in share.amount.map { $0.ratio(to: whole) * 100 } } ?? 0
            parts[share.memberId] = ratio.formatted(.number.precision(.fractionLength(0...2)).grouping(.never))
        }
        _parts = State(initialValue: parts)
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

    var body: some View {
        let people = participants
        FormSheet(.splitTitle, canSave: kind != .free || total == 10_000) {
            try await save(newRule, payer)
        } content: {
            Section {
                Picker(selection: $kind) {
                    if hasUsual { Text(.splitUsual).tag(Kind.usual) }
                    Text(people.count == 2 ? .splitHalf : .splitEqual).tag(Kind.equal)
                    if household.kind != .trip { Text(.splitIncomeShort).tag(Kind.income) }
                    Text(.splitFree).tag(Kind.free)
                } label: {
                    Text(.splitTitle)
                }
                .pickerStyle(.segmented)
                ForEach(people) { person in
                    HStack(spacing: 12) {
                        Avatar(person.name, hue: directory.hue(of: person.id))
                        Text(person.name)
                        Spacer()
                        if kind == .free {
                            PartField(name: person.name, text: part(of: person, among: people))
                        } else {
                            Text(share(of: person, among: people)).foregroundStyle(.secondaryInk)
                        }
                    }
                }
            } footer: {
                footer
            }
            .listRowBackground(Color.card)
            if household.kind == .trip, hasUsual {
                Section {
                    Picker(selection: $payer) {
                        Text(.splitAutomaticPayer).tag(String?.none)
                        ForEach(people) { Text($0.name).tag(Optional($0.id)) }
                    } label: {
                        Text(.detailPaidBy)
                    }
                    .listRowBackground(Color.card)
                }
            }
        }
        .presentationDetents([.medium, .large])
        .onChange(of: kind) {
            // equal parts to start from
            guard kind == .free, total == 0, !people.isEmpty else { return }
            for (index, person) in people.enumerated() {
                let points = 10_000 / people.count + (index < 10_000 % people.count ? 1 : 0)
                parts[person.id] = (Double(points) / 100).formatted(.number.precision(.fractionLength(0...2)).grouping(.never))
            }
        }
        .task {
            guard household.kind == .trip else { return }
            await guests.load(connection.client) { [household] in try await $0.listGuests(path: .init(householdId: household.id)).ok.body.json }
        }
    }

    @ViewBuilder private var footer: some View {
        switch kind {
        case .usual: Text(.splitUsualHint(household: household.name))
        case .income: Text(.sharingIncomeHint)
        case .free where total != 10_000: Text(.splitSum(percent: (Double(total) / 10_000).formatted(.percent.precision(.fractionLength(0...2))))).foregroundStyle(.danger)
        case .equal, .free: EmptyView()
        }
    }

    private func share(of person: Participant, among people: [Participant]) -> String {
        guard kind == .equal, !people.isEmpty else { return "" }
        if let amount, let part = amount.divided(by: people.count) { return amounts(part) }
        return (1 / Double(people.count)).formatted(.percent.precision(.fractionLength(0...1)))
    }

    /// With two people, one part gives the other.
    private func part(of person: Participant, among people: [Participant]) -> Binding<String> {
        Binding {
            parts[person.id] ?? ""
        } set: { text in
            parts[person.id] = text
            if people.count == 2, let points = Self.points(text), (0...10_000).contains(points), let other = people.first(where: { $0.id != person.id }) {
                parts[other.id] = (Double(10_000 - points) / 100).formatted(.number.precision(.fractionLength(0...2)).grouping(.never))
            }
        }
    }

    /// "33,5" as hundredths of a percent.
    private static func points(_ text: String) -> Int? {
        (try? Double(text, format: .number)).map { Int(($0 * 100).rounded()) }
    }

    private var total: Int { participants.reduce(0) { $0 + (Self.points(parts[$1.id] ?? "") ?? 0) } }

    private var newRule: API.SplitRule? {
        switch kind {
        case .usual: nil
        case .equal: API.SplitRule(kind: .equal, memberIds: rule?.kind == .equal ? rule?.memberIds : nil)
        case .income: API.SplitRule(kind: .incomeProportional, memberIds: rule?.kind == .incomeProportional ? rule?.memberIds : nil)
        case .free:
            API.SplitRule(
                kind: .fixedShares,
                shares: participants.compactMap { person in Self.points(parts[person.id] ?? "").flatMap { $0 > 0 ? .init(memberId: person.id, basisPoints: $0) : nil } })
        }
    }

    private struct PartField: View {
        let name: String
        @Binding var text: String

        var body: some View {
            HStack(spacing: 4) {
                TextField(text: $text, prompt: Text(verbatim: "0")) { Text(.splitPercentOf(name: name)) }
                    .accessibilityLabel(Text(.splitPercentOf(name: name)))
                    .keyboardType(.decimalPad).multilineTextAlignment(.trailing).frame(minWidth: 60).fixedSize()
                Text(verbatim: "%").foregroundStyle(.secondaryInk)
            }
        }
    }
}
