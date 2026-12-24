import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

typealias API = Components.Schemas

/// What nearly every screen needs to name things: the User, their Households, Accounts, categories and Members.
@Observable
final class Directory {
    private(set) var me: API.User?
    private(set) var households: [API.Household] = []
    private(set) var accounts: [API.Account] = []
    private(set) var members: [String: [API.Member]] = [:]
    private(set) var categories: [String: CategoryInfo] = [:]
    /// The category trees: a Household's by its id, the User's own under "".
    private(set) var trees: [String: [API.Category]] = [:]
    private(set) var charges: [API.RecurringCharge] = []
    private(set) var failure: Failure?
    private(set) var isLoaded = false

    /// The Household the "Foyer" tab is about, among those that are not trips.
    var householdID: String? { didSet { UserDefaults.standard.set(householdID, forKey: "household") } }

    @ObservationIgnored private let connection: Connection

    init(connection: Connection) {
        self.connection = connection
        householdID = UserDefaults.standard.string(forKey: "household")
    }

    var homes: [API.Household] { households.filter { $0.kind != .trip && !$0.archived } }
    /// The homes put away that the User can bring back.
    var archivedHomes: [API.Household] { households.filter { $0.kind != .trip && $0.archived && isAdmin(of: $0.id) } }
    var trips: [API.Household] { households.filter { $0.kind == .trip } }
    var household: API.Household? { homes.first { $0.id == householdID } ?? homes.first }

    /// The Accounts the lists show: neither hidden nor archived.
    var everydayAccounts: [API.Account] { accounts.filter { !$0.hidden && !$0.archived && !$0.isInvestment } }
    var investmentAccounts: [API.Account] { accounts.filter { !$0.hidden && !$0.archived && $0.isInvestment } }

    /// The User's oldest home: the server takes its time zone and currency for those the User did not choose.
    private var oldestHome: API.Household? { homes.min { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) } }

    /// What day it is for the User (ADR 0020): their time zone, else their Household's.
    var today: Day { Day(.now, in: timeZone(me?.timezone ?? oldestHome?.timezone)) }
    func today(in household: API.Household) -> Day { Day(.now, in: timeZone(household.timezone)) }
    /// A joint Account lives on its Household's day.
    func today(for account: API.Account) -> Day { household(account.householdId).map { today(in: $0) } ?? today }
    var timeZoneName: String { timeZone(me?.timezone ?? oldestHome?.timezone).identifier }
    private func timeZone(_ name: String?) -> TimeZone { name.flatMap(TimeZone.init(identifier:)) ?? .current }

    /// The currency new amounts are in when nothing else decides.
    var currency: String {
        me?.currency ?? oldestHome?.referenceCurrency ?? accounts.first?.currency ?? Locale.current.currency?.identifier ?? "CAD"
    }

    func account(_ id: String?) -> API.Account? { id.flatMap { id in accounts.first { $0.id == id } } }
    func charge(_ id: String?) -> API.RecurringCharge? { id.flatMap { id in charges.first { $0.id == id } } }
    func category(_ id: String?) -> CategoryInfo? { id.flatMap { categories[$0] } }
    func household(_ id: String?) -> API.Household? { id.flatMap { id in households.first { $0.id == id } } }

    /// A Member's display name, the User included.
    func name(of userID: String?) -> String? {
        guard let userID else { return nil }
        return userID == me?.id ? me?.displayName : members.values.joined().first { $0.userId == userID }?.displayName
    }

    /// The same colour for a person everywhere: green is always the User.
    func hue(of memberID: String) -> Hue {
        if memberID == me?.id { return .green }
        let others = homes.flatMap { members[$0.id] ?? [] }.map(\.userId).filter { $0 != me?.id }
        return .person(1 + (others.firstIndex(of: memberID) ?? memberID.unicodeScalars.reduce(1) { $0 + Int($1.value) }) % 5)
    }

    /// How many Transactions wait for a category, beside its shortcut.
    private(set) var toCategorise = 0
    /// The Households and trips that wait for the User's answer.
    private(set) var invitations: [API.HouseholdInvitation] = []

    /// `isStrict`: a failure rather than the last known data.
    func load(isStrict: Bool = false) async {
        let client = isStrict ? connection.serverClient : connection.client
        do {
            try await Failure.unwrapping {
                async let me = client.getMe().ok.body.json
                async let households = client.listHouseholds().ok.body.json
                async let accounts = client.listAccounts().ok.body.json
                async let own = client.listCategories().ok.body.json
                async let charges = client.listRecurringCharges(query: .init(includeArchived: true)).ok.body.json
                async let invitations = client.listMyHouseholdInvitations().ok.body.json
                async let suggestions = client.listCategorySuggestions(query: .init(countOnly: true)).ok.body.json
                let list = try await households
                var trees = ["": try await own]
                var members: [String: [API.Member]] = [:]
                try await withThrowingTaskGroup(of: (String, [API.Category], [API.Member]).self) { group in
                    for id in list.map(\.id) {
                        group.addTask {
                            async let tree = client.listCategories(query: .init(householdId: id)).ok.body.json
                            async let people = client.listMembers(path: .init(householdId: id)).ok.body.json
                            return try await (id, tree, people)
                        }
                    }
                    for try await (id, tree, people) in group {
                        trees[id] = tree
                        members[id] = people
                    }
                }
                self.me = try await me
                self.accounts = try await accounts
                self.charges = try await charges
                self.households = list
                // the User first, in every list of people
                let myID = try await me.id
                self.members = members.mapValues { $0.filter { $0.userId == myID } + $0.filter { $0.userId != myID } }
                self.trees = trees
                self.invitations = (try? await invitations) ?? []
                self.toCategorise = (try? await suggestions.uncategorised) ?? 0
                categories = trees.values.reduce(into: [:]) { CategoryInfo.collect($1, into: &$0) }
            }
            failure = nil
            isLoaded = true
        } catch let error as Failure {
            failure = error
        } catch {}
    }
}
