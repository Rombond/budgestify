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
    @State private var loader = Loader<API.HoldingDetail>()
    @State private var prices = Loader<[API.SecurityPrice]>()
    @State private var period = Period.year

    var body: some View {
        AppList(loader) { [securityID, accountID] in
            try await $0.getHolding(path: .init(securityId: securityID), query: .init(accountId: accountID)).ok.body.json
        } content: { holding in
            BareSection { Price(holding: holding) }
            if let points {
                Section {
                    VStack(spacing: 12) {
                        ChartOrReason(failure: prices.key == AnyHashable(period) ? nil : prices.failure, points: points, label: .holdingChart)
                        Picker(selection: $period) {
                            ForEach(Period.allCases, id: \.self) { Text($0.title).tag($0) }
                        } label: {
                            Text(.networthRange)
                        }
                        .pickerStyle(.segmented)
                    }
                    .padding(.bottom, 6)
                    .listRowBackground(Color.card)
                }
            }
            Section {
                LabeledContent {
                    Text(amounts.isHidden ? "•••" : holding.quantity.decimalText)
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
                        Text(amounts.isHidden ? "•••" : cost.decimalText + " " + holding.costBasis.currency)
                    } label: {
                        Text(.holdingAverageCost)
                    }
                }
                if let gain = holding.gain {
                    LabeledContent {
                        AmountText(movement: gain)
                    } label: {
                        Text(.holdingGain)
                    }
                }
            }
            .listRowBackground(Color.card)
            OperationsSection(operations: holding.operations.sorted { $0.date > $1.date })
        }
        .task(id: period) { [securityID, period] in
            let from = period.months.map { directory.today.adding(months: -$0) }
            await prices.open(connection.client, key: period) { try await $0.listSecurityPrices(path: .init(securityId: securityID), query: .init(from: from)).ok.body.json }
        }
        .navigationTitle(loader.value?.security.symbol ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { if let accountID { ToolbarItem(placement: .topBarTrailing) { AddOperationButton(accountID: accountID, security: loader.value?.security) } } }
    }

    private var points: [ValueChart.Point]? {
        prices.value?.sorted { $0.date < $1.date }.compactMap { price in
            Double(price.price).map { .init(day: price.date, value: $0, text: price.price.decimalText) }
        }
    }

    private struct Price: View {
        let holding: API.HoldingDetail
        @Environment(\.amounts) private var amounts

        var body: some View {
            VStack(alignment: .leading, spacing: 2) {
                Text(holding.security.name).foregroundStyle(.secondaryInk)
                if let price = holding.price {
                    // the price of a share is public: it stays visible when amounts are hidden
                    Text(price.price.decimalText + " " + holding.security.currency).font(.largeTitle.bold()).monospacedDigit().minimumScaleFactor(0.5).lineLimit(1)
                    if let change = holding.dayChange, let percent = holding.dayChangeRatio?.signedPercent {
                        Text(.holdingToday(amount: amounts(change, sign: .always), percent: percent)).font(.subheadline).foregroundStyle(change.isNegative ? .danger : .income)
                    }
                } else {
                    Text(.holdingNoPrice).font(.title2.bold())
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
        }
    }
}
