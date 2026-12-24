import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// How often something comes back, from when and until when.
struct ScheduleFields: View {
    @Binding var schedule: API.Schedule
    /// A pace of one's own, typed rather than picked.
    @State private var isOther = false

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
            let isUsual = Self.usual.contains(pace) && !isOther
            Picker(
                selection: Binding {
                    isUsual ? pace : nil
                } set: { new in
                    isOther = new == nil
                    guard let new else { return }
                    schedule.every = new.every
                    set(new.unit)
                }
            ) {
                ForEach(Self.usual, id: \.self) { Text($0.title).tag(Optional($0)) }
                Text(.scheduleOther).tag(Pace?.none)
            } label: {
                Text(.chargeFormRepeat)
            }
            if !isUsual {
                Stepper(value: $schedule.every, in: 1...1000) { Text(pace.title) }
                Picker(
                    selection: Binding {
                        schedule.unit
                    } set: {
                        set($0)
                    }
                ) {
                    Text(.scheduleDays).tag(API.Schedule.UnitPayload.day)
                    Text(.scheduleWeeks).tag(API.Schedule.UnitPayload.week)
                    Text(.scheduleMonths).tag(API.Schedule.UnitPayload.month)
                    Text(.scheduleYears).tag(API.Schedule.UnitPayload.year)
                } label: {
                    Text(.scheduleUnit)
                }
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

    private func set(_ unit: API.Schedule.UnitPayload) {
        schedule.unit = unit
        // the other units have no last day
        if unit != .month { schedule.dayMode = nil }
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
