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

/// An amount in a row or a title. Income is green and has a "+": the colour never says it alone.
struct AmountText: View {
    let money: Money
    var sign: Money.SignDisplay = .negative
    var isIncomeGreen = true
    @Environment(\.amounts) private var amounts

    init(_ money: Money, sign: Money.SignDisplay = .negative, isIncomeGreen: Bool = true) {
        self.money = money
        self.sign = sign
        self.isIncomeGreen = isIncomeGreen
    }

    /// A movement: "−58,00 $", "+1 985,00 $".
    init(movement: Money) { self.init(movement, sign: .always) }

    var body: some View {
        Text(amounts(money, sign: sign))
            .lineLimit(1)
            .minimumScaleFactor(0.6)
            .foregroundStyle(sign == .always && isIncomeGreen && money.minor > 0 ? AnyShapeStyle(.income) : AnyShapeStyle(.primary))
            .accessibilityLabel(amounts.isHidden ? Text(.amountHidden) : Text(amounts(money, sign: sign)))
    }
}

/// The big figure of a screen, with what it is above and a note under it.
struct Headline<Note: View>: View {
    let caption: String
    let money: Money
    @ViewBuilder var note: Note

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(caption).foregroundStyle(.secondaryInk)
            AmountText(money).font(.largeTitle.bold()).minimumScaleFactor(0.5).lineLimit(1)
            note
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}
