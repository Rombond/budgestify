#if DEBUG
    import BudgestifyAPI
    import BudgestifyCore
    import BudgestifyValues
    import SwiftUI

    /// Development only: starts signed in to the demo server (ios/Tools/demo) and on a given screen, to look at it without tapping.
    /// `simctl launch booted com.brebond.budgestify -demoServer 127.0.0.1:8090 -demoScreen budget`
    enum DemoLaunch {
        static func signIn(_ session: Session) async {
            guard let typed = UserDefaults.standard.string(forKey: "demoServer") else { return }
            // the demo server has no certificate
            guard let server = ServerAddress(typed: typed.contains("://") ? typed : "http://" + typed) else { return }
            await session.signOut()
            try? await session.signIn(
                to: server, login: UserDefaults.standard.string(forKey: "demoLogin") ?? "camille", password: "demo-password")
        }

        /// `-demoScreen budget`, `-demoScreen budget/leftToLive`, `-demoScreen wealth/account`, `-demoScreen home/!settings` for a sheet.
        static func open(_ router: Router, _ directory: Directory) {
            guard let screen = UserDefaults.standard.string(forKey: "demoScreen") else { return }
            let parts = screen.split(separator: "/").map(String.init)
            router.tab = parts.first.flatMap(AppTab.init) ?? .home
            for name in parts.dropFirst() {
                if name.hasPrefix("!") {
                    router.sheet = sheet(String(name.dropFirst()), directory)
                } else if let route = route(name, directory) {
                    router.paths[router.tab, default: []].append(route)
                }
            }
        }

        private static func sheet(_ name: String, _ directory: Directory) -> AppSheet? {
            switch name {
            case "settings": .settings()
            case "profile": .settings(.profile)
            case "banks": .settings(.banks)
            case "categories": .settings(.categories)
            case "rules": .settings(.rules)
            case "tags": .settings(.tags)
            case "notifications": .settings(.notifications)
            case "lock": .settings(.lock)
            case "appearance": .settings(.appearance)
            case "security": .settings(.security)
            case "users": .settings(.users)
            case "server": .settings(.server)
            case "categorise": .categorise
            case "new": .newTransaction()
            case "cap": .cap(householdID: nil, categoryID: nil, amount: nil)
            case "charge": .newCharge
            case "newAccount": .newAccount
            case "invite": directory.household.map { .invite(householdID: $0.id) }
            case "trip": .newHousehold(.trip)
            case "household": directory.household.map { .editHousehold($0) }
            case "member": directory.household.flatMap { home in directory.members[home.id]?.first.map { .member(home, $0) } }
            default: nil
            }
        }

        private static func route(_ name: String, _ directory: Directory) -> Route? {
            let category = directory.categories.values.first { $0.householdID == nil && ["Achats", "Shopping"].contains($0.name) }
            return switch name {
            case "toCategorise": .toCategorise
            case "upcoming": .upcoming
            case "leftToLive": .leftToLive()
            case "charges": .charges
            case "charge": (UserDefaults.standard.string(forKey: "demoID") ?? directory.charges.first?.id).map { .charge(id: $0) }
            case "suggestions": .chargeSuggestions
            case "scenarios": .scenarios
            case "scenario": UserDefaults.standard.string(forKey: "demoID").map { .scenario(id: $0) }
            case "comparison": UserDefaults.standard.string(forKey: "demoID").map { .comparison(scenarioID: $0, month: directory.today.firstOfMonth) }
            case "cashflow": .cashflow
            case "cap": category.map { .cap(categoryID: $0.id) }
            case "transaction": UserDefaults.standard.string(forKey: "demoID").map { .transaction(id: $0) }
            case "account": (UserDefaults.standard.string(forKey: "demoID") ?? directory.accounts.first?.id).map { .account(id: $0) }
            case "portfolio": .portfolio
            case "planned": .planned
            case "operations": UserDefaults.standard.string(forKey: "demoID").map { .operations(accountID: $0) }
            case "room": .room
            case "reports": .reports
            case "balances": .balances
            case "sharing": .sharing
            case "trips": .trips
            case "sharingHistory": directory.household.map { .sharingHistory(householdID: $0.id) }
            case "trip": directory.trips.first.map { .trip(id: $0.id) }
            default: nil
            }
        }
    }
#endif
