import BudgestifyCore
import Foundation

nonisolated extension Failure {
    /// What to tell the person, in the words the web app uses for the same code.
    var message: LocalizedStringResource {
        switch self {
        case .unreachable: .errorNetwork
        case .sessionEnded: .errorUnauthorized
        case .unexpected: .errorGeneric
        case .refused(let refusal):
            if refusal.code == "rate_limited", let seconds = refusal.retryAfter {
                .errorRateLimited(seconds: seconds)
            } else if refusal.code == "account_move_blocked", let reason = refusal.reason {
                LocalizedStringResource(.init("accounts.move.blocked.\(reason)"))
            } else {
                refusal.message ?? .errorGeneric
            }
        }
    }
}

nonisolated extension APIRefusal {
    /// The API's codes are the end of the keys: `error.login_taken`.
    fileprivate var message: LocalizedStringResource? {
        let key = code == "rate_limited" ? "error.rate_limited_later" : "error.\(code)"
        return Bundle.main.localizedString(forKey: key, value: "", table: nil) == key ? nil : LocalizedStringResource(.init(key))
    }
}
