import AppIntents
import BudgestifyValues
import SwiftUI
import WidgetKit

/// A Cap to choose for the widget, among those the app last read.
struct CapEntity: AppEntity {
    static let typeDisplayRepresentation = TypeDisplayRepresentation(name: LocalizedStringResource("widgets.capChoice", defaultValue: "Cap"))
    static let defaultQuery = CapQuery()

    /// Follows whichever Cap is the closest to its limit; also a way back once another was chosen.
    static var closest: CapEntity { CapEntity(id: "closest", name: String(localized: .widgetsCapClosest), household: nil) }

    /// The category's.
    let id: String
    let name: String
    /// The Household's name; the User's own Caps have none.
    let household: String?

    var displayRepresentation: DisplayRepresentation {
        if let household { DisplayRepresentation(title: "\(name)", subtitle: "\(household)") } else { DisplayRepresentation(title: "\(name)") }
    }
}

struct CapQuery: EntityQuery {
    private var caps: [CapEntity] { (WidgetSnapshot.read()?.caps ?? []).map { CapEntity(id: $0.categoryID, name: $0.name, household: $0.household) } }

    /// One that is gone keeps its place: without it the widget would show another Cap as if it had been chosen.
    func entities(for identifiers: [String]) async throws -> [CapEntity] {
        let known = [.closest] + caps
        return identifiers.map { id in known.first { $0.id == id } ?? CapEntity(id: id, name: "–", household: nil) }
    }

    func suggestedEntities() async throws -> [CapEntity] {
        [.closest] + caps.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    func defaultResult() async -> CapEntity? { .closest }
}

struct CapWidgetIntent: WidgetConfigurationIntent {
    static let title = LocalizedStringResource("widgets.capConfiguration", defaultValue: "Choose the cap")

    @Parameter(title: LocalizedStringResource("widgets.capChoice", defaultValue: "Cap"))
    var cap: CapEntity?
}

struct CapEntry: TimelineEntry {
    let date: Date
    let figures: SnapshotEntry
    /// Nil: the closest to its limit.
    let categoryID: String?

    init(_ figures: SnapshotEntry, _ intent: CapWidgetIntent) {
        date = figures.date
        self.figures = figures
        categoryID = intent.cap.flatMap { $0.id == CapEntity.closest.id ? nil : $0.id }
    }

    var cap: WidgetSnapshot.Cap? {
        let caps = figures.current?.caps ?? []
        return categoryID.map { id in caps.first { $0.categoryID == id } } ?? caps.first
    }
    /// A tap opens the Cap that was chosen, or the Budget.
    var link: URL? { URL(string: categoryID.map { "budgestify://cap/\($0)" } ?? "budgestify://budget") }
}

struct CapProvider: AppIntentTimelineProvider {
    func placeholder(in context: Context) -> CapEntry { CapEntry(SnapshotEntry(date: .now, snapshot: .sample), CapWidgetIntent()) }

    func snapshot(for intent: CapWidgetIntent, in context: Context) async -> CapEntry {
        CapEntry(SnapshotEntry(date: .now, snapshot: WidgetSnapshot.read() ?? (context.isPreview ? .sample : nil)), intent)
    }

    func timeline(for intent: CapWidgetIntent, in context: Context) async -> Timeline<CapEntry> {
        Timeline(entries: SnapshotEntry.week().map { CapEntry($0, intent) }, policy: .atEnd)
    }
}

struct CapWidget: Widget {
    var body: some WidgetConfiguration {
        AppIntentConfiguration(kind: "cap", intent: CapWidgetIntent.self, provider: CapProvider()) { entry in
            CapContent(entry: entry).widgetURL(entry.link)
        }
        .configurationDisplayName(Text(.capFormTitle))
        .description(Text(.widgetsCap))
        .supportedFamilies([.systemSmall, .accessoryCircular])
    }
}

private struct CapContent: View {
    let entry: CapEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        if family == .accessoryCircular {
            ring.containerBackground(.clear, for: .widget)
        } else {
            card.containerBackground(.card, for: .widget)
        }
    }

    private var remaining: String? {
        entry.cap.map { cap in
            String(localized: cap.left.isNegative ? .widgetsOver(amount: entry.figures.amounts(cap.left.magnitude)) : .widgetsLeft(amount: entry.figures.amounts(cap.left)))
        }
    }

    /// On the lock screen: how much of the Cap is used, without its amount.
    private var ring: some View {
        Gauge(value: min(max(entry.cap.map { $0.left.isNegative ? 1 : $0.spent.ratio(to: $0.cap) } ?? 0, 0), 1)) {
            Text(verbatim: entry.cap?.name ?? "")
        } currentValueLabel: {
            Image(systemName: entry.cap.map { $0.left.isNegative ? "exclamationmark" : $0.look.symbol } ?? "chart.pie")
        }
        .gaugeStyle(.accessoryCircularCapacity)
        .privacySensitive()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: entry.cap?.name ?? String(localized: .capFormTitle)))
        .accessibilityValue(Text(verbatim: remaining ?? ""))
    }

    @ViewBuilder private var card: some View {
        if let cap = entry.cap, let remaining {
            VStack(alignment: .leading, spacing: 4) {
                IconTile(cap.look, size: 36)
                Spacer(minLength: 0)
                Text(cap.name).font(.subheadline).foregroundStyle(.secondaryInk).lineLimit(1)
                Text(remaining).font(.headline).minimumScaleFactor(0.6).lineLimit(2).foregroundStyle(cap.left.isNegative ? .danger : .ink).privacySensitive()
                UsageBar(ratio: cap.left.isNegative ? 1 : cap.spent.ratio(to: cap.cap), color: cap.left.isNegative ? .danger : cap.look.hue.solid)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            Text(entry.figures.current == nil ? .widgetsOpenApp : entry.categoryID == nil ? .budgetNoCaps : .widgetsCapGone).font(.footnote).foregroundStyle(.secondaryInk)
        }
    }
}
