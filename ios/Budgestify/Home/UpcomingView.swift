import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The Due items to come, as a list or on a calendar.
struct UpcomingView: View {
    private enum Mode { case list, calendar }
    /// On the 1st, the list and the calendar start on the same day.
    private struct Shown: Hashable {
        let mode: Mode
        let day: Day
    }

    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.DueItem]>()
    @State private var mode = Mode.list
    @State private var month: Day?

    var body: some View {
        let today = directory.today
        let shown = month ?? today
        let key = Shown(mode: mode, day: mode == .list ? today : shown.firstOfMonth)
        AppList(loader, key: key) { client in
            let (from, to) = mode == .list ? (today.adding(days: -60), today.adding(days: 62)) : (shown.firstOfMonth, shown.lastOfMonth)
            return try await client.listDueItems(query: .init(from: from, to: to)).ok.body.json
        } header: {
            BareSection {
                Picker(selection: $mode) {
                    Text(.upcomingList).tag(Mode.list)
                    Text(.upcomingCalendar).tag(Mode.calendar)
                } label: {
                    Text(.homeUpcoming)
                }
                .pickerStyle(.segmented)
            }
            // the calendar changes month by itself, unless it could not be read
            if mode == .calendar, loader.failure != nil, loader.key != AnyHashable(key) {
                BareSection {
                    MonthPicker(
                        month: Binding {
                            shown
                        } set: {
                            month = $0
                        })
                }
            }
        } content: { items in
            switch mode {
            case .list: DueList(items: items.toSettle, today: today)
            case .calendar:
                DueCalendar(
                    items: items,
                    day: Binding {
                        shown
                    } set: {
                        month = $0
                    })
            }
        }
        .screenTitle(.homeUpcoming)
        .toolbar { ToolbarItem(placement: .topBarTrailing) { AddButton(sheet: .newCharge) } }
    }
}

private struct DueList: View {
    let items: [API.DueItem]
    let today: Day
    @Environment(Directory.self) private var directory

    private struct Group: Identifiable {
        let id: Int
        let title: String
        let items: [API.DueItem]
    }

    /// Overdue, this week, then month by month.
    private var groups: [Group] {
        let late = items.filter { $0.state == .overdue }
        let open = items.filter { $0.state != .overdue }
        let week = open.filter { today.days(to: $0.date) < 7 }
        let months = Dictionary(grouping: open.filter { today.days(to: $0.date) >= 7 }) { $0.date.year * 12 + $0.date.month }
        return [Group(id: 0, title: String(localized: .upcomingOverdue), items: late), Group(id: 1, title: String(localized: .upcomingThisWeek), items: week)]
            .filter { !$0.items.isEmpty }
            + months.sorted { $0.key < $1.key }.map { Group(id: $0.key, title: $0.value[0].date.monthName, items: $0.value) }
    }

    var body: some View {
        let groups = groups
        if groups.isEmpty {
            Section { Text(.homeNothingUpcoming).foregroundStyle(.secondaryInk).listRowBackground(Color.card) }
        }
        ForEach(groups) { group in
            Section {
                ForEach(group.items, id: \.self) { item in
                    due(item)
                }
            } header: {
                GroupTitle(title: group.title)
            } footer: {
                if group.id == groups.last?.id { Text(.upcomingFooter) }
            }
            .listRowBackground(Color.card)
        }
    }

    private func due(_ item: API.DueItem) -> some View {
        DueActions(item: item) { RouteLink(.charge(id: item.chargeId), hasChevron: false) { DueRow(item: item, subtitle: subtitle(item)) } }
    }

    private func subtitle(_ item: API.DueItem) -> String {
        let isShared = directory.charge(item.chargeId)?.shared == true
        let day = item.state != .overdue && today.days(to: item.date) < 7 ? item.date.title(today: today) : item.date.short
        return isShared ? "\(day) · \(String(localized: .txShared))" : day
    }
}

/// A month with a dot under the days that have a Due item, and the ones of the chosen day.
private struct DueCalendar: View {
    let items: [API.DueItem]
    @Binding var day: Day
    @Environment(Directory.self) private var directory
    @Environment(\.locale) private var locale
    @ScaledMetric private var cell = 40.0

    var body: some View {
        let days = Dictionary(grouping: items, by: \.date)
        Section {
            VStack(spacing: 12) {
                HStack {
                    Text(day.monthTitle).font(.headline).accessibilityAddTraits(.isHeader)
                    Spacer()
                    step(-1, "chevron.backward", .monthPrevious)
                    step(1, "chevron.forward", .monthNext)
                }
                Grid(horizontalSpacing: 0, verticalSpacing: 4) {
                    GridRow {
                        ForEach(weekdays, id: \.offset) { Text($0.element).font(.caption.weight(.semibold)).foregroundStyle(.secondaryInk).frame(maxWidth: .infinity) }
                    }
                    .accessibilityHidden(true)
                    ForEach(weeks, id: \.self) { week in
                        GridRow {
                            ForEach(Array(week.enumerated()), id: \.offset) { _, date in
                                if let date { button(date, days[date] ?? []) } else { Color.clear.frame(height: 1).gridCellUnsizedAxes(.vertical) }
                            }
                        }
                    }
                }
            }
            .padding(.vertical, 8)
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
            .listRowBackground(Color.card)
        }
        Section {
            let chosen = days[day] ?? []
            if chosen.isEmpty { Text(.upcomingNothingThatDay).foregroundStyle(.secondaryInk) }
            ForEach(chosen, id: \.self) { item in
                DueActions(item: item) {
                    RouteLink(.charge(id: item.chargeId), hasChevron: false) {
                        DueRow(item: item, subtitle: directory.category(directory.charge(item.chargeId)?.categoryId)?.name ?? String(localized: .txNoCategory))
                    }
                }
            }
        } header: {
            Text(day.title(today: directory.today)).font(.title3.bold()).foregroundStyle(.ink).textCase(nil).listRowInsets(.horizontal, 4)
        }
        .listRowBackground(Color.card)
    }

    private func button(_ date: Day, _ items: [API.DueItem]) -> some View {
        let isChosen = date == day
        return Button {
            day = date
        } label: {
            VStack(spacing: 2) {
                Text(date.day, format: .number)
                    .fontWeight(isChosen || date == directory.today ? .semibold : .regular)
                    .foregroundStyle(isChosen ? AnyShapeStyle(.onAccent) : date == directory.today ? AnyShapeStyle(.accent) : AnyShapeStyle(.primary))
                    .frame(width: cell, height: cell)
                    .background { if isChosen { Circle().fill(.accent) } }
                HStack(spacing: 3) {
                    ForEach(items.prefix(3), id: \.self) { item in
                        Circle().fill((directory.category(directory.charge(item.chargeId)?.categoryId)?.look.hue ?? .slate).solid).frame(width: 5, height: 5)
                    }
                }
                .frame(height: 5)
            }
            .frame(maxWidth: .infinity, minHeight: 48)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(date.title(today: directory.today)))
        .accessibilityValue(items.isEmpty ? Text(verbatim: "") : Text(.upcomingDueItems(count: items.count)))
        .accessibilityAddTraits(isChosen ? .isSelected : [])
    }

    private func step(_ count: Int, _ symbol: String, _ label: LocalizedStringResource) -> some View {
        Button {
            day = day.firstOfMonth.adding(months: count)
        } label: {
            Image(systemName: symbol).fontWeight(.medium).frame(width: 44, height: 44).contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(label))
    }

    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.locale = locale
        calendar.firstWeekday = Calendar.autoupdatingCurrent.firstWeekday
        return calendar
    }

    private var weekdays: [(offset: Int, element: String)] {
        let names = calendar.veryShortStandaloneWeekdaySymbols
        return Array((0..<7).map { names[($0 + calendar.firstWeekday - 1) % 7] }.enumerated())
    }

    private var weeks: [[Day?]] {
        let first = day.firstOfMonth
        let lead = (calendar.component(.weekday, from: first.noon) - calendar.firstWeekday + 7) % 7
        var cells: [Day?] = Array(repeating: nil, count: lead) + (0..<day.lastOfMonth.day).map { first.adding(days: $0) }
        cells += Array(repeating: nil, count: (7 - cells.count % 7) % 7)
        return stride(from: 0, to: cells.count, by: 7).map { Array(cells[$0..<$0 + 7]) }
    }
}
