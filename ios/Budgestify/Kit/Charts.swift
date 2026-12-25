import BudgestifyCore
import BudgestifyValues
import Charts
import SwiftUI

/// Months side by side, the current one in colour.
struct MonthBars: View {
    struct Bar: Identifiable, Equatable {
        let month: Day
        let amount: Money
        var label: String?
        var id: Day { month }
    }

    let bars: [Bar]
    let color: Color
    @Environment(\.amounts) private var amounts
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        // side by side, the names only fit at the largest text sizes as initials
        let hasInitials = typeSize.isAccessibilitySize && bars.allSatisfy { $0.label == nil }
        Chart(bars) { bar in
            BarMark(x: .value(Text(.reportsMonth), bar.month.description), y: .value(Text(.reportsSpending), bar.amount.plotted), width: .ratio(0.65))
                .foregroundStyle(bar.id == bars.last?.id ? color : .accent.opacity(0.3))
                .clipShape(.rect(cornerRadius: 6))
                .accessibilityLabel(Text(bar.month.monthTitle))
                .accessibilityValue(Text(amounts(bar.amount)))
        }
        .chartYAxis(.hidden)
        .chartXAxis {
            AxisMarks { value in
                AxisValueLabel {
                    if let id = value.as(String.self), let bar = bars.first(where: { $0.month.description == id }) {
                        let name = name(bar)
                        Text(hasInitials ? String(name.prefix(1)) : name).foregroundStyle(.secondaryInk)
                    }
                }
            }
        }
        .dynamicTypeSize(...(hasInitials ? .accessibility5 : .xxLarge))
        .frame(height: typeSize.isAccessibilitySize ? 200 : 150)
    }

    private func name(_ bar: Bar) -> String { bar.label ?? capitalizedFirst(bar.month.formatted(.dateTime.month(.abbreviated))) }
}

/// An amount over time. Touching it shows a day.
struct ValueChart: View {
    struct Point: Identifiable, Equatable {
        let day: Day
        let value: Double
        let text: String
        var id: Day { day }
    }

    let points: [Point]
    let color: Color
    let label: LocalizedStringResource
    /// For a gain, which can be a loss: a line where it changes from one to the other.
    var marksZero = false
    @State private var selection: Date?

    var body: some View {
        let low = points.map(\.value).min() ?? 0
        let high = points.map(\.value).max() ?? 1
        // the lowest point stays above the edge of the card
        let floor = low - max((high - low) * 0.35, abs(high) * 0.02 + 1)
        let chosen = selection.flatMap { date in points.min { abs($0.day.noon.timeIntervalSince(date)) < abs($1.day.noon.timeIntervalSince(date)) } }
        Chart {
            if marksZero, floor < 0, high > 0 {
                RuleMark(y: .value("", 0)).foregroundStyle(.secondaryInk).lineStyle(StrokeStyle(lineWidth: 1, dash: [4, 4])).accessibilityHidden(true)
            }
            ForEach(points) { point in
                AreaMark(x: .value("", point.day.noon), yStart: .value("", floor), yEnd: .value("", point.value)).foregroundStyle(color.opacity(0.14))
                LineMark(x: .value(Text(verbatim: ""), point.day.noon), y: .value(Text(label), point.value))
                    .foregroundStyle(color)
                    .lineStyle(StrokeStyle(lineWidth: 2.5, lineCap: .round, lineJoin: .round))
                    .accessibilityLabel(Text(point.day.formatted(.dateTime.day().month(.wide).year())))
                    .accessibilityValue(Text(point.text))
            }
            if let chosen {
                RuleMark(x: .value("", chosen.day.noon)).foregroundStyle(.hairline)
                    .annotation(position: .top, overflowResolution: .init(x: .fit(to: .chart), y: .fit(to: .chart))) {
                        VStack(spacing: 0) {
                            Text(chosen.text).font(.subheadline.weight(.semibold)).monospacedDigit()
                            Text(chosen.day.formatted(.dateTime.day().month(.abbreviated).year())).font(.caption).foregroundStyle(.secondaryInk)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(.card, in: .rect(cornerRadius: 10))
                        .shadow(color: .black.opacity(0.12), radius: 6, y: 2)
                    }
                PointMark(x: .value("", chosen.day.noon), y: .value("", chosen.value)).foregroundStyle(color)
            }
        }
        .chartXSelection(value: $selection)
        .chartYScale(domain: floor...(high + max((high - low) * 0.15, 1)))
        .chartXScale(domain: (points.first?.day.noon ?? .now)...(points.last?.day.noon ?? .now))
        .chartXAxis(.hidden)
        .chartYAxis(.hidden)
        .frame(height: 170)
        .accessibilityLabel(Text(label))
    }
}

/// A chart whose period can be changed, or why there is none: the choice of the period stays under it.
struct ChartOrReason: View {
    let failure: Failure?
    let points: [ValueChart.Point]
    let label: LocalizedStringResource

    var body: some View {
        if failure == nil, points.count > 1 {
            ValueChart(points: points, color: .accent, label: label).padding(.horizontal, -20)
        } else {
            Text(failure?.message ?? .chartFew).foregroundStyle(.secondaryInk).multilineTextAlignment(.center).frame(maxWidth: .infinity, minHeight: 170)
        }
    }
}
