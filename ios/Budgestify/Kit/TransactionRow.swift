import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// A Transaction in a list.
struct TransactionRow: View {
    enum Subtitle {
        /// "Restaurants · Carte Visa": the day is the title of the section.
        case category
        /// "Hier · Carte Visa"
        case date
        /// "11 déc. · Revenus": the Account is the screen.
        case dateAndCategory
    }

    let transaction: API.Transaction
    var subtitle = Subtitle.category
    @Environment(Directory.self) private var directory

    var body: some View {
        let category = directory.category(transaction.categoryId)
        let isTransfer = transaction.transferId != nil
        Row(title: Text(transaction.title), subtitle: line(category, isTransfer)) {
            IconTile(isTransfer ? .transfer : category?.look ?? .noCategory)
        } trailing: {
            AmountText(movement: transaction.amount)
            if let note { Text(note).font(.footnote).foregroundStyle(.secondaryInk) }
        }
    }

    private var note: LocalizedStringResource? {
        guard subtitle == .category else { return nil }
        if transaction.personalChargeUserId != nil { return .txPersonalCharge }
        return transaction.isCategorisedAutomatically ? .txAuto : transaction.shared ? .txShared : nil
    }

    private func line(_ category: CategoryInfo?, _ isTransfer: Bool) -> Text {
        let account = directory.account(transaction.accountId)?.name
        let day = transaction.date.brief(today: directory.today)
        let name = isTransfer ? String(localized: .txTransfer) : category?.name
        func join(_ parts: String?...) -> Text { Text(parts.compactMap(\.self).joined(separator: " · ")) }
        switch subtitle {
        case .category:
            guard let name else { return Text(.txPickCategory).foregroundStyle(.accent) }
            return join(name, transaction.tags.first.map { "#\($0)" } ?? account)
        case .date: return join(day, account)
        case .dateAndCategory: return join(day, name ?? String(localized: .txNoCategory))
        }
    }
}

extension API.Transaction {
    var title: String { description.isEmpty ? merchant ?? String(localized: .txNoDescription) : description }
    var isCategorisedAutomatically: Bool { [.learned, .connector, .builtin].contains(categorySource) }
}
