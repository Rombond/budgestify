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

    var hasSecondColumn: Bool { [.home, .transactions, .budget, .wealth, .household, .charges].contains(self) }

    /// Where a shortcut's screen is when there is no sidebar.
    var withoutSidebar: (AppTab, Route?)? {
        switch self {
        case .toCategorise: (.home, nil)
        case .upcoming: (.home, .upcoming)
        case .charges: (.budget, .charges)
        case .cashflow: (.budget, .cashflow)
        case .reports: (.budget, .reports)
        default: nil
        }
    }
}

/// The screens one can go to from another.
enum Route: Hashable {
    case toCategorise, upcoming, charges, chargeSuggestions, scenarios, cashflow
    case charge(id: String)
    /// Of today's month when none is given.
    case leftToLive(month: Day? = nil)
    case cap(categoryID: String, month: Day? = nil)
    case scenario(id: String)
    case comparison(scenarioID: String, month: Day)
    case transaction(id: String)
    case transactions(TransactionFilter)
    case account(id: String)
    case portfolio, room, reports
    case operations(accountID: String)
    case planned
    case holding(securityID: String, accountID: String?)
    case balances, sharing, trips
    case trip(id: String)
    case sharingHistory(householdID: String)
}

/// Where the app is: one stack per tab, kept when the window changes shape.
@Observable
final class Router {
    var tab: AppTab = .home
    var paths: [AppTab: [Route]] = [:]
    var sheet: AppSheet?
    /// The first Account of the list, which Patrimoine opens with.
    var firstAccountID: String?
    /// Without one there are no balances to show, but there may be trips.
    var hasHousehold = true

    /// The forms on screen, wherever they were opened from.
    var openForms = 0

    /// Whether going elsewhere could lose something: only the settings and the review keep nothing typed.
    var mayHoldTyping: Bool {
        if openForms > 0 { return true }
        return switch sheet {
        case nil, .settings, .categorise: false
        default: true
        }
    }

    /// What the second column shows: what was chosen, else what the tab opens with.
    func detail(of tab: AppTab) -> Route? {
        if let chosen = paths[tab]?.first { return chosen }
        return switch tab {
        case .home: .upcoming
        case .budget: .leftToLive()
        case .wealth: firstAccountID.map { .account(id: $0) }
        case .household: hasHousehold ? .balances : .trips
        default: nil
        }
    }

    /// Whether the second column shows this screen, seen from the first one.
    func isOpen(_ route: Route, beside place: Place) -> Bool { place.column == .first && route == detail(of: place.tab) }

    /// What the screen showed is gone: it leaves every stack, in the second column too, where nothing is to be dismissed.
    func close(_ route: Route) {
        for tab in paths.keys { paths[tab]?.removeAll { $0 == route } }
    }

    /// From the first column of a wide window, a screen takes the place of the one beside it; elsewhere it is pushed.
    func open(_ route: Route, from place: Place) {
        switch place.column {
        case .only: paths[place.tab, default: []].append(route)
        case .first: paths[place.tab] = [route]
        case .second:
            paths[place.tab] = (detail(of: place.tab).map { [$0] } ?? []) + (paths[place.tab] ?? []).dropFirst() + [route]
        }
    }
}

extension View {
    /// Something is typed here, or shown only once: a widget, Siri or the control must not take it away.
    func holdsTyping() -> some View { modifier(HoldsTyping()) }
}

private struct HoldsTyping: ViewModifier {
    @Environment(Router.self) private var router: Router?

    func body(content: Content) -> some View {
        content.onAppear { router?.openForms += 1 }.onDisappear { router?.openForms -= 1 }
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
    /// False where several rows lead to the same screen.
    var showsOpen = true
    @ViewBuilder var label: Label
    @Environment(Router.self) private var router
    @Environment(\.place) private var place

    init(_ route: Route, hasChevron: Bool = true, showsOpen: Bool = true, @ViewBuilder label: () -> Label) {
        self.route = route
        self.hasChevron = hasChevron
        self.showsOpen = showsOpen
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
                // what the second column shows; the corners follow those of the card
                if isOpen { RoundedRectangle(cornerRadius: 20).fill(.accent.opacity(0.12)).padding(.horizontal, -10).padding(.vertical, -6) }
            }
        }
        .foregroundStyle(.primary)
        .accessibilityAddTraits(isOpen ? .isSelected : [])
    }

    private var isOpen: Bool { showsOpen && router.isOpen(route, beside: place) }
}

struct Chevron: View {
    var body: some View {
        Image(systemName: "chevron.forward")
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
