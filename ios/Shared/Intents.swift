import AppIntents
import BudgestifyValues
import SwiftUI

/// What was asked from outside the app: Siri, Shortcuts, the Action button, Control Center.
@Observable @MainActor
final class Doorway {
    static let shared = Doorway()
    /// A new Transaction is to be typed, as soon as the app can show the form.
    var isAsked = false
}

struct NewTransactionIntent: AppIntent {
    static let title = LocalizedStringResource("intents.newTransaction", defaultValue: "New transaction")
    static let description = IntentDescription(LocalizedStringResource("intents.newTransactionHint", defaultValue: "Opens the entry form."))
    static let supportedModes: IntentModes = .foreground(.immediate)

    func perform() async throws -> some IntentResult {
        await MainActor.run { Doorway.shared.isAsked = true }
        return .result()
    }
}
