import BudgestifyValues
import SwiftUI

/// "‹ Décembre 2026 ›".
struct MonthPicker: View {
    /// Any day of the month.
    @Binding var month: Day

    var body: some View {
        PeriodPicker(title: month.monthTitle, previous: .monthPrevious, next: .monthNext) { month = month.firstOfMonth.adding(months: $0) }
    }
}

/// What is shown between two arrows: a month, a year.
struct PeriodPicker: View {
    let title: String
    let previous: LocalizedStringResource
    let next: LocalizedStringResource
    /// Moves by one, forward or back.
    let move: (Int) -> Void

    var body: some View {
        HStack(spacing: 4) {
            step(-1, "chevron.backward", previous)
            Text(title)
                .font(.body.weight(.semibold))
                .frame(minWidth: 150)
                .contentTransition(.identity)
            step(1, "chevron.forward", next)
        }
        .padding(.horizontal, 4)
        .glassEffect(.regular.interactive(), in: .capsule)
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .contain)
    }

    private func step(_ count: Int, _ symbol: String, _ label: LocalizedStringResource) -> some View {
        Button {
            move(count)
        } label: {
            Image(systemName: symbol).font(.body.weight(.medium)).frame(width: 44, height: 44).contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(label))
    }
}

extension Day {
    /// "Décembre 2026"
    var monthTitle: String { capitalizedFirst(formatted(.dateTime.month(.wide).year())) }
    /// "Décembre"
    var monthName: String { capitalizedFirst(formatted(.dateTime.month(.wide))) }
    /// "Dimanche 20 décembre", with the year when it is another one.
    func title(today: Day) -> String {
        switch today.days(to: self) {
        case 0: String(localized: .dayToday)
        case -1: String(localized: .dayYesterday)
        case 1: String(localized: .dayTomorrow)
        default:
            capitalizedFirst(
                formatted(
                    year == today.year || abs(today.days(to: self)) < 90
                        ? .dateTime.weekday(.wide).day().month(.wide) : .dateTime.weekday(.wide).day().month(.wide).year()))
        }
    }
    /// "20 déc."
    var short: String { formatted(.dateTime.day().month(.abbreviated)) }
    /// "Hier", "20 déc."
    func brief(today: Day) -> String { abs(today.days(to: self)) <= 1 ? title(today: today) : short }
}

/// "décembre" at the start of a line: French writes months and days in lower case.
func capitalizedFirst(_ text: String) -> String { text.prefix(1).localizedUppercase + text.dropFirst() }
