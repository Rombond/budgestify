import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The date a Due item falls, in words.
enum DueDate {
    /// "Vendredi · dans 2 jours"
    static func near(_ date: Day, today: Day) -> String {
        let days = today.days(to: date)
        let name = (2..<7).contains(days) ? capitalizedFirst(date.formatted(.dateTime.weekday(.wide))) : date.short
        return "\(name) · \(days < 0 ? String(localized: .homeDueLate) : inDays.localizedString(from: DateComponents(day: days)))"
    }

    /// "Demain", "dans 3 jours", as the system says them in each language.
    private static let inDays = {
        let formatter = RelativeDateTimeFormatter()
        formatter.dateTimeStyle = .named
        return formatter
    }()
}

/// A Due item: what it is for, when, and how much.
struct DueRow: View {
    let item: API.DueItem
    let subtitle: String
    @Environment(Directory.self) private var directory

    var body: some View {
        let charge = directory.charge(item.chargeId)
        Row(directory.category(charge?.categoryId)?.look ?? .noCategory, item.chargeName, subtitle, movement: item.amount)
    }
}
