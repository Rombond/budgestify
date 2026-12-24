import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What is left of a Cap this month.
struct CapRow: View {
    let status: API.CapStatus
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let category = directory.category(status.categoryId)
        HStack(alignment: .top, spacing: 12) {
            IconTile(category?.look ?? .noCategory)
            VStack(alignment: .leading, spacing: 6) {
                let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline))
                layout {
                    Text(category?.name ?? "").fontWeight(.medium).frame(maxWidth: .infinity, alignment: .leading)
                    Text(status.left(amounts)).fontWeight(.semibold).lineLimit(typeSize.isAccessibilitySize ? nil : 1).layoutPriority(1).monospacedDigit().foregroundStyle(
                        status.over ? AnyShapeStyle(.danger) : AnyShapeStyle(.primary))
                }
                UsageBar(ratio: status.spent.ratio(to: status.cap), color: status.over ? .danger : category?.look.hue.solid ?? .accent)
                Text(.budgetCapsSpentOf(spent: amounts(status.spent), cap: amounts(status.cap))).font(.footnote).foregroundStyle(.secondaryInk)
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }
}

extension API.CapStatus {
    /// "Reste 10,00 $" or "Dépassé de 4,00 $"
    func left(_ amounts: AmountFormat) -> LocalizedStringResource {
        over ? .budgetCapsOverBy(amount: amounts(remaining.magnitude)) : .budgetCapsRemaining(amount: amounts(remaining))
    }
}

/// The Caps of one category tree: the User's own, or a Household's.
struct CapSet: Sendable, Identifiable {
    let householdID: String?
    let report: API.CapReport
    var id: String { householdID ?? "" }

    static func read(_ client: Client, month: Day, households: [String]) async throws -> [CapSet] {
        try await withThrowingTaskGroup(of: (Int, CapSet).self) { group in
            for (index, id) in ([nil] + households.map(Optional.some)).enumerated() {
                group.addTask {
                    (index, CapSet(householdID: id, report: try await client.getCapStatus(query: .init(householdId: id, month: month.monthText)).ok.body.json))
                }
            }
            var sets: [(Int, CapSet)] = []
            for try await set in group { sets.append(set) }
            return sets.sorted { $0.0 < $1.0 }.map(\.1)
        }
    }
}
