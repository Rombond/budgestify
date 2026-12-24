import SwiftUI
import WidgetKit

@main
struct BudgestifyWidgets: WidgetBundle {
    var body: some Widget { PlaceholderWidget() }
}

struct PlaceholderWidget: Widget {
    struct Entry: TimelineEntry { let date: Date }
    struct Provider: TimelineProvider {
        func placeholder(in context: Context) -> Entry { Entry(date: .now) }
        func getSnapshot(in context: Context, completion: @escaping @Sendable (Entry) -> Void) { completion(Entry(date: .now)) }
        func getTimeline(in context: Context, completion: @escaping @Sendable (Timeline<Entry>) -> Void) {
            completion(Timeline(entries: [Entry(date: .now)], policy: .never))
        }
    }
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "placeholder", provider: Provider()) { _ in Text(.appName).containerBackground(.background, for: .widget) }
    }
}
