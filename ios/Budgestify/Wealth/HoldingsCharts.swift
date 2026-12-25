import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import Charts
import SwiftUI

/// What holdings are made of: a slice for each of the largest, one for the others, one for cash.
struct Allocation {
    struct Slice: Identifiable {
        let id: String
        let name: String
        let hue: Hue
        let ratio: Double
    }

    let slices: [Slice]
    /// The same by kind of Security, for the line under the ring.
    let kinds: [(title: LocalizedStringResource, ratio: Double)]
    private let hues: [String: Hue]

    init(_ positions: [API.PositionValue]) {
        var values: [String: (security: API.Security, value: Double)] = [:]
        for position in positions {
            // the same Security can be in several Accounts
            values[position.security.id, default: (position.security, 0)].value += position.referenceValue?.plotted ?? 0
        }
        let held = values.values.filter { $0.value > 0 }.sorted { ($1.value, $0.security.symbol) < ($0.value, $1.security.symbol) }
        let whole = max(held.reduce(0) { $0 + $1.value }, 0.01)
        let named = held.filter { $0.security.kind != .cash }
        let palette: [Hue] = [.blue, .orange, .teal, .violet, .pink]
        // a slice of its own rather than "Other" for a single one
        let shown = named.prefix(palette.count)
        var slices = zip(shown, palette).map { Slice(id: $0.security.id, name: $0.security.symbol, hue: $1, ratio: $0.value / whole) }
        hues = Dictionary(uniqueKeysWithValues: slices.map { ($0.id, $0.hue) })
        let others = named.dropFirst(palette.count).reduce(0) { $0 + $1.value }
        if others > 0 { slices.append(Slice(id: "others", name: String(localized: .portfolioOther), hue: .yellow, ratio: others / whole)) }
        let cash = held.filter { $0.security.kind == .cash }.reduce(0) { $0 + $1.value }
        if cash > 0 { slices.append(Slice(id: "cash", name: String(localized: .portfolioCash), hue: .slate, ratio: cash / whole)) }
        self.slices = slices
        kinds = Dictionary(grouping: held, by: \.security.kind).mapValues { $0.reduce(0) { $0 + $1.value } / whole }
            .sorted { $0.value > $1.value }.map { kind, ratio in
                switch kind {
                case .stock: (.portfolioStocks, ratio)
                case .etf: (.portfolioEtfs, ratio)
                case .fund: (.portfolioFunds, ratio)
                case .crypto: (.portfolioCrypto, ratio)
                case .cash: (.portfolioCash, ratio)
                }
            }
    }

    /// The colour a Security has in the ring, for its row in the list.
    func hue(of security: API.Security) -> Hue { security.kind == .cash ? .slate : hues[security.id] ?? .yellow }
}

/// The gain over time, or what the holdings are made of: one at a time, the holdings stay close under it.
struct HoldingsCharts: View {
    private enum Side { case evolution, allocation }

    private enum Period: CaseIterable {
        case month, threeMonths, sixMonths, year, all

        var title: LocalizedStringResource {
            switch self {
            case .month: .periodOneMonth
            case .threeMonths: .periodThreeMonths
            case .sixMonths: .periodSixMonths
            case .year: .periodOneYear
            case .all: .periodAll
            }
        }
        var months: Int? {
            switch self {
            case .month: 1
            case .threeMonths: 3
            case .sixMonths: 6
            case .year: 12
            case .all: nil
            }
        }
    }

    private struct Key: Hashable {
        let accountID: String?
        let householdID: String?
        let period: Period
    }

    private struct LoadID: Hashable {
        let key: Key
        let revision: Int
    }

    let allocation: Allocation
    /// One Account, else the whole Portfolio of the User or of a Household.
    let accountID: String?
    let householdID: String?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @State private var side = Side.evolution
    @State private var period = Period.year
    @State private var history = Loader<[API.GainPoint]>()

    var body: some View {
        BareSection {
            Picker(selection: $side) {
                Text(.portfolioEvolution).tag(Side.evolution)
                Text(.portfolioAllocation).tag(Side.allocation)
            } label: {
                Text(.portfolioAllocation)
            }
            .pickerStyle(.segmented)
        }
        Section {
            switch side {
            case .evolution: evolution
            case .allocation: AllocationRing(allocation: allocation)
            }
        }
        .listRowBackground(Color.card)
    }

    private var evolution: some View {
        let key = Key(accountID: accountID, householdID: householdID, period: period)
        let shown = history.key?.base as? Key
        return VStack(alignment: .leading, spacing: 12) {
            Text(.portfolioGainChart).font(.headline).accessibilityAddTraits(.isHeader)
            if shown?.accountID == accountID, shown?.householdID == householdID, let points = history.value, shown == key || history.failure == nil {
                if points.count > 1 {
                    ValueChart(
                        points: points.map { .init(day: $0.date, value: $0.gain.plotted, text: amounts($0.gain, sign: .always)) },
                        color: points.last?.gain.isNegative == true ? .danger : .income, label: .portfolioGainChart, marksZero: true
                    )
                    .padding(.horizontal, -20)
                } else {
                    reason(.portfolioGainFew)
                }
            } else if let failure = history.failure {
                reason(failure.message)
            } else {
                ProgressView().frame(maxWidth: .infinity, minHeight: 170)
            }
            Picker(selection: $period) {
                ForEach(Period.allCases, id: \.self) { Text($0.title).tag($0) }
            } label: {
                Text(.networthRange)
            }
            .pickerStyle(.segmented)
        }
        .padding(.vertical, 6)
        .task(id: LoadID(key: key, revision: connection.revision)) {
            let from = key.period.months.map { directory.today.adding(months: -$0) }
            await history.open(connection.client, key: key) {
                try await $0.getGainHistory(query: .init(householdId: key.householdID, accountId: key.accountID, from: from)).ok.body.json
            }
        }
    }

    private func reason(_ text: LocalizedStringResource) -> some View {
        Text(text).foregroundStyle(.secondaryInk).multilineTextAlignment(.center).frame(maxWidth: .infinity, minHeight: 170)
    }
}

/// A ring and its legend, which says the same in words.
private struct AllocationRing: View {
    let allocation: Allocation
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(.portfolioAllocation).font(.headline).accessibilityAddTraits(.isHeader)
            // at the largest text sizes the names need the whole width
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 16)) : AnyLayout(HStackLayout(spacing: 24))
            layout {
                Chart(allocation.slices) { slice in
                    SectorMark(angle: .value("", slice.ratio), innerRadius: .ratio(0.62), angularInset: 1.5).foregroundStyle(slice.hue.solid)
                }
                .frame(width: 128, height: 128)
                .accessibilityHidden(true)
                VStack(spacing: 10) {
                    ForEach(allocation.slices) { slice in
                        HStack(spacing: 8) {
                            Circle().fill(slice.hue.solid).frame(width: 12, height: 12)
                            Text(slice.name).lineLimit(typeSize.isAccessibilitySize ? nil : 1)
                            Spacer(minLength: 8)
                            Text(percent(slice.ratio)).fontWeight(.semibold).monospacedDigit()
                        }
                        .font(.subheadline)
                        .accessibilityElement(children: .combine)
                    }
                }
            }
            if allocation.kinds.count > 1 {
                Text(allocation.kinds.map { "\(String(localized: $0.title)) \(percent($0.ratio))" }.joined(separator: "  ·  "))
                    .font(.footnote).foregroundStyle(.secondaryInk)
            }
        }
        .padding(.vertical, 6)
    }

    private func percent(_ ratio: Double) -> String { ratio.formatted(.percent.precision(.fractionLength(0...1))) }
}
