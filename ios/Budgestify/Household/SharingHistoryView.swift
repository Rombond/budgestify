import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import OpenAPIRuntime
import SwiftUI

/// What changed in the sharing of a Household: its default Split rule, the split of a line, the payments.
struct SharingHistoryView: View {
    private struct Content: Sendable {
        let entries: [API.AuditEntry]
        /// Members, Guests and those who left, as the balances name them.
        let names: [String: String]
    }

    let householdID: String
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var loader = Loader<Content>()

    var body: some View {
        AppList(loader, key: householdID) { [householdID] client in
            async let entries = client.getSharingHistory(path: .init(householdId: householdID)).ok.body.json
            async let balances = client.getBalances(path: .init(householdId: householdID)).ok.body.json
            return try await Content(entries: entries, names: Dictionary(balances.members.map { ($0.memberId, $0.name) }) { first, _ in first })
        } content: { content in
            Section {
                if content.entries.isEmpty { Text(.historyEmpty).foregroundStyle(.secondaryInk) }
                ForEach(content.entries, id: \.id) { entry in
                    let change = SharingChange(entry)
                    if case .line(let transaction, _, _, _) = change {
                        RouteLink(.transaction(id: transaction)) { row(entry, change, content.names) }
                    } else {
                        row(entry, change, content.names)
                    }
                }
            }
            .listRowBackground(Color.card)
        }
        .screenTitle(.sharingHistoryTitle)
    }

    private func row(_ entry: API.AuditEntry, _ change: SharingChange, _ names: [String: String]) -> some View {
        let when = entry.at.formatted(date: .abbreviated, time: .shortened)
        let author = entry.actorId.map { name($0, names) }
        return VStack(alignment: .leading, spacing: 2) {
            Text(title(change, names))
            if let detail = detail(change, names) { Text(detail).font(.subheadline).foregroundStyle(.secondaryInk) }
            Text(author.map { .detailBySomeone(name: $0, when: when) } ?? .detailBySystem(when: when)).font(.footnote).foregroundStyle(.secondaryInk)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private func name(_ id: String, _ names: [String: String]) -> String { names[id] ?? directory.name(of: id) ?? String(localized: .splitFormer) }

    private func title(_ change: SharingChange, _ names: [String: String]) -> LocalizedStringResource {
        switch change {
        case .defaultRule(let start, _): return .sharingHistoryDefaultFrom(date: start.formatted(.dateTime.day().month(.abbreviated).year()))
        case .line: return .sharingHistoryLine
        case .payment(let from, let to, let amount, let status):
            let (from, to, amount) = (name(from, names), name(to, names), amounts(amount))
            return switch status {
            case .paid: .sharingHistorySettlementPaid(from: from, to: to, amount: amount)
            case .confirmed: .sharingHistorySettlementConfirmed(from: from, to: to, amount: amount)
            case .cancelled: .sharingHistorySettlementCancelled(from: from, to: to, amount: amount)
            }
        case .unknown: return .sharingHistoryHidden
        }
    }

    private func detail(_ change: SharingChange, _ names: [String: String]) -> String? {
        switch change {
        case .defaultRule(_, let rule): return rule.map { text($0, names) }
        case .line(_, let rule, let payer, let isCleared):
            if isCleared { return String(localized: .sharingHistoryCleared) }
            let parts = [rule.map { text($0, names) }, payer.map { String(localized: .sharingHistoryPaidBy(name: name($0, names))) }].compactMap(\.self)
            return parts.isEmpty ? String(localized: .sharingHistoryCleared) : parts.joined(separator: " · ")
        case .payment, .unknown: return nil
        }
    }

    /// The rule with who takes part and for how much.
    private func text(_ rule: SharingChange.Rule, _ names: [String: String]) -> String {
        switch rule {
        case .equal(let members):
            members.isEmpty
                ? String(localized: .splitEqual) : String(localized: .sharingHistoryEqualAmong(names: members.map { name($0, names) }.formatted(.list(type: .and))))
        case .income: String(localized: .splitIncome)
        case .shares(let shares):
            shares.map { "\(name($0.member, names)) \(($0.part).formatted(.percent.precision(.fractionLength(0...2))))" }.formatted(.list(type: .and, width: .narrow))
        case .amounts(let shares): shares.map { "\(name($0.member, names)) \(amounts($0.amount))" }.formatted(.list(type: .and, width: .narrow))
        }
    }
}

/// An entry of the history, read from its snapshots: free JSON, which may be hidden from the User.
private enum SharingChange {
    enum Rule {
        case equal([String]), income
        case shares([(member: String, part: Double)])
        case amounts([(member: String, amount: Money)])
    }

    case defaultRule(from: Day, rule: Rule?)
    /// Of one Transaction; cleared: the default applies again.
    case line(transaction: String, rule: Rule?, payer: String?, isCleared: Bool)
    case payment(from: String, to: String, amount: Money, status: API.SettlementStatus)
    case unknown

    init(_ entry: API.AuditEntry) {
        let after = entry.after?.value
        let values = after ?? entry.before?.value ?? [:]
        self =
            switch values.text("subject") {
            case "default_rule":
                values.text("effectiveFrom").flatMap { Day($0) }.map { .defaultRule(from: $0, rule: Rule(values["rule"] ?? nil)) } ?? .unknown
            case "transaction":
                values.text("transactionId").map {
                    .line(transaction: $0, rule: Rule(values["rule"] ?? nil), payer: values.text("paidByMemberId"), isCleared: after == nil)
                } ?? .unknown
            case "settlement":
                if let from = values.text("from"), let to = values.text("to"), let amount = Money(stored: values["amount"] ?? nil),
                    let status = values.text("status").flatMap(API.SettlementStatus.init)
                {
                    .payment(from: from, to: to, amount: amount, status: status)
                } else {
                    .unknown
                }
            default: .unknown
            }
    }
}

extension SharingChange.Rule {
    fileprivate init?(_ stored: (any Sendable)?) {
        guard let rule = stored as? [String: (any Sendable)?] else { return nil }
        let shares = ((rule["shares"] ?? nil) as? [(any Sendable)?] ?? []).compactMap { $0 as? [String: (any Sendable)?] }
        switch rule.text("kind") {
        case "equal": self = .equal(((rule["memberIds"] ?? nil) as? [(any Sendable)?] ?? []).compactMap { $0 as? String })
        case "income_proportional": self = .income
        case "fixed_shares":
            self = .shares(shares.compactMap { share in share.text("member").flatMap { member in share.text("bp").flatMap(Double.init).map { (member, $0 / 10000) } } })
        case "exact_amounts": self = .amounts(shares.compactMap { share in share.text("member").flatMap { member in Money(stored: share).map { (member, $0) } } })
        default: return nil
        }
    }
}

extension [String: (any Sendable)?] {
    /// A value as text; nil when it is absent or empty.
    fileprivate func text(_ key: String) -> String? {
        guard let value = self[key] ?? nil else { return nil }
        let text = "\(value)"
        return text.isEmpty ? nil : text
    }
}

extension Money {
    /// An amount of a snapshot: `{"minor": 57840, "currency": "CAD"}`.
    fileprivate init?(stored: (any Sendable)?) {
        guard let values = stored as? [String: (any Sendable)?], let minor = values.text("minor").flatMap({ Int64($0) }), let currency = values.text("currency") else { return nil }
        self.init(minor: minor, currency: currency)
    }
}
