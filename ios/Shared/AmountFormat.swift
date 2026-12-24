import BudgestifyValues
import SwiftUI

/// Writes amounts, or dots when the User hides them.
struct AmountFormat: Equatable {
    var isHidden = false
    var locale = Locale.autoupdatingCurrent

    func callAsFunction(_ money: Money, sign: Money.SignDisplay = .negative) -> String {
        isHidden ? "•••" : money.formatted(sign: sign, locale: locale)
    }
}

extension EnvironmentValues {
    @Entry var amounts = AmountFormat()
}
