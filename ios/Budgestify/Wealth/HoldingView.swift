import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// One security: its price, what is held of it, and the Operations.
struct HoldingView: View {
    enum Period: CaseIterable {
        case month, threeMonths, year, fiveYears, all

        var title: LocalizedStringResource {
            switch self {
            case .month: .periodOneMonth
            case .threeMonths: .periodThreeMonths
            case .year: .periodOneYear
            case .fiveYears: .periodFiveYears
            case .all: .periodAll
            }
        }
        var months: Int? {
            switch self {
            case .month: 1
            case .threeMonths: 3
            case .year: 12
            case .fiveYears: 60
            case .all: nil
            }
        }
    }

    let securityID: String
    let accountID: String?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @Environment(Router.self) private var router
    @State private var loader = Loader<API.HoldingDetail>()
    @State private var prices = Loader<[API.SecurityPrice]>()
    @State private var period = Period.year
    @State private var history = History.stored

    /// The years before the Security was held are asked from the price provider once, by the first page opened on it.
    private enum History { case stored, fetching, unavailable }

    var body: some View {
        AppList(loader) {
            try await readHolding($0)
        } content: { holding in
            BareSection { Price(holding: holding, today: directory.today) }
            if let points {
                Section {
                    VStack(spacing: 12) {
                        if history == .fetching, points.count < 2 {
                            VStack(spacing: 10) {
                                ProgressView()
                                Text(.holdingHistoryLoading).foregroundStyle(.secondaryInk).multilineTextAlignment(.center)
                            }
                            .frame(maxWidth: .infinity, minHeight: 170)
                        } else {
                            ChartOrReason(failure: prices.key == AnyHashable(period) ? nil : prices.failure, points: points, label: .holdingChart)
                        }
                        Picker(selection: $period) {
                            ForEach(Period.allCases, id: \.self) { Text($0.title).tag($0) }
                        } label: {
                            Text(.networthRange)
                        }
                        .pickerStyle(.segmented)
                        if history == .unavailable {
                            Text(.holdingHistoryUnavailable).font(.footnote).foregroundStyle(.secondaryInk).frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                    .padding(.bottom, 6)
                    .listRowBackground(Color.card)
                }
            }
            Section {
                LabeledContent {
                    Text(amounts.isHidden ? "•••" : holding.quantity.decimalText).foregroundStyle(.ink)
                } label: {
                    Text(.holdingQuantity)
                }
                if let value = holding.value {
                    LabeledContent {
                        AmountText(value)
                    } label: {
                        Text(.holdingValue)
                    }
                }
                if let cost = holding.averageCost {
                    LabeledContent {
                        Text(amounts.isHidden ? "•••" : cost.price(in: holding.costBasis.currency)).foregroundStyle(.ink)
                    } label: {
                        Text(.holdingAverageCost)
                    }
                }
                if holding.costUnknown == true {
                    LabeledContent {
                        Text(.investCostUnknown).foregroundStyle(.ink)
                    } label: {
                        Text(.investColCost)
                    }
                } else {
                    LabeledContent {
                        AmountText(holding.costBasis)
                    } label: {
                        Text(.investColCost)
                    }
                }
                if let gain = holding.gain {
                    LabeledContent {
                        AmountText(movement: gain)
                    } label: {
                        Text(.holdingGain)
                    }
                }
                if let simple = holding.simpleReturn?.signedPercent {
                    LabeledContent {
                        Text(simple).foregroundStyle(.ink)
                    } label: {
                        Text(.investColReturn)
                    }
                }
                if let weight = holding.weight?.percent {
                    LabeledContent {
                        Text(weight).foregroundStyle(.ink)
                    } label: {
                        Text(accountID == nil ? .holdingShareOfPortfolio : .holdingShareOfAccount)
                    }
                }
            }
            .listRowBackground(Color.card)
            if holding.accounts.count > 1 {
                Section {
                    ForEach(holding.accounts, id: \.accountId) { held in
                        Row(title: Text(held.accountName), subtitle: Text(.holdingShares(count: held.position.quantity.decimalText))) {
                            EmptyView()
                        } trailing: {
                            if let value = held.position.value { AmountText(value) }
                        }
                    }
                } header: {
                    SectionTitle(.holdingByAccount)
                }
                .listRowBackground(Color.card)
            }
            OperationsSection(operations: holding.operations.sorted { $0.date > $1.date })
        }
        .onChange(of: isGone) { if isGone { router.close(.holding(securityID: securityID, accountID: accountID)) } }
        .task(id: period) { await readPrices() }
        .task(id: lacksHistory) { if lacksHistory { await fetchHistory() } }
        .navigationTitle(loader.value?.security.symbol ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { if let accountID { ToolbarItem(placement: .topBarTrailing) { AddOperationButton(accountID: accountID, security: loader.value?.security) } } }
    }

    private var lacksHistory: Bool { loader.value.map { $0.priceProvider != nil && $0.pricesBackfilled != true } ?? false }

    /// It was on screen, and the last of it was sold: the server knows no such holding any more.
    private var isGone: Bool {
        if loader.value != nil, case .refused(let refusal) = loader.failure { refusal.status == 404 } else { false }
    }

    private func readHolding(_ client: Client) async throws -> API.HoldingDetail {
        try await client.getHolding(path: .init(securityId: securityID), query: .init(accountId: accountID)).ok.body.json
    }

    private func readPrices() async {
        let from = period.months.map { directory.today.adding(months: -$0) }
        await prices.open(connection.client, key: period) { [securityID] in
            try await $0.listSecurityPrices(path: .init(securityId: securityID), query: .init(from: from)).ok.body.json
        }
    }

    private func fetchHistory() async {
        history = .fetching
        var status: API.PriceBackfill.StatusPayload?
        // pending: another device or the server is fetching it already
        for attempt in 0..<10 {
            if attempt > 0 { try? await Task.sleep(for: .seconds(5)) }
            guard !Task.isCancelled else { return }
            status = try? await connection.client.backfillSecurityPrices(path: .init(securityId: securityID)).ok.body.json.status
            if status != .pending { break }
        }
        guard !Task.isCancelled else { return }
        history = status == .ready || status == .disabled ? .stored : .unavailable
        guard status == .ready else { return }
        await readPrices()
        await loader.load(connection.client, readHolding)
    }

    private var points: [ValueChart.Point]? {
        prices.value?.sorted { $0.date < $1.date }.compactMap { price in
            Double(price.price).map { .init(day: price.date, value: $0, text: price.price.decimalText) }
        }
    }

    private struct Price: View {
        let holding: API.HoldingDetail
        let today: Day
        @Environment(\.amounts) private var amounts

        var body: some View {
            VStack(alignment: .leading, spacing: 2) {
                Text(holding.security.name).foregroundStyle(.secondaryInk)
                if let price = holding.price {
                    // the price of a share is public: it stays visible when amounts are hidden
                    Text(price.price.price(in: holding.security.currency)).font(.largeTitle.bold()).monospacedDigit().minimumScaleFactor(0.5).lineLimit(1)
                    if let change = holding.dayChange, let percent = holding.dayChangeRatio?.signedPercent {
                        // a weekend or a provider that stopped: the last move is not today's
                        let amount = amounts(change, sign: .always)
                        Text(price.date == today ? .holdingToday(amount: amount, percent: percent) : .holdingDayMove(amount: amount, percent: percent))
                            .font(.subheadline).foregroundStyle(change.isNegative ? .danger : .income)
                    }
                    if price.date != today {
                        Text(.investSourceAsOf(date: price.date.formatted(.dateTime.day().month(.wide).year()))).font(.footnote).foregroundStyle(.secondaryInk)
                    }
                } else {
                    Text(.holdingNoPrice).font(.title2.bold())
                }
                if holding.incomplete { Text(.investIncompleteHint).font(.footnote).foregroundStyle(.danger) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
        }
    }
}
