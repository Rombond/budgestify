import BudgestifyAPI
import BudgestifyCore
import SwiftUI

enum SettingsRoute: Hashable {
    case profile, banks, categories, rules, tags, notifications, lock, appearance, security, users, server
}

/// Everything about the User, this device and the server.
struct SettingsView: View {
    @State var path: [SettingsRoute] = []
    @Environment(Session.self) private var session
    @Environment(Connection.self) private var connection
    @Environment(Preferences.self) private var preferences
    @Environment(Directory.self) private var directory
    @Environment(\.locale) private var locale
    @Environment(\.openURL) private var openURL
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var asksToSignOut = false

    private struct Content: Sendable {
        let banks: Int
        let invitations: [API.HouseholdInvitation]
    }

    var body: some View {
        NavigationStack(path: $path) {
            List {
                OfflineBanner()
                Section {
                    NavigationLink(value: SettingsRoute.profile) {
                        Row(title: Text(directory.me?.displayName ?? "").font(.title3.bold()), subtitle: Text(connection.server.name)) {
                            Avatar(directory.me?.displayName ?? "", hue: .green, size: 56)
                        } trailing: {
                            EmptyView()
                        }
                    }
                }
                ForEach(loader.value?.invitations ?? [], id: \.id) { invitation in Section { answer(invitation) } }
                Section { link(.banks, .setBanks, "powerplug", .hueGreenSolid, value: loader.value.map { String($0.banks) }) }
                Section {
                    link(.categories, .categoriesTitle, "square.grid.2x2", .hueYellowSolid)
                    link(.rules, .setRules, "wand.and.stars", .hueOrangeSolid)
                    link(.tags, .detailTags, "tag", .hueTealSolid)
                }
                Section {
                    link(.notifications, .notificationsTitle, "bell", .hueRedSolid)
                    link(.lock, AppLock.title, "faceid", .hueGreenSolid, value: String(localized: preferences.isLockOn ? .setOn : .setOff))
                    link(.appearance, .setAppearance, "sun.max", .hueBlueSolid, value: String(localized: preferences.appearance.title))
                    // the system owns the language of each app
                    Button {
                        if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                    } label: {
                        row(
                            .setLanguage, "character.bubble", .hueVioletSolid,
                            value: capitalizedFirst(locale.localizedString(forLanguageCode: Bundle.main.preferredLocalizations.first ?? "en") ?? ""))
                    }
                    .foregroundStyle(.primary)
                }
                Section {
                    link(.security, .setSecurity, "shield", .hueSlateSolid)
                    if directory.me?.isAdmin == true { link(.users, .setUsers, "person.2", .hueSlateSolid) }
                    link(.server, .setServer, "server.rack", .hueSlateSolid)
                }
                Section {
                    Button(role: .destructive) {
                        asksToSignOut = true
                    } label: {
                        Text(.setSignOut).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .confirmationDialog(Text(.setSignOutQuestion), isPresented: $asksToSignOut, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            Task { await session.signOut() }
                        } label: {
                            Text(.setSignOut)
                        }
                    } message: {
                        let kept = session.outbox.entries(of: connection).count
                        if kept > 0 { Text(.setSignOutKept(count: kept)) }
                    }
                }
            }
            .listRowBackground(Color.card)
            .appListStyle()
            .screenTitle(.settingsTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
            .navigationDestination(for: SettingsRoute.self) { route in
                switch route {
                case .profile: ProfileView()
                case .banks: BanksView()
                case .categories: CategoriesView()
                case .rules: RulesView()
                case .tags: TagsView()
                case .notifications: NotificationsView()
                case .lock: LockSettingsView()
                case .appearance: AppearanceView()
                case .security: SecurityView()
                case .users: UsersView()
                case .server: ServerView()
                }
            }
        }
        .failureAlert(submitter)
        .task(id: connection.revision) {
            await loader.load(connection.client) { client in
                async let banks = client.listConnections().ok.body.json
                async let invitations = client.listMyHouseholdInvitations().ok.body.json
                return try await Content(banks: banks.count, invitations: invitations)
            }
        }
    }

    private func link(_ route: SettingsRoute, _ title: LocalizedStringResource, _ symbol: String, _ color: Color, value: String? = nil) -> some View {
        NavigationLink(value: route) { row(title, symbol, color, value: value) }
    }

    private func row(_ title: LocalizedStringResource, _ symbol: String, _ color: Color, value: String? = nil) -> some View {
        Row(title: Text(title)) {
            SolidTile(symbol, color)
        } trailing: {
            if let value { Text(value).foregroundStyle(.secondaryInk) }
        }
    }

    private func answer(_ invitation: API.HouseholdInvitation) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Label {
                Text(.setInvited(name: invitation.invitedByName, household: invitation.householdName)).fontWeight(.semibold)
            } icon: {
                Image(systemName: "envelope")
            }
            HStack(spacing: 10) {
                PillButton(title: .setAccept, isMain: true) { run { _ = try await $0.acceptHouseholdInvitation(path: .init(invitationId: invitation.id)).ok } }
                PillButton(title: .setDecline, isMain: false) { run { _ = try await $0.declineHouseholdInvitation(path: .init(invitationId: invitation.id)).noContent } }
            }
        }
        .foregroundStyle(.onSoftTint)
        .padding(.vertical, 6)
        .listRowBackground(Color.softTint)
        .disabled(submitter.isBusy)
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}

private struct ProfileView: View {
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var submitter = Submitter()
    @State private var name = ""
    @State private var currency = ""
    @State private var timezone = ""

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        let isChanged = trimmed != directory.me?.displayName || currency != directory.currency || timezone != (directory.me?.timezone ?? TimeZone.current.identifier)
        List {
            Section {
                LabeledContent {
                    TextField(text: $name) { Text(.meName) }.multilineTextAlignment(.trailing).textContentType(.name)
                } label: {
                    Text(.meName)
                }
                LabeledContent {
                    Text(directory.me?.login ?? "")
                } label: {
                    Text(.meLogin)
                }
            }
            Section {
                CurrencyPicker(title: .meCurrency, currency: $currency)
                Picker(selection: $timezone) {
                    ForEach(TimeZone.knownTimeZoneIdentifiers + (TimeZone.knownTimeZoneIdentifiers.contains(timezone) ? [] : [timezone]), id: \.self) {
                        Text($0.replacing("_", with: " ")).tag($0)
                    }
                } label: {
                    Text(.meTimezone)
                }
                .pickerStyle(.navigationLink)
            }
        }
        .listRowBackground(Color.card)
        .appListStyle()
        .screenTitle(.meTitle)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(role: .confirm) {
                    save(trimmed)
                } label: {
                    Label {
                        Text(.actionSave)
                    } icon: {
                        Image(systemName: "checkmark")
                    }
                }.disabled(trimmed.isEmpty || !isChanged || submitter.isBusy)
            }
        }
        .failureAlert(submitter)
        .onAppear {
            guard name.isEmpty else { return }
            name = directory.me?.displayName ?? ""
            currency = directory.currency
            timezone = directory.me?.timezone ?? TimeZone.current.identifier
        }
    }

    private func save(_ name: String) {
        guard let me = directory.me else { return }
        Task {
            await submitter.run {
                _ = try await connection.write { [currency, timezone] in
                    try await $0.updateMe(body: .json(.init(displayName: name, locale: me.locale, currency: currency, timezone: timezone))).ok
                }
            }
        }
    }
}

/// The tags in use; one opens its Transactions.
private struct TagsView: View {
    @Environment(Router.self) private var router
    @State private var loader = Loader<[String]>()

    var body: some View {
        AppList(loader) {
            try await $0.listTags().ok.body.json
        } content: { tags in
            Section {
                ForEach(tags, id: \.self) { tag in
                    Button {
                        router.sheet = nil
                        router.tab = .transactions
                        router.paths[.transactions] = [.transactions(TransactionFilter(tag: tag))]
                    } label: {
                        HStack {
                            Row(title: Text(verbatim: "#\(tag)")) {
                                SolidTile("tag", .hueTealSolid)
                            } trailing: {
                                EmptyView()
                            }
                            Chevron()
                        }
                    }
                    .foregroundStyle(.primary)
                }
            } footer: {
                if !tags.isEmpty { Text(.tagFooter) }
            }
            .listRowBackground(Color.card)
        }
        .overlay { if loader.value?.isEmpty == true { MessageState(look: Look("tag", .teal), title: .tagNone, message: .tagNoneMessage) } }
        .screenTitle(.detailTags)
    }
}

private struct ServerView: View {
    @Environment(Session.self) private var session
    @Environment(Connection.self) private var connection
    @State private var version = ""

    var body: some View {
        List {
            Section {
                LabeledContent {
                    Text(connection.server.name).textSelection(.enabled)
                } label: {
                    Text(.serverAddress)
                }
                LabeledContent {
                    Text(version.isEmpty ? "–" : version)
                } label: {
                    Text(.serverVersion)
                }
                Link(destination: connection.server.url) { Text(.serverWeb) }
            } footer: {
                Text(.serverHint)
            }
            .listRowBackground(Color.card)
        }
        .appListStyle()
        .screenTitle(.setServer)
        .task { version = (try? await session.find(connection.server).version) ?? "" }
    }
}
