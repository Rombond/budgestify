import AppIntents
import BudgestifyValues
import SwiftUI
import WidgetKit

@main
struct BudgestifyWidgets: WidgetBundle {
    var body: some Widget {
        LeftToLiveWidget()
        CapWidget()
        UpcomingWidget()
        NewTransactionControl()
    }
}

/// In Control Center, on the lock screen or on the Action button.
struct NewTransactionControl: ControlWidget {
    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: "newTransaction") {
            ControlWidgetButton(action: NewTransactionIntent()) {
                Label {
                    Text(.intentsNewTransaction)
                } icon: {
                    Image(systemName: "plus")
                }
            }
        }
        .displayName(.intentsNewTransaction)
        .description(.intentsNewTransactionHint)
    }
}

struct SnapshotEntry: TimelineEntry {
    let date: Date
    let snapshot: WidgetSnapshot?

    var today: Day { Day(date, in: snapshot?.zone ?? .current) }
    var amounts: AmountFormat { AmountFormat(isHidden: snapshot?.hidesAmounts ?? false) }
    /// The figures of a month that is over say nothing any more.
    var current: WidgetSnapshot? { snapshot.flatMap { $0.month == today.firstOfMonth ? $0 : nil } }
}

extension WidgetSnapshot {
    fileprivate var zone: TimeZone? { timeZone.flatMap(TimeZone.init(identifier:)) }
}

/// What the app last wrote, with one entry a day: the amount per day and the dates move by themselves.
struct SnapshotProvider: TimelineProvider {
    func placeholder(in context: Context) -> SnapshotEntry { SnapshotEntry(date: .now, snapshot: .sample) }

    func getSnapshot(in context: Context, completion: @escaping @Sendable (SnapshotEntry) -> Void) {
        completion(SnapshotEntry(date: .now, snapshot: WidgetSnapshot.read() ?? (context.isPreview ? .sample : nil)))
    }

    func getTimeline(in context: Context, completion: @escaping @Sendable (Timeline<SnapshotEntry>) -> Void) {
        let snapshot = WidgetSnapshot.read()
        var calendar = Calendar.current
        calendar.timeZone = snapshot?.zone ?? .current
        let midnight = calendar.startOfDay(for: .now)
        let days = (1...7).compactMap { calendar.date(byAdding: .day, value: $0, to: midnight) }
        completion(Timeline(entries: ([.now] + days).map { SnapshotEntry(date: $0, snapshot: snapshot) }, policy: .atEnd))
    }
}

struct LeftToLiveWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "leftToLive", provider: SnapshotProvider()) { LeftToLiveContent(entry: $0).widgetURL(URL(string: "budgestify://left-to-live")) }
            .configurationDisplayName(Text(.budgetLtlTitle))
            .description(Text(.widgetsLeftToLive))
            .supportedFamilies([.systemSmall, .accessoryRectangular, .accessoryInline])
    }
}

private struct LeftToLiveContent: View {
    let entry: SnapshotEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        switch family {
        case .accessoryInline: Text(verbatim: "\(String(localized: .budgetLtlTitle)) \(amount)").privacySensitive()
        case .accessoryRectangular:
            VStack(alignment: .leading) { words }.frame(maxWidth: .infinity, alignment: .leading).containerBackground(.clear, for: .widget)
        default:
            VStack(alignment: .leading, spacing: 2) {
                words
                Spacer(minLength: 0)
            }
            .foregroundStyle(.ink)
            .frame(maxWidth: .infinity, alignment: .leading)
            .containerBackground(for: .widget) { HouseScene(height: 74) }
        }
    }

    private var amount: String { entry.current?.leftToLive.map { entry.amounts($0) } ?? "–" }

    @ViewBuilder private var words: some View {
        Text(.budgetLtlTitle).font(.footnote.weight(.semibold))
        Text(amount).font(family == .systemSmall ? .title.bold() : .headline).minimumScaleFactor(0.5).lineLimit(1).privacySensitive()
        if let left = entry.current?.leftToLive, !left.isNegative, let daily = left.divided(by: entry.today.days(to: entry.today.lastOfMonth) + 1) {
            Text(.widgetsPerDay(amount: entry.amounts(daily))).font(.caption).minimumScaleFactor(0.7).lineLimit(1).privacySensitive()
        } else if entry.current == nil {
            Text(.widgetsOpenApp).font(.caption)
        }
    }
}

struct CapWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "cap", provider: SnapshotProvider()) { entry in
            CapContent(entry: entry).widgetURL(URL(string: "budgestify://budget")).containerBackground(.card, for: .widget)
        }
        .configurationDisplayName(Text(.capFormTitle))
        .description(Text(.widgetsCap))
        .supportedFamilies([.systemSmall])
    }
}

private struct CapContent: View {
    let entry: SnapshotEntry

    var body: some View {
        if let cap = entry.current?.caps.first {
            let isOver = cap.left.isNegative
            VStack(alignment: .leading, spacing: 4) {
                IconTile(cap.look, size: 36)
                Spacer(minLength: 0)
                Text(cap.name).font(.subheadline).foregroundStyle(.secondaryInk).lineLimit(1)
                Text(isOver ? .widgetsOver(amount: entry.amounts(cap.left.magnitude)) : .widgetsLeft(amount: entry.amounts(cap.left)))
                    .font(.headline).minimumScaleFactor(0.6).lineLimit(2).foregroundStyle(isOver ? .danger : .ink).privacySensitive()
                UsageBar(ratio: cap.spent.ratio(to: cap.cap), color: isOver ? .danger : cap.look.hue.solid)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            Text(entry.current == nil ? .widgetsOpenApp : .budgetNoCaps).font(.footnote).foregroundStyle(.secondaryInk)
        }
    }
}

struct UpcomingWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "upcoming", provider: SnapshotProvider()) { entry in
            UpcomingContent(entry: entry).widgetURL(URL(string: "budgestify://upcoming")).containerBackground(.card, for: .widget)
        }
        .configurationDisplayName(Text(.homeUpcoming))
        .description(Text(.widgetsUpcoming))
        .supportedFamilies([.systemMedium, .systemLarge])
    }
}

private struct UpcomingContent: View {
    let entry: SnapshotEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        // they keep their dates: still right when the month turns
        let due = (entry.snapshot?.due ?? []).filter { $0.date >= entry.today }.prefix(family == .systemLarge ? 6 : 2)
        VStack(alignment: .leading, spacing: 8) {
            Text(.homeUpcoming).font(.footnote.weight(.semibold)).foregroundStyle(.secondaryInk)
            if due.isEmpty { Text(entry.snapshot == nil ? .widgetsOpenApp : .homeNothingUpcoming).font(.footnote).foregroundStyle(.secondaryInk) }
            ForEach(due, id: \.self) { item in
                HStack(spacing: 10) {
                    IconTile(item.look, size: 36)
                    VStack(alignment: .leading, spacing: 0) {
                        Text(item.name).font(.subheadline.weight(.medium)).foregroundStyle(.ink)
                        Text(when(item.date)).font(.caption).foregroundStyle(.secondaryInk)
                    }
                    .lineLimit(1)
                    Spacer(minLength: 4)
                    Text(entry.amounts(item.amount, sign: .always)).font(.subheadline.weight(.semibold)).monospacedDigit().foregroundStyle(item.amount.isNegative ? .ink : .income)
                        .lineLimit(1).minimumScaleFactor(0.7).privacySensitive()
                }
                .accessibilityElement(children: .combine)
            }
            Spacer(minLength: 0)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func when(_ date: Day) -> String {
        let days = entry.today.days(to: date)
        if days < 2 { return String(localized: days == 0 ? .dayToday : .dayTomorrow) }
        let words = days < 7 ? date.formatted(.dateTime.weekday(.wide)) : date.formatted(.dateTime.day().month(.abbreviated))
        return words.prefix(1).localizedUppercase + words.dropFirst()
    }
}

extension WidgetSnapshot {
    /// Invented figures, for the gallery.
    static var sample: WidgetSnapshot {
        let today = Day(.now, in: .current)
        func cad(_ minor: Int64) -> Money { Money(minor: minor, currency: "CAD") }
        return WidgetSnapshot(
            month: today.firstOfMonth, leftToLive: cad(269_200),
            caps: [
                .init(
                    categoryID: "", name: Bundle.main.localizedString(forKey: "category.seed.shopping", value: "Shopping", table: nil), look: Look("bag", .yellow),
                    left: cad(1_000), cap: cad(12_000), spent: cad(11_000))
            ],
            due: [
                .init(
                    name: Bundle.main.localizedString(forKey: "category.seed.salary", value: "Salary", table: nil), look: Look("banknote", .green), date: today.adding(days: 2),
                    amount: cad(198_500)),
                .init(
                    name: Bundle.main.localizedString(forKey: "category.seed.rent", value: "Rent", table: nil), look: Look("key", .blue), date: today.adding(days: 9),
                    amount: cad(-145_000)),
            ], hidesAmounts: false)
    }
}
