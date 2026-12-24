import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import WidgetKit

/// Gives the widgets their figures after each reading of the server, and takes them back at sign-out.
enum WidgetFeed {
    static func update(_ connection: Connection, _ directory: Directory, _ preferences: Preferences) async {
        let today = directory.today
        let homes = directory.homes.map(\.id)
        let client = connection.client
        async let leftToLive = client.getLeftToLive(query: .init(month: today.monthText)).ok.body.json
        async let due = client.listDueItems(query: .init(from: today, to: today.adding(days: 45))).ok.body.json
        async let caps = CapSet.read(client, month: today, households: homes)
        guard let left = try? await leftToLive, let items = try? await due, let sets = try? await caps, !Task.isCancelled else { return }
        let snapshot = WidgetSnapshot(
            month: today.firstOfMonth, leftToLive: (left.together ?? left.totals).main(directory.currency)?.leftToLive,
            caps: sets.flatMap(\.report.statuses).sorted { ($0.over ? 1 : 0, $0.spent.ratio(to: $0.cap)) > ($1.over ? 1 : 0, $1.spent.ratio(to: $1.cap)) }.map { status in
                let category = directory.category(status.categoryId)
                return .init(
                    categoryID: status.categoryId, name: category?.name ?? "", look: category?.look ?? .noCategory, left: status.remaining, cap: status.cap, spent: status.spent,
                    household: directory.household(category?.householdID)?.name)
            },
            due: items.toSettle.prefix(8).map { item in
                .init(name: item.chargeName, look: directory.category(directory.charge(item.chargeId)?.categoryId)?.look ?? .noCategory, date: item.date, amount: item.amount)
                // as it is now: it may have changed while the server answered
            }, hidesAmounts: preferences.hidesAmountsOutside, timeZone: directory.timeZoneName)
        show(snapshot)
    }

    /// Right away, and without the server: amounts to hide must not wait for it.
    static func hideAmounts(_ isHidden: Bool) {
        guard var snapshot = WidgetSnapshot.read() else { return }
        snapshot.hidesAmounts = isHidden
        show(snapshot)
    }

    private static func show(_ snapshot: WidgetSnapshot) {
        guard snapshot != WidgetSnapshot.read() else { return }
        try? snapshot.write()
        WidgetCenter.shared.reloadAllTimelines()
    }

    static func clear() {
        WidgetSnapshot.delete()
        WidgetCenter.shared.reloadAllTimelines()
    }
}
