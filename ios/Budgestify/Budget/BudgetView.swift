import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

struct BudgetView: View {
    struct Content: Sendable {
        let leftToLive: API.LeftToLive
        let caps: [CapSet]
    }

    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @State private var loader = Loader<Content>()
    @State private var month: Day?

    var body: some View {
        let shown = month ?? directory.today
        // nil for today's month, which is what the screens beside open with
        let chosen = shown.firstOfMonth == directory.today.firstOfMonth ? nil : shown.firstOfMonth
        let homes = directory.homes.map(\.id)
        AppList(loader, key: shown.firstOfMonth) { client in
            async let leftToLive = client.getLeftToLive(query: .init(month: shown.monthText)).ok.body.json
            async let caps = CapSet.read(client, month: shown, households: homes)
            return try await Content(leftToLive: leftToLive, caps: caps)
        } header: {
            BareSection {
                MonthPicker(
                    month: Binding {
                        shown
                    } set: {
                        month = $0
                    })
            }
        } content: { content in
            Section {
                RouteLink(.leftToLive(month: chosen)) { LeftToLiveSummary(value: content.leftToLive) }.listRowBackground(Color.card)
            }
            ForEach(content.caps) { set in
                if set.householdID == nil || !set.report.statuses.isEmpty {
                    Caps(set: set, month: chosen)
                }
            }
            Section {
                RouteLink(.cashflow) {
                    Row(title: Text(.budgetCashflow)) {
                        SolidTile("point.topleft.down.to.point.bottomright.curvepath", .hueTealSolid)
                    } trailing: {
                        EmptyView()
                    }
                }
                RouteLink(.reports) {
                    Row(title: Text(.budgetReports)) {
                        SolidTile("chart.bar", .huePinkSolid)
                    } trailing: {
                        EmptyView()
                    }
                }
            } header: {
                SectionTitle(.budgetUnderstand)
            }
            .listRowBackground(Color.card)
            Section {
                RouteLink(.charges) {
                    Row(title: Text(.budgetLtlCharges)) {
                        SolidTile("repeat", .hueGreenSolid)
                    } trailing: {
                        Text(directory.charges.count { !$0.archived }, format: .number).foregroundStyle(.secondaryInk)
                    }
                }
                RouteLink(.scenarios) {
                    Row(title: Text(.budgetWhatIf)) {
                        SolidTile("sparkles", .hueVioletSolid)
                    } trailing: {
                        EmptyView()
                    }
                }
            }
            .listRowBackground(Color.card)
        }
        .rootTitle(Text(.tabBudget))
        .toolbar {
            RootToolbar {
                RouteButton(.charges) {
                    Label {
                        Text(.budgetLtlCharges)
                    } icon: {
                        Image(systemName: "repeat")
                    }
                }
            }
        }
    }
}

/// A toolbar button that opens a screen.
struct RouteButton<Label: View>: View {
    let route: Route
    @ViewBuilder let label: Label
    @Environment(Router.self) private var router
    @Environment(\.place) private var place

    init(_ route: Route, @ViewBuilder label: () -> Label) {
        self.route = route
        self.label = label()
    }

    var body: some View {
        Button {
            router.open(route, from: place)
        } label: {
            label
        }
    }
}

private struct Caps: View {
    let set: CapSet
    let month: Day?
    @Environment(\.amounts) private var amounts
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router

    var body: some View {
        // the closest to their limit first
        let statuses = set.report.statuses.sorted { $0.spent.ratio(to: $0.cap) > $1.spent.ratio(to: $1.cap) }
        Section {
            if statuses.isEmpty { Text(.budgetNoCaps).foregroundStyle(.secondaryInk) }
            ForEach(statuses, id: \.categoryId) { status in
                RouteLink(.cap(categoryID: status.categoryId, month: month), hasChevron: false) { CapRow(status: status) }
            }
        } header: {
            SectionTitle(title: directory.household(set.householdID).map { .budgetCapsOf(household: $0.name) } ?? .budgetCapsHeading) {
                if directory.canSetCaps(in: set.householdID) {
                    Button {
                        router.sheet = .cap(householdID: set.householdID, categoryID: nil, amount: nil)
                    } label: {
                        Text(.budgetSetCap)
                    }
                }
            }
        } footer: {
            VStack(alignment: .leading, spacing: 8) {
                UnconvertedNote(count: set.report.unconverted.count)
                // the Caps under a category add up to more than its own
                ForEach(set.report.alerts, id: \.categoryId) { alert in
                    Text(
                        .budgetCapsAlertsItem(
                            name: name(alert.categoryId), cap: amounts(alert.cap), list: alert.childrenIds.map(name).formatted(.list(type: .and)),
                            children: amounts(alert.childrenCaps))
                    ).foregroundStyle(.danger)
                }
            }
        }
        .listRowBackground(Color.card)
    }
}

extension Caps {
    fileprivate func name(_ id: String) -> String { directory.category(id)?.name ?? "" }
}

/// Left to live, and what it is made of.
private struct LeftToLiveSummary: View {
    let value: API.LeftToLive
    @Environment(Directory.self) private var directory

    var body: some View {
        if let totals = (value.together ?? value.totals).main(directory.currency) {
            VStack(alignment: .leading, spacing: 12) {
                VStack(alignment: .leading, spacing: 0) {
                    Text(.budgetLtlTitle).font(.subheadline).foregroundStyle(.secondaryInk)
                    AmountText(totals.leftToLive).font(.title.bold())
                }
                Bar(totals: totals)
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .top) { legend(totals) }
                    VStack(alignment: .leading, spacing: 8) { legend(totals) }
                }
            }
            .padding(.vertical, 6)
            .accessibilityElement(children: .combine)
        } else {
            Text(.budgetLtlEmpty).foregroundStyle(.secondaryInk)
        }
    }

    @ViewBuilder private func legend(_ totals: API.ForecastTotals) -> some View {
        item(.budgetLegendCharges, .hueBlueSolid, totals.charges)
        item(.budgetLegendSpent, .hueOrangeSolid, totals.spentOutsideCharges)
        item(.budgetLegendIncome, .secondaryInk.opacity(0.4), totals.income)
    }

    private func item(_ title: LocalizedStringResource, _ color: Color, _ amount: Money) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 5) {
                Circle().fill(color).frame(width: 8, height: 8)
                Text(title).font(.caption).foregroundStyle(.secondaryInk)
            }
            AmountText(amount.magnitude).font(.subheadline.weight(.semibold))
        }
        .lineLimit(1)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// Charges, spending, then what is left, out of the income.
    private struct Bar: View {
        let totals: API.ForecastTotals

        var body: some View {
            let whole = max(abs(totals.income.plotted), abs(totals.charges.plotted) + abs(totals.spentOutsideCharges.plotted), 1)
            GeometryReader { geometry in
                HStack(spacing: 3) {
                    Capsule().fill(.hueBlueSolid).frame(width: geometry.size.width * abs(totals.charges.plotted) / whole)
                    Capsule().fill(.hueOrangeSolid).frame(width: geometry.size.width * abs(totals.spentOutsideCharges.plotted) / whole)
                    if !totals.leftToLive.isNegative { Capsule().fill(.accent) }
                }
            }
            .frame(height: 12)
            .accessibilityHidden(true)
        }
    }
}
