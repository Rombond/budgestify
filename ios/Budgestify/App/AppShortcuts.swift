import AppIntents
import BudgestifyValues
import SwiftUI

/// Says what the widget shows: the last figure the app read, without opening it.
struct LeftToLiveIntent: AppIntent {
    static let title = LocalizedStringResource("intents.leftToLive", defaultValue: "Left to live")
    static let description = IntentDescription(LocalizedStringResource("intents.leftToLiveHint", defaultValue: "Says what is left to live this month."))
    /// An amount is never said on a locked device.
    static let authenticationPolicy = IntentAuthenticationPolicy.requiresAuthentication

    func perform() async throws -> some IntentResult & ProvidesDialog {
        .result(dialog: IntentDialog(await answer))
    }

    @MainActor private var answer: LocalizedStringResource {
        guard let snapshot = WidgetSnapshot.read(), let left = snapshot.leftToLive else { return .intentsNoFigures }
        let today = Day(.now, in: snapshot.timeZone.flatMap(TimeZone.init(identifier:)) ?? .current)
        guard snapshot.month == today.firstOfMonth else { return .intentsNoFigures }
        guard !snapshot.hidesAmounts else { return .intentsHidden }
        let amounts = AmountFormat(isHidden: false)
        guard !left.isNegative, let daily = left.divided(by: today.days(to: today.lastOfMonth) + 1) else { return .intentsLeftToLiveOver(amount: amounts(left.magnitude)) }
        return .intentsLeftToLiveAnswer(amount: amounts(left), daily: amounts(daily))
    }
}

/// Offered by the system without any setting. The other phrases are in `locales/<language>/app.json`, under "Siri.".
struct BudgestifyShortcuts: AppShortcutsProvider {
    static let shortcutTileColor = ShortcutTileColor.teal

    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: NewTransactionIntent(),
            phrases: ["New transaction in \(.applicationName)", "Add a transaction in \(.applicationName)", "Add an expense in \(.applicationName)"],
            shortTitle: LocalizedStringResource("intents.newTransaction", defaultValue: "New transaction"), systemImageName: "plus")
        AppShortcut(
            intent: LeftToLiveIntent(),
            phrases: ["What is left to live in \(.applicationName)", "How much can I spend with \(.applicationName)"],
            shortTitle: LocalizedStringResource("intents.leftToLive", defaultValue: "Left to live"), systemImageName: "house")
    }
}
