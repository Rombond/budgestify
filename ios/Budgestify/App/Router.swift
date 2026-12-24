import BudgestifyValues
import SwiftUI

/// The five tabs, then the shortcuts only the sidebar shows.
enum AppTab: String, Hashable, CaseIterable {
    case home, transactions, budget, wealth, household
    case toCategorise, upcoming, charges, cashflow, reports

    var title: LocalizedStringResource {
        switch self {
        case .home: .tabHome
        case .transactions: .tabTransactions
        case .budget: .tabBudget
        case .wealth: .tabWealth
        case .household: .tabHousehold
        case .toCategorise: .shortcutsToCategorise
        case .upcoming: .shortcutsUpcoming
        case .charges: .shortcutsCharges
        case .cashflow: .shortcutsCashflow
        case .reports: .shortcutsReports
        }
    }

    var symbol: String {
        switch self {
        case .home: "house"
        case .transactions: "arrow.left.arrow.right"
        case .budget: "chart.pie"
        case .wealth: "building.columns"
        case .household: "person.2"
        case .toCategorise: "tag"
        case .upcoming: "calendar"
        case .charges: "repeat"
        case .cashflow: "point.topleft.down.to.point.bottomright.curvepath"
        case .reports: "chart.bar"
        }
    }

    /// What the second column shows before anything is chosen.
    var detail: Route? {
        switch self {
        case .home: .upcoming
        case .budget: .leftToLive
        case .household: .balances
        default: nil
        }
    }

    var hasSecondColumn: Bool { [.home, .transactions, .budget, .wealth, .household, .charges].contains(self) }

    /// Where a shortcut's screen is when there is no sidebar.
    var withoutSidebar: (AppTab, Route?)? {
        switch self {
        case .toCategorise: (.home, nil)
        case .upcoming: (.home, .upcoming)
        case .charges: (.budget, .charges)
        case .cashflow: (.wealth, .cashflow)
        case .reports: (.wealth, .reports)
        default: nil
        }
    }
}

/// The screens one can go to from another.
enum Route: Hashable {
    case upcoming, leftToLive, charges, chargeSuggestions, scenarios, cashflow
    case charge(id: String)
    case cap(categoryID: String)
    case scenario(id: String)
    case transaction(id: String)
    case transactions(TransactionFilter)
    case account(id: String)
    case portfolio, room, reports
    case holding(securityID: String, accountID: String?)
    case balances, sharing, trips
    case trip(id: String)
}

/// Where the app is: one stack per tab, kept when the window changes shape.
@Observable
final class Router {
    var tab: AppTab = .home
    var paths: [AppTab: [Route]] = [:]
    var sheet: AppSheet?

    /// From the first column of a wide window, a screen takes the place of the one beside it; elsewhere it is pushed.
    func open(_ route: Route, from place: Place) {
        switch place.column {
        case .only: paths[place.tab, default: []].append(route)
        case .first: paths[place.tab] = [route]
        case .second:
            let path = paths[place.tab] ?? []
            paths[place.tab] = (path.isEmpty ? place.tab.detail.map { [$0] } ?? [] : path) + [route]
        }
    }
}

struct Place: Equatable {
    enum Column { case only, first, second }

    var tab = AppTab.home
    var column = Column.only
}

extension EnvironmentValues {
    @Entry var place = Place()
}

/// A row, a card or a title that opens another screen.
struct RouteLink<Label: View>: View {
    let route: Route
    var hasChevron = true
    @ViewBuilder var label: Label
    @Environment(Router.self) private var router
    @Environment(\.place) private var place

    init(_ route: Route, hasChevron: Bool = true, @ViewBuilder label: () -> Label) {
        self.route = route
        self.hasChevron = hasChevron
        self.label = label()
    }

    var body: some View {
        Button {
            router.open(route, from: place)
        } label: {
            HStack(spacing: 8) {
                label
                if hasChevron { Chevron() }
            }
            .contentShape(.rect)
            .background {
                // what the second column shows
                if isOpen { RoundedRectangle(cornerRadius: 14).fill(.accent.opacity(0.12)).padding(.horizontal, -10).padding(.vertical, -6) }
            }
        }
        .foregroundStyle(.primary)
        .accessibilityAddTraits(isOpen ? .isSelected : [])
    }

    private var isOpen: Bool { place.column == .first && route == (router.paths[place.tab]?.first ?? place.tab.detail) }
}

struct Chevron: View {
    var body: some View {
        Image(systemName: "chevron.right")
            .font(.footnote.weight(.semibold))
            .foregroundStyle(.tertiary)
            .accessibilityHidden(true)
    }
}

/// "Tout voir" beside the title of a section.
struct SeeAll: View {
    let action: () -> Void

    var body: some View { Button(action: action) { Text(.actionSeeAll) } }
}
