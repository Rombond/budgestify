import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// The password, and where the User is signed in.
struct SecurityView: View {
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.Session]>()
    @State private var submitter = Submitter()
    @State private var changesPassword = false
    @State private var asksToEnd = false
    /// The device about to be signed out.
    @State private var ended: String?

    var body: some View {
        AppList(loader) {
            try await $0.listSessions().ok.body.json
        } content: { sessions in
            Section {
                Button {
                    changesPassword = true
                } label: {
                    HStack {
                        Row(title: Text(.safetyPassword)) {
                            SolidTile("lock", .hueSlateSolid)
                        } trailing: {
                            EmptyView()
                        }
                        Chevron()
                    }
                }
                .foregroundStyle(.primary)
            }
            .listRowBackground(Color.card)
            Section {
                ForEach(sessions.sorted { $0.current && !$1.current || $0.current == $1.current && $0.lastSeenAt > $1.lastSeenAt }, id: \.id) { session in
                    Reflow {
                        Row(
                            title: Text(session.current ? String(localized: .securitySessionsCurrent) : session.deviceName ?? String(localized: .safetyBrowser)),
                            subtitle: Text(session.current ? String(localized: .safetyNow) : session.lastSeenAt.formatted(.relative(presentation: .named)))
                        ) {
                            SolidTile(session.deviceName == nil ? "globe" : "iphone", session.current ? .hueGreenSolid : .hueSlateSolid)
                        } trailing: {
                            EmptyView()
                        }
                        if !session.current {
                            let name = session.deviceName ?? String(localized: .safetyBrowser)
                            Button {
                                ended = session.id
                            } label: {
                                Text(.safetyRemove)
                            }
                            .buttonStyle(.borderless)
                            .tint(.danger)
                            .about(Text(name))
                            .confirmationDialog(
                                Text(.safetyRemoveQuestion(device: name)),
                                isPresented: Binding {
                                    ended == session.id
                                } set: {
                                    if !$0 { ended = nil }
                                }, titleVisibility: .visible
                            ) {
                                Button(role: .destructive) {
                                    run { _ = try await $0.endSession(path: .init(sessionId: session.id)).noContent }
                                } label: {
                                    Text(.safetyRemove)
                                }
                            }
                        }
                    }
                }
            } header: {
                GroupTitle(title: String(localized: .safetyDevices))
            }
            .listRowBackground(Color.card)
            if sessions.count > 1 {
                Section {
                    Button(role: .destructive) {
                        asksToEnd = true
                    } label: {
                        Text(.safetyEndOthers).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .confirmationDialog(Text(.safetyEndOthersQuestion), isPresented: $asksToEnd, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            run { _ = try await $0.endOtherSessions().noContent }
                        } label: {
                            Text(.safetyEndOthers)
                        }
                    }
                }
                .listRowBackground(Color.card)
            }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.securityTitle)
        .sheet(isPresented: $changesPassword) { PasswordForm(hasPassword: directory.me?.hasPassword == true) }
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}

private struct PasswordForm: View {
    let hasPassword: Bool
    @Environment(Connection.self) private var connection
    @State private var current = ""
    @State private var new = ""

    var body: some View {
        FormSheet(.securityPasswordTitle, canSave: new.count >= 8 && (!hasPassword || !current.isEmpty)) {
            _ = try await connection.write { [current, new, hasPassword] in
                try await $0.changePassword(body: .json(.init(currentPassword: hasPassword ? current : nil, newPassword: new))).noContent
            }
        } content: {
            Section {
                if hasPassword { SecureField(text: $current) { Text(.securityPasswordCurrent) }.accessibilityLabel(Text(.securityPasswordCurrent)).textContentType(.password) }
                SecureField(text: $new) { Text(.securityPasswordNew) }.accessibilityLabel(Text(.securityPasswordNew)).textContentType(.newPassword)
            } footer: {
                Text(.securityPasswordDescription)
            }
            .listRowBackground(Color.card)
        }
        .presentationDetents([.medium])
    }
}

/// Who can sign in to the server, for its administrators.
struct UsersView: View {
    struct Content: Sendable {
        let users: [API.ManagedUser]
        let invitations: [API.Invitation]
    }
    fileprivate struct Shared: Identifiable {
        let id = UUID()
        let url: URL
        let hint: LocalizedStringResource
        var isReset = false
    }

    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var link: Shared?
    @State private var disabling: API.ManagedUser?

    var body: some View {
        AppList(loader) { client in
            async let users = client.listUsers().ok.body.json
            async let invitations = client.listInvitations().ok.body.json
            return try await Content(users: users, invitations: invitations.filter { $0.status == .pending })
        } content: { content in
            Section { ForEach(content.users, id: \.id) { row($0) } }.listRowBackground(Color.card)
            if !content.invitations.isEmpty {
                Section {
                    ForEach(content.invitations, id: \.id) { invitation in
                        Reflow {
                            Row(title: Text(.peopleInvitation), subtitle: Text(.peopleExpires(when: invitation.expiresAt.formatted(.relative(presentation: .named))))) {
                                SolidTile("envelope", .hueOrangeSolid)
                            } trailing: {
                                EmptyView()
                            }
                            Button {
                                run { _ = try await $0.revokeInvitation(path: .init(invitationId: invitation.id)).noContent }
                            } label: {
                                Text(.actionCancel)
                            }.buttonStyle(.borderless).tint(.danger)
                        }
                    }
                } header: {
                    GroupTitle(title: String(localized: .peoplePending))
                }
                .listRowBackground(Color.card)
            }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.setUsers)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    invite()
                } label: {
                    Label {
                        Text(.peopleInviteTitle)
                    } icon: {
                        Image(systemName: "plus")
                    }
                }.disabled(submitter.isBusy)
            }
        }
        .sheet(item: $link) { LinkSheet(link: $0) }
        .confirmationDialog(
            Text(.usersConfirmDisable(name: disabling?.displayName ?? "")),
            isPresented: Binding {
                disabling != nil
            } set: {
                if !$0 { disabling = nil }
            }, titleVisibility: .visible,
            presenting: disabling
        ) { user in
            Button(role: .destructive) {
                set(user, disabled: true)
            } label: {
                Text(.usersDisable)
            }
        }
    }

    private func row(_ user: API.ManagedUser) -> some View {
        let isMe = user.id == directory.me?.id
        return HStack {
            Row(
                title: Text(user.displayName),
                subtitle: Text(user.disabled ? String(localized: .usersDisabledBadge) : user.isAdmin ? String(localized: isMe ? .householdAdminYou : .householdAdmin) : user.login)
            ) {
                Avatar(user.displayName, hue: directory.hue(of: user.id))
            } trailing: {
                EmptyView()
            }
            .opacity(user.disabled ? 0.5 : 1)
            if !isMe {
                MoreMenu(subject: user.displayName) {
                    // someone who cannot sign in has no use for a new password
                    if !user.disabled {
                        Button {
                            reset(user)
                        } label: {
                            Label {
                                Text(.usersResetPassword)
                            } icon: {
                                Image(systemName: "key")
                            }
                        }
                    }
                    if user.disabled {
                        Button {
                            set(user, disabled: false)
                        } label: {
                            Label {
                                Text(.usersEnable)
                            } icon: {
                                Image(systemName: "checkmark.circle")
                            }
                        }
                    } else {
                        Button(role: .destructive) {
                            disabling = user
                        } label: {
                            Label {
                                Text(.usersDisable)
                            } icon: {
                                Image(systemName: "nosign")
                            }
                        }
                    }
                }
            }
        }
    }

    private func page(_ path: String, _ name: String, _ token: String) -> URL {
        connection.server.url.appending(path: path).appending(queryItems: [.init(name: name, value: token)])
    }

    private func invite() {
        Task {
            await submitter.run {
                let created = try await connection.write { try await $0.createInvitation(body: .json(.init())).created.body.json }
                link = Shared(url: page("register", "invite", created.value2.token), hint: .peopleInviteMessage)
            }
        }
    }

    private func reset(_ user: API.ManagedUser) {
        Task {
            await submitter.run {
                let created = try await connection.write { try await $0.createPasswordReset(path: .init(userId: user.id)).created.body.json }
                link = Shared(url: page("reset-password", "token", created.token), hint: .peopleResetHint(name: user.displayName), isReset: true)
            }
        }
    }

    private func set(_ user: API.ManagedUser, disabled: Bool) { run { _ = try await $0.updateUser(path: .init(userId: user.id), body: .json(.init(disabled: disabled))).ok } }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}

/// A secret link, shown once, to hand to one person.
private struct LinkSheet: View {
    let link: UsersView.Shared
    /// Until then closing the sheet loses the link.
    @State private var isTaken = false
    @State private var isCopied = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    Image(systemName: link.isReset ? "key" : "envelope").font(.largeTitle).foregroundStyle(.onSoftTint).frame(width: 96, height: 96).background(
                        .softTint, in: .circle
                    )
                    .accessibilityHidden(true)
                    Text(link.isReset ? .peopleResetHeadline : .peopleInviteHeadline).font(.title3.bold())
                    Text(link.hint).font(.subheadline).foregroundStyle(.secondaryInk)
                    ShareLink(item: link.url) { Text(.peopleShare).mainAction() }.buttonStyle(.main).simultaneousGesture(TapGesture().onEnded { isTaken = true })
                    Button {
                        UIPasteboard.general.setItems(
                            [[UIPasteboard.typeAutomatic: link.url.absoluteString]], options: [.expirationDate: Date.now.addingTimeInterval(600), .localOnly: true])
                        isTaken = true
                        isCopied = true
                    } label: {
                        Text(isCopied ? .actionCopied : .actionCopy).frame(minHeight: 44)
                    }
                }
                .multilineTextAlignment(.center)
                .padding(20)
            }
            .background(.appBackground)
            .screenTitle(link.isReset ? .usersResetPassword : .inviteTitle)
            .interactiveDismissDisabled(!isTaken)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
    }
}

/// The banks that feed the Accounts. Signing in to a bank happens on the server's page.
struct BanksView: View {
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.BankConnection]>()
    @State private var submitter = Submitter()
    @State private var page: Page?
    @State private var mapped: Mapped?
    @State private var removed: API.BankConnection?

    private struct Mapped: Identifiable {
        let bank: API.BankConnection
        var id: String { bank.id }
    }
    struct Page: Identifiable {
        let url: URL
        var id: URL { url }
    }

    var body: some View {
        AppList(loader) {
            try await $0.listConnections().ok.body.json
        } content: { banks in
            ForEach(banks, id: \.id) { bank in Section { card(bank) }.listRowBackground(Color.card) }
            if !banks.isEmpty {
                Section {
                } footer: {
                    Text(.bankFooter)
                }
                BareSection { connect }
            }
        }
        .beforeRefresh { await sync() }
        .overlay {
            if loader.value?.isEmpty == true { MessageState(look: Look("building.columns", .green), title: .bankNone, message: .bankNoneMessage) { connect } }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.setBanks)
        .confirmationDialog(Text(.bankRemoveQuestion(name: removed?.institutionName ?? "")), item: $removed, titleVisibility: .visible) { bank in
            Button(role: .destructive) {
                run { _ = try await $0.deleteConnection(path: .init(connectionId: bank.id)).noContent }
            } label: {
                Text(.bankRemove)
            }
        } message: { _ in
            Text(.bankRemoveMessage)
        }
        .sheet(item: $mapped) { BankMapping(bank: $0.bank, banks: loader.value ?? []).environment(directory) }
        .sheet(item: $page, onDismiss: { connection.changed() }) { SafariView(url: $0.url).ignoresSafeArea() }
    }

    private var connect: some View {
        Button {
            open()
        } label: {
            Text(.bankConnect).mainAction()
        }.buttonStyle(.main)
    }

    private func open(_ id: String? = nil) {
        let list = connection.server.url.appending(path: "settings/connections")
        page = Page(url: id.map { list.appending(path: $0) } ?? list)
    }

    /// Asks every bank for its last lines, then reads the list again.
    private func sync() async {
        await submitter.run {
            var failure: (any Error)?
            // a bank that waits for its User is not asked, and one that fails does not stop the others
            for bank in loader.value ?? [] where bank.status != .loginRequired && bank.attention != .loginRequired && bank.attention != .toMap {
                do { _ = try await connection.client.syncConnection(path: .init(connectionId: bank.id)).ok } catch { failure = error }
            }
            if let failure { throw failure }
        }
        connection.changed()
    }

    @ViewBuilder private func card(_ bank: API.BankConnection) -> some View {
        let isWrong = bank.attention != nil || bank.status != .ok
        HStack {
            Row(title: Text(bank.institutionName).fontWeight(.semibold), subtitle: Text(state(bank)).foregroundStyle(isWrong ? AnyShapeStyle(.danger) : AnyShapeStyle(.accent))) {
                IconTile(isWrong ? Look("bolt.horizontal", .red) : Look("building.columns", .green))
            } trailing: {
                EmptyView()
            }
            menu(bank)
        }
        if bank.attention == .loginRequired || bank.status == .loginRequired {
            Button {
                open(bank.id)
            } label: {
                Text(.bankReconnect).mainAction()
            }.buttonStyle(.main)
        } else if bank.attention == .toMap {
            Button {
                mapped = Mapped(bank: bank)
            } label: {
                Text(.bankFinish).mainAction()
            }.buttonStyle(.main)
        }
        ForEach(bank.accounts, id: \.externalId) { linked in
            let account = directory.account(linked.accountId ?? linked.sharedAccountId)
            LabeledContent {
                if let account { AmountText(account.balance).foregroundStyle(.ink) } else { Text(linked.ignored ? .bankIgnored : .bankToChoose) }
            } label: {
                Text(account?.name ?? linked.name)
            }
        }
        if bank.resyncing == true { Text(.bankRefreshRunning).font(.footnote).foregroundStyle(.secondaryInk) }
        if bank.skipped > 0 { Text(.bankSkipped(count: bank.skipped)).font(.footnote).foregroundStyle(.secondaryInk) }
    }

    private func menu(_ bank: API.BankConnection) -> some View {
        MoreMenu(subject: bank.institutionName) {
            item(.bankManageAccounts, "creditcard") { mapped = Mapped(bank: bank) }
            if bank.resyncing != true, bank.attention != .toMap {
                item(.bankRefresh, "arrow.clockwise") { run { _ = try await $0.refreshConnection(path: .init(connectionId: bank.id)).accepted } }
            }
            item(.serverWeb, "safari") { open(bank.id) }
            Button(role: .destructive) {
                removed = bank
            } label: {
                Label {
                    Text(.bankRemove)
                } icon: {
                    Image(systemName: "trash")
                }
            }
        }
    }

    private func item(_ title: LocalizedStringResource, _ symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Label {
                Text(title)
            } icon: {
                Image(systemName: symbol)
            }
        }
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }

    private func state(_ bank: API.BankConnection) -> LocalizedStringResource {
        let when = bank.lastSyncAt?.formatted(.relative(presentation: .named))
        return switch bank.attention {
        case .loginRequired: .bankNeedsLogin
        case .toMap: .bankNeedsMap
        case .stale: when.map { .bankStale(when: $0) } ?? .bankNever
        case nil: bank.status == .error ? .bankFailed : when.map { .bankUpdated(when: $0) } ?? .bankNever
        }
    }
}
