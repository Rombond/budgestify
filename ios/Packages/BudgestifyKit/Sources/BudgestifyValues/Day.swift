import Foundation

/// A civil date, "2026-12-20": no time and no time zone (ADR 0020). What day it is depends on the Household's time zone.
public struct Day: Hashable, Sendable {
    public let year: Int
    public let month: Int
    public let day: Int

    /// Dates are computed at noon GMT, in the calendar of the API, whatever the calendar and the zone of the device.
    private static let calendar: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .gmt
        return calendar
    }()

    private init(components: DateComponents) {
        year = components.year!
        month = components.month!
        day = components.day!
    }

    private init(noon: Date) {
        self.init(components: Self.calendar.dateComponents([.year, .month, .day], from: noon))
    }

    /// The day it is at `instant` in a time zone.
    public init(_ instant: Date, in timeZone: TimeZone) {
        var calendar = Self.calendar
        calendar.timeZone = timeZone
        self.init(components: calendar.dateComponents([.year, .month, .day], from: instant))
    }

    /// "2026-12-20", nil when it is not a date.
    public init?(_ text: String) {
        let parts = text.split(separator: "-", omittingEmptySubsequences: false)
        guard parts.map(\.count) == [4, 2, 2], let year = Int(parts[0]), let month = Int(parts[1]), let day = Int(parts[2]),
            let date = Self.calendar.date(from: DateComponents(year: year, month: month, day: day, hour: 12))
        else { return nil }
        self.init(noon: date)
        guard (self.year, self.month, self.day) == (year, month, day) else { return nil }
    }

    /// Noon GMT of the day: for date pickers and charts, always with the GMT time zone.
    public var noon: Date { Self.calendar.date(from: DateComponents(year: year, month: month, day: day, hour: 12))! }

    public func adding(days: Int) -> Day { Day(noon: Self.calendar.date(byAdding: .day, value: days, to: noon)!) }
    public func adding(months: Int) -> Day { Day(noon: Self.calendar.date(byAdding: .month, value: months, to: noon)!) }

    /// Days from this one to another, negative when it is before.
    public func days(to other: Day) -> Int { Self.calendar.dateComponents([.day], from: noon, to: other.noon).day! }

    public var firstOfMonth: Day { adding(days: 1 - day) }
    public var lastOfMonth: Day { firstOfMonth.adding(months: 1).adding(days: -1) }

    /// "2026-12", as the API names a month.
    public var monthText: String { String(description.prefix(7)) }

    public func formatted(_ style: Date.FormatStyle, locale: Locale = .autoupdatingCurrent) -> String {
        var style = style.locale(locale)
        style.timeZone = .gmt
        return noon.formatted(style)
    }
}

extension Day: Comparable {
    public static func < (a: Day, b: Day) -> Bool { (a.year, a.month, a.day) < (b.year, b.month, b.day) }
}

extension Day: CustomStringConvertible {
    public var description: String {
        func pad(_ number: Int, _ length: Int) -> String {
            let text = String(number)
            return String(repeating: "0", count: max(0, length - text.count)) + text
        }
        return "\(pad(year, 4))-\(pad(month, 2))-\(pad(day, 2))"
    }
}

extension Day: Codable {
    public init(from decoder: any Decoder) throws {
        let container = try decoder.singleValueContainer()
        guard let day = Day(try container.decode(String.self)) else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "not a date")
        }
        self = day
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.singleValueContainer()
        try container.encode(description)
    }
}
