import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// How often something comes back, from when and until when.
struct ScheduleFields: View {
    @Binding var schedule: API.Schedule

    private struct Pace: Hashable {
        let every: Int
        let unit: API.Schedule.UnitPayload

        var title: String { API.Schedule(every: every, unit: unit, start: Day.distantPast).pace }
    }

    private enum End: Hashable { case never, date, count }

    private static let usual = [
        Pace(every: 1, unit: .week), Pace(every: 2, unit: .week), Pace(every: 1, unit: .month), Pace(every: 2, unit: .month), Pace(every: 3, unit: .month),
        Pace(every: 6, unit: .month), Pace(every: 1, unit: .year),
    ]

    var body: some View {
        let pace = Pace(every: schedule.every, unit: schedule.unit)
        Section {
            Picker(
                selection: Binding {
                    pace
                } set: { new in
                    schedule.every = new.every
                    schedule.unit = new.unit
                    if new.unit != .month { schedule.dayMode = nil }
                }
            ) {
                ForEach(Self.usual + (Self.usual.contains(pace) ? [] : [pace]), id: \.self) { Text($0.title).tag($0) }
            } label: {
                Text(.chargeFormRepeat)
            }
            if schedule.unit == .month {
                Picker(
                    selection: Binding {
                        schedule.dayMode ?? .fixed
                    } set: {
                        schedule.dayMode = $0
                    }
                ) {
                    Text(.scheduleOnThe(day: String(schedule.start.day))).tag(API.Schedule.DayModePayload.fixed)
                    Text(.scheduleLastDay).tag(API.Schedule.DayModePayload.lastDay)
                    Text(.scheduleLastBusinessDay).tag(API.Schedule.DayModePayload.lastBusinessDay)
                } label: {
                    Text(.chargeFormDay)
                }
            }
            DayPicker(title: .chargeFormFirst, day: $schedule.start)
            Picker(
                selection: Binding {
                    schedule.end != nil ? End.date : schedule.count != nil ? .count : .never
                } set: { end in
                    schedule.end = end == .date ? schedule.start.adding(months: 12) : nil
                    schedule.count = end == .count ? 12 : nil
                }
            ) {
                Text(.chargeFormNever).tag(End.never)
                Text(.chargeFormOnDate).tag(End.date)
                Text(.recurringEndsCount).tag(End.count)
            } label: {
                Text(.chargeFormEnd)
            }
            if let end = schedule.end {
                DayPicker(
                    title: .chargeFormLastDate,
                    day: Binding {
                        end
                    } set: {
                        schedule.end = $0
                    })
            }
            if let count = schedule.count {
                Stepper(
                    value: Binding {
                        count
                    } set: {
                        schedule.count = $0
                    }, in: 1...1000
                ) {
                    LabeledContent {
                        Text(count, format: .number)
                    } label: {
                        Text(.recurringFieldCount)
                    }
                }
            }
        }
        .listRowBackground(Color.card)
    }
}

extension API.Schedule {
    /// "Tous les mois", without the day.
    var pace: String {
        switch unit {
        case .day: String(localized: .scheduleEveryDays(count: every))
        case .week: String(localized: .scheduleEveryWeeks(count: every))
        case .month: String(localized: .scheduleEveryMonths(count: every))
        case .year: String(localized: .scheduleEveryYears(count: every))
        }
    }
    var isValid: Bool { end.map { $0 >= start } ?? true }
}
