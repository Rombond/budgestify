import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Creates a Household or a trip, or changes its name.
struct HouseholdForm: View {
    let kind: API.HouseholdKind
    var household: API.Household?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var name = ""
    @State private var currency = ""
    @State private var isArchived = false
    @FocusState private var isFocused: Bool

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(household != nil ? .newHouseholdRename : kind == .trip ? .newHouseholdTrip : .newHouseholdTitle, canSave: !trimmed.isEmpty && !currency.isEmpty) {
            let input = API.HouseholdInput(
                name: trimmed, referenceCurrency: currency, kind: kind, timezone: household?.timezone ?? directory.me?.timezone ?? TimeZone.current.identifier,
                archived: household == nil ? nil : isArchived)
            _ = try await connection.write { [household] client in
                if let household {
                    _ = try await client.updateHousehold(path: .init(householdId: household.id), body: .json(input)).ok
                } else {
                    _ = try await client.createHousehold(body: .json(input)).created
                }
            }
        } content: {
            Section {
                TextField(text: $name) { Text(.newHouseholdName) }.focused($isFocused)
                CurrencyPicker(title: .newHouseholdCurrency, currency: $currency)
                if household != nil, kind == .trip { Toggle(isOn: $isArchived) { Text(.newHouseholdArchive) } }
            }
            .listRowBackground(Color.card)
        }
        .presentationDetents([.medium])
        .onAppear {
            name = household?.name ?? ""
            currency = household?.referenceCurrency ?? directory.currency
            isArchived = household?.archived ?? false
            isFocused = household == nil
        }
    }
}

/// The currencies by name, those already used first.
struct CurrencyPicker: View {
    let title: LocalizedStringResource
    @Binding var currency: String
    @Environment(Directory.self) private var directory
    @Environment(\.locale) private var locale

    var body: some View {
        let used = Set(directory.accounts.map(\.currency) + [directory.currency])
        let known = Money.currencies.sorted { name($0).localizedStandardCompare(name($1)) == .orderedAscending }
        Picker(selection: $currency) {
            ForEach(known.filter(used.contains) + known.filter { !used.contains($0) }, id: \.self) { Text("\(name($0)) (\($0))").tag($0) }
        } label: {
            Text(title)
        }
        .pickerStyle(.navigationLink)
    }

    private func name(_ code: String) -> String { capitalizedFirst(locale.localizedString(forCurrencyCode: code) ?? code) }
}

/// Invites someone who has an account on the server, and shows who has not answered yet.
struct InviteSheet: View {
    let household: API.Household
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.SentHouseholdInvitation]>()
    @State private var submitter = Submitter()
    @State private var login = ""
    @State private var role = API.Role.member
    @State private var isSent = false

    var body: some View {
        let trimmed = login.trimmingCharacters(in: .whitespaces)
        NavigationStack {
            AppList(loader) { [household] in
                try await $0.listHouseholdInvitations(path: .init(householdId: household.id)).ok.body.json
            } content: { pending in
                BareSection {
                    VStack(spacing: 8) {
                        Image(systemName: "envelope").font(.largeTitle).foregroundStyle(.onSoftTint).frame(width: 96, height: 96).background(.softTint, in: .circle)
                            .accessibilityHidden(true)
                        Text(.inviteHeadline).font(.title3.bold())
                        Text(.inviteMessage).font(.subheadline).foregroundStyle(.secondaryInk)
                    }
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: .infinity)
                }
                Section {
                    TextField(text: $login) { Text(.inviteLogin) }.textContentType(.username).textInputAutocapitalization(.never).autocorrectionDisabled()
                    Picker(selection: $role) {
                        Text(.inviteMember).tag(API.Role.member)
                        Text(.inviteAdmin).tag(API.Role.admin)
                    } label: {
                        Text(.inviteRole)
                    }
                } footer: {
                    Text(.inviteLoginHint)
                }
                .listRowBackground(Color.card)
                BareSection {
                    Button {
                        Task {
                            let isSaved = await submitter.run {
                                _ = try await connection.write { [household, role] in
                                    try await $0.inviteMember(path: .init(householdId: household.id), body: .json(.init(login: trimmed, role: role))).accepted
                                }
                            }
                            if isSaved {
                                login = ""
                                isSent.toggle()
                            }
                        }
                    } label: {
                        Text(.inviteSend).mainAction(isBusy: submitter.isBusy)
                    }
                    .buttonStyle(.main)
                    .disabled(trimmed.isEmpty || submitter.isBusy)
                }
                if !pending.isEmpty {
                    Section {
                        ForEach(pending, id: \.id) { invitation in PendingInvitation(householdID: household.id, invitation: invitation) }
                    } header: {
                        GroupTitle(title: String(localized: .invitePending))
                    }
                    .listRowBackground(Color.card)
                }
            }
            .screenTitle(.inviteTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .sensoryFeedback(.success, trigger: isSent)
        .failureAlert(submitter)
    }
}

private struct PendingInvitation: View {
    let householdID: String
    let invitation: API.SentHouseholdInvitation
    @Environment(Connection.self) private var connection
    @State private var submitter = Submitter()

    private var subtitle: LocalizedStringResource {
        guard invitation.status == .pending else { return .inviteUndelivered }
        return .inviteExpires(
            role: String(localized: invitation.role == .admin ? .inviteAdmin : .inviteMember), date: invitation.expiresAt.formatted(date: .abbreviated, time: .omitted))
    }

    var body: some View {
        HStack {
            Row(title: Text(invitation.inviteeLogin), subtitle: Text(subtitle)) {
                EmptyView()
            } trailing: {
                EmptyView()
            }
            Button(role: .destructive) {
                Task {
                    await submitter.run {
                        _ = try await connection.write { [householdID, invitation] in
                            try await $0.revokeHouseholdInvitation(path: .init(householdId: householdID, invitationId: invitation.id)).noContent
                        }
                    }
                }
            } label: {
                Text(.inviteRevoke)
            }
            .buttonStyle(.borderless)
            .tint(.danger)
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
    }
}

/// Adds someone to a trip by name only.
struct GuestForm: View {
    let householdID: String
    @Environment(Connection.self) private var connection
    @State private var name = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(.newHouseholdGuest, canSave: !trimmed.isEmpty) {
            _ = try await connection.write { [householdID] in try await $0.createGuest(path: .init(householdId: householdID), body: .json(.init(name: trimmed))).created }
        } content: {
            Section {
                TextField(text: $name) { Text(.newHouseholdName) }.textContentType(.name).focused($isFocused).listRowBackground(Color.card)
            } footer: {
                Text(.newHouseholdGuestHint)
            }
        }
        .presentationDetents([.medium])
        .onAppear { isFocused = true }
    }
}
