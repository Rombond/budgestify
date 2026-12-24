import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import Network
import SwiftUI

struct MainView: View {
    @Environment(Connection.self) private var connection
    @Environment(Preferences.self) private var preferences
    @State private var directory: Directory
    @State private var router = Router()
    @State private var runs = Runs()
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    /// When the server was last asked, and the User's day then.
    @State private var lastRead: (at: Date, day: Day)?

    init(connection: Connection) {
        _directory = State(initialValue: Directory(connection: connection))
    }

    var body: some View {
        Group {
            if directory.isLoaded {
                AppTabs()
            } else if let failure = directory.failure {
                FailureState(failure: failure) { await directory.load() }
            } else {
                List { SkeletonRows() }.appListStyle()
            }
        }
        .environment(directory)
        .environment(router)
        .environment(runs)
        .environment(\.amounts, AmountFormat(isHidden: preferences.hidesAmounts))
        .modifier(RunAlerts(runs: runs))
        .task(id: connection.revision) {
            await directory.load()
            lastRead = (.now, directory.today)
            router.firstAccountID = (directory.everydayAccounts.first ?? directory.investmentAccounts.first)?.id
            router.hasHousehold = directory.household != nil
            await WidgetFeed.update(connection, directory, preferences)
        }
        // also at launch: a snapshot from before may still say them
        .onChange(of: preferences.hidesAmountsOutside, initial: true) { WidgetFeed.hideAmounts(preferences.hidesAmountsOutside) }
        .focusedSceneValue(\.router, directory.isLoaded ? router : nil)
        .onChange(of: directory.isLoaded ? Doorway.shared.isAsked : false, initial: true) { _, isAsked in
            guard isAsked else { return }
            Doorway.shared.isAsked = false
            // what is being typed stays
            guard !router.mayHoldTyping else { return }
            router.sheet = .newTransaction()
        }
        .onOpenURL { url in
            // the widgets; what is being typed stays, and so does the screen it was opened from
            guard !router.mayHoldTyping else { return }
            router.sheet = nil
            switch url.host() {
            case "upcoming":
                router.tab = .home
                router.paths[.home] = [.upcoming]
            case "cap":
                router.tab = .budget
                // nothing is known yet when the tap starts the app
                let id = url.lastPathComponent
                router.paths[.budget] = !directory.isLoaded || directory.category(id) != nil ? [.cap(categoryID: id)] : []
            case "budget", "left-to-live":
                router.tab = .budget
                router.paths[.budget] = url.host() == "budget" ? [] : [.leftToLive()]
            default: break
            }
        }
        .task { await PushRegistration.shared.refresh(connection) }
        .task(id: scenePhase) {
            // what was typed without network leaves when the app comes back, then as soon as the network does
            guard scenePhase == .active else { return }
            // figures left on the screen for long, or on another day, are read again
            if let lastRead, lastRead.at.timeIntervalSinceNow < -300 || lastRead.day != directory.today { connection.changed() }
            for await path in NWPathMonitor() where path.status == .satisfied { await sendWaiting() }
        }
        .sheet(item: $router.sheet) { sheet in
            SheetView(sheet: sheet)
                .environment(directory)
                .environment(router)
                .environment(runs)
                .environment(\.amounts, AmountFormat(isHidden: preferences.hidesAmounts))
        }
        #if DEBUG
            .onChange(of: directory.isLoaded) { DemoLaunch.open(router, directory) }
        #endif
    }
}

extension MainView {
    fileprivate func sendWaiting() async {
        let waiting = session.outbox.entries(of: connection).count
        guard waiting > 0 else { return }
        await session.outbox.send(on: connection)
        if session.outbox.entries(of: connection).count < waiting { connection.changed() }
    }
}

/// A tab bar on iPhone; on iPad a sidebar that folds into a tab bar. The system owns both.
struct AppTabs: View {
    @Environment(Router.self) private var router
    @Environment(Directory.self) private var directory
    @Environment(\.horizontalSizeClass) private var horizontal

    /// Kept while a form is open, which may belong to one of the shortcuts.
    @State private var keptShortcuts: Bool?
    private var hasShortcuts: Bool { router.openForms > 0 ? keptShortcuts ?? (horizontal == .regular) : horizontal == .regular }

    private var placement: AdaptableTabBarPlacement {
        #if DEBUG
            if UserDefaults.standard.bool(forKey: "demoTopBar") { return .tabBar }
        #endif
        return .sidebar
    }

    var body: some View {
        @Bindable var router = router
        TabView(selection: $router.tab) {
            ForEach([AppTab.home, .transactions, .budget, .wealth, .household], id: \.self) { tab in
                Tab(value: tab) {
                    Columns(tab: tab)
                } label: {
                    Label {
                        Text(tab.title)
                    } icon: {
                        Image(systemName: tab.symbol)
                    }
                }
                .badge(tab == .household ? directory.invitations.count : 0)
            }
            if hasShortcuts {
                TabSection {
                    ForEach([AppTab.toCategorise, .upcoming, .charges, .cashflow, .reports], id: \.self) { tab in
                        Tab(value: tab) {
                            Columns(tab: tab)
                        } label: {
                            Label {
                                Text(tab.title)
                            } icon: {
                                Image(systemName: tab.symbol)
                            }
                        }
                        .badge(tab == .toCategorise ? directory.toCategorise : 0)
                        .defaultVisibility(.hidden, for: .tabBar)
                    }
                } header: {
                    Text(.shortcutsTitle)
                }
            }
        }
        .onChange(of: hasShortcuts, initial: true) {
            keptShortcuts = hasShortcuts
            // the shortcuts are only in the sidebar: without one, their screen is reached from a tab
            if !hasShortcuts, let (tab, route) = router.tab.withoutSidebar {
                router.paths[tab] = route.map { [$0] } ?? []
                router.tab = tab
            }
        }
        .tabViewStyle(.sidebarAdaptable)
        .defaultAdaptableTabBarPlacement(placement)
        .tabViewSidebarHeader { Text(verbatim: "Budgestify").font(.title2.bold()).foregroundStyle(.ink).frame(maxWidth: .infinity, alignment: .leading) }
        .tabViewSidebarBottomBar { AccountRow() }
    }
}

/// The User at the bottom of the sidebar.
private struct AccountRow: View {
    @Environment(Router.self) private var router
    @Environment(Directory.self) private var directory

    var body: some View {
        Button {
            router.sheet = .settings()
        } label: {
            Row(title: Text(directory.me?.displayName ?? ""), subtitle: Text(.settingsTitle)) {
                Avatar(directory.me?.displayName ?? "", hue: .green, size: 38)
            } trailing: {
                EmptyView()
            }
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
    }
}

/// A tab: one stack, or where there is room its first screen with the stack beside it.
struct Columns: View {
    let tab: AppTab
    @Environment(Router.self) private var router
    @Environment(\.horizontalSizeClass) private var horizontal
    @State private var size = CGSize.zero
    /// The hinge of a partly folded iPhone Duo, across the width: nothing is laid out on it.
    @State private var hinge: Hinge?

    private nonisolated struct Hinge: Equatable {
        let start: Double
        let width: Double

        /// Nil when the device is flat, or folded so that one half is above the other.
        init?(_ proxy: GeometryProxy) {
            guard #available(iOS 27.1, *), let frame = proxy.reservedRegions(kind: .division).first?.frame, frame.height > frame.width, frame.minX > 0 else { return nil }
            (start, width) = (frame.minX, frame.width)
        }
    }

    /// Two columns. Going from one layout to the other starts the screens again, which would close a form: it waits until none is open.
    @State private var isWide = false
    private var hasRoom: Bool { horizontal == .regular && size.width >= 780 && size.height >= 600 && tab.hasSecondColumn }

    var body: some View {
        let path = Binding {
            router.paths[tab] ?? []
        } set: {
            router.paths[tab] = $0
        }
        Group {
            if isWide {
                HStack(spacing: 0) {
                    NavigationStack { FirstScreen(tab: tab) }
                        .frame(width: hinge?.start ?? min(max(size.width * 0.42, 360), 480))
                        .environment(\.place, Place(tab: tab, column: .first))
                    if let hinge {
                        Color.clear.frame(width: hinge.width)
                    } else {
                        Divider().ignoresSafeArea()
                    }
                    // the first route is the column itself, the next ones are pushed on it
                    NavigationStack(
                        path: Binding {
                            Array(path.wrappedValue.dropFirst())
                        } set: {
                            path.wrappedValue = path.wrappedValue.prefix(1) + $0
                        }
                    ) {
                        Group {
                            if let route = router.detail(of: tab) {
                                RouteView(route: route).id(route)
                            } else {
                                ContentUnavailableView {
                                    Label {
                                        Text(tab.title)
                                    } icon: {
                                        Image(systemName: tab.symbol)
                                    }
                                } description: {
                                    Text(.detailEmpty)
                                }
                                .background(.appBackground)
                            }
                        }
                        .navigationDestination(for: Route.self) { RouteView(route: $0) }
                    }
                    .environment(\.place, Place(tab: tab, column: .second))
                }
            } else {
                NavigationStack(path: path) {
                    FirstScreen(tab: tab).navigationDestination(for: Route.self) { RouteView(route: $0) }
                }
                .environment(\.place, Place(tab: tab, column: .only))
            }
        }
        .onChange(of: router.openForms > 0 ? isWide : hasRoom, initial: true) { isWide = $1 }
        .background {
            // in the safe area, like the columns
            Color.clear.onGeometryChange(for: Hinge?.self) {
                Hinge($0)
            } action: {
                hinge = $0
            }
        }
        .background {
            Color.appBackground.ignoresSafeArea()
        }
        .background {
            // without the keyboard: one column while it is up would close the form that is being typed
            Color.clear.onGeometryChange(for: CGSize.self) {
                $0.size
            } action: {
                size = $0
            }
            .ignoresSafeArea(.keyboard)
        }
    }
}

private struct FirstScreen: View {
    let tab: AppTab

    var body: some View {
        switch tab {
        case .home: HomeView()
        case .transactions: TransactionsView()
        case .budget: BudgetView()
        case .wealth: WealthView()
        case .household: HouseholdView()
        case .toCategorise: ReviewView()
        case .upcoming: UpcomingView()
        case .charges: ChargesView()
        case .cashflow: CashflowView()
        case .reports: ReportsView()
        }
    }
}

private struct RouteView: View {
    let route: Route

    var body: some View {
        switch route {
        case .toCategorise: ReviewView()
        case .upcoming: UpcomingView()
        case .leftToLive(let month): LeftToLiveView(month: month)
        case .charges: ChargesView()
        case .chargeSuggestions: ChargeSuggestionsView()
        case .charge(let id): ChargeView(chargeID: id)
        case .scenarios: ScenariosView()
        case .scenario(let id): ScenarioView(scenarioID: id)
        case .comparison(let id, let month): ComparisonView(scenarioID: id, month: month)
        case .transaction(let id): TransactionView(transactionID: id)
        case .cashflow: CashflowView()
        case .cap(let id, let month): CapView(categoryID: id, month: month)
        case .transactions(let filter): TransactionsView(filter: filter)
        case .account(let id): AccountView(accountID: id)
        case .portfolio: PortfolioView()
        case .planned: PlannedView()
        case .operations(let account): OperationsView(accountID: account)
        case .holding(let security, let account): HoldingView(securityID: security, accountID: account)
        case .room: RoomView()
        case .reports: ReportsView()
        case .balances: BalancesView()
        case .sharing: SharingView()
        case .trips: TripsView()
        case .trip(let id): TripView(householdID: id)
        case .sharingHistory(let id): SharingHistoryView(householdID: id)
        }
    }
}
