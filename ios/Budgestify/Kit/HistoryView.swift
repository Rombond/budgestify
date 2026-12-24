import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import OpenAPIRuntime
import SwiftUI

/// Who changed something, when, and what was changed.
struct HistoryView: View {
    let read: (Client) async throws -> [API.AuditEntry]
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var loader = Loader<[API.AuditEntry]>()

    var body: some View {
        NavigationStack {
            AppList(loader, read: read) { entries in
                Section {
                    if entries.isEmpty { Text(.historyEmpty).foregroundStyle(.secondaryInk) }
                    ForEach(entries, id: \.id) { entry in
                        let when = entry.at.formatted(date: .abbreviated, time: .shortened)
                        VStack(alignment: .leading, spacing: 8) {
                            Row(
                                title: Text(entry.action.title),
                                subtitle: Text(directory.name(of: entry.actorId).map { .detailBySomeone(name: $0, when: when) } ?? .detailBySystem(when: when))
                            ) {
                                EmptyView()
                            } trailing: {
                                EmptyView()
                            }
                            ForEach(entry.changes(directory, amounts), id: \.field) { ChangeLine(change: $0) }
                        }
                        .accessibilityElement(children: .combine)
                    }
                }
                .listRowBackground(Color.card)
            }
            .screenTitle(.detailHistory)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
    }
}

private struct ChangeLine: View {
    let change: API.AuditEntry.Change
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
        layout {
            Text(change.title).foregroundStyle(.secondaryInk).frame(maxWidth: .infinity, alignment: .leading)
            VStack(alignment: typeSize.isAccessibilitySize ? .leading : .trailing, spacing: 0) {
                if let before = change.before {
                    Text(before).strikethrough().foregroundStyle(.secondaryInk).accessibilityLabel(Text(.historyWas(value: before)))
                }
                if let after = change.after { Text(after) }
            }
            .multilineTextAlignment(typeSize.isAccessibilitySize ? .leading : .trailing)
        }
        .font(.footnote)
    }
}

extension API.AuditEntry {
    struct Change {
        let field: String
        let title: LocalizedStringResource
        var before: String?
        var after: String?
    }

    /// What differs between the two snapshots, in words. A deletion only says who and when.
    fileprivate func changes(_ directory: Directory, _ amounts: AmountFormat) -> [Change] {
        guard action != .delete else { return [] }
        let old = Snapshot(values: before?.value ?? [:], directory: directory, amounts: amounts)
        let new = Snapshot(values: after?.value ?? [:], directory: directory, amounts: amounts)
        // skipping or matching a Due item says which one, the rest of it did not change
        let isDue = [.match, .unmatch, .skip, .unskip].contains(action)
        return Snapshot.fields.compactMap { field, title in
            if isDue { return field == "date" ? (new.text(field) ?? old.text(field)).map { Change(field: field, title: title, after: $0) } : nil }
            let change = Change(field: field, title: title, before: old.text(field), after: new.text(field))
            return change.before == change.after ? nil : change
        }
    }
}

/// One side of a change: the row as it was, in the server's own fields.
private struct Snapshot {
    let values: [String: (any Sendable)?]
    let directory: Directory
    let amounts: AmountFormat

    static let fields: [(String, LocalizedStringResource)] = [
        ("name", .historyFieldName), ("accountId", .historyFieldAccountId), ("amount", .historyFieldAmount), ("openingBalance", .historyFieldOpeningBalance),
        ("date", .historyFieldDate), ("description", .historyFieldDescription), ("categoryId", .historyFieldCategoryId),
        ("householdId", .historyFieldHouseholdId), ("ownerUserId", .historyFieldOwner), ("personalChargeUserId", .historyFieldPersonalChargeUserId),
        ("tags", .historyFieldTags), ("note", .historyFieldNote), ("every", .chargeFormRepeat), ("dayMode", .historyFieldDayMode),
        ("start", .historyFieldStart), ("end", .historyFieldEnd), ("graceDays", .historyFieldGraceDays), ("setAside", .historyFieldSetAside),
        ("provisionFrom", .historyFieldProvisionFrom), ("archived", .historyFieldArchived),
    ]

    func text(_ field: String) -> String? {
        guard let value = values[field] ?? nil else { return nil }
        switch field {
        case "amount", "openingBalance":
            guard let money = value as? [String: (any Sendable)?], let currency = money["currency"] as? String, let minor = (money["minor"] ?? nil).flatMap({ Int64("\($0)") })
            else { return nil }
            return amounts(Money(minor: minor, currency: currency))
        case "date", "start", "end", "provisionFrom": return (value as? String).flatMap { Day($0) }?.formatted(.dateTime.day().month(.abbreviated).year())
        case "accountId": return directory.account(value as? String)?.name
        case "householdId": return directory.household(value as? String)?.name
        case "categoryId": return directory.category(value as? String)?.fullName
        case "ownerUserId", "personalChargeUserId": return directory.name(of: value as? String)
        case "tags": return (value as? [(any Sendable)?])?.compactMap { $0 as? String }.formatted(.list(type: .and)).nonEmpty
        case "every":
            guard let every = Int("\(value)"), let unit = (values["unit"] as? String).flatMap(API.Schedule.UnitPayload.init) else { return nil }
            return API.Schedule(every: every, unit: unit, start: Day.distantPast).pace
        case "dayMode":
            return switch (value as? String).flatMap(API.Schedule.DayModePayload.init) {
            case .lastDay: String(localized: .scheduleLastDay)
            case .lastBusinessDay: String(localized: .scheduleLastBusinessDay)
            default: nil
            }
        case "archived", "setAside": return value as? Bool == true ? String(localized: .historyYes) : nil
        default: return "\(value)".nonEmpty
        }
    }
}

extension String {
    fileprivate var nonEmpty: String? { isEmpty ? nil : self }
}

extension API.AuditEntry.ActionPayload {
    var title: LocalizedStringResource {
        switch self {
        case .create: .detailCreated
        case .update: .detailChanged
        case .delete: .detailDeleted
        case .match: .historyActionMatch
        case .unmatch: .historyActionUnmatch
        case .skip: .historyActionSkip
        case .unskip: .historyActionUnskip
        }
    }
}
