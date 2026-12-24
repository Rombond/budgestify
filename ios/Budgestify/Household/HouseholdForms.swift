import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Creates a Household or a trip, or changes one.
struct HouseholdForm: View {
    let kind: API.HouseholdKind
    var household: API.Household?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var currency = ""
    @State private var timezone = TimeZone.current.identifier
    @State private var isArchived = false
    @State private var submitter = Submitter()
    @State private var asksToDelete = false
    /// The server refused to delete it: something was recorded in it.
    @State private var isUsed = false
    @FocusState private var isFocused: Bool

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(household != nil ? .newHouseholdRename : kind == .trip ? .newHouseholdTrip : .newHouseholdTitle, canSave: !trimmed.isEmpty && !currency.isEmpty, typed: [name]) {
            let input = API.HouseholdInput(name: trimmed, referenceCurrency: currency, kind: kind, timezone: timezone, archived: household == nil ? nil : isArchived)
            _ = try await connection.write { [household] client in
                if let household {
                    _ = try await client.updateHousehold(path: .init(householdId: household.id), body: .json(input)).ok
                } else {
                    _ = try await client.createHousehold(body: .json(input)).created
                }
            }
        } content: {
            Section {
                TextField(text: $name) { Text(.newHouseholdName) }.accessibilityLabel(Text(.newHouseholdName)).focused($isFocused)
                CurrencyPicker(title: .newHouseholdCurrency, currency: $currency)
                if let household {
                    NavigationLink {
                        RatesView(household: household)
                    } label: {
                        Text(.fxTitle)
                    }
                }
                if household != nil { TimeZonePicker(title: .meTimezone, timezone: $timezone) }
            } footer: {
                if household != nil { Text(.householdsTimezoneHint) }
            }
            .listRowBackground(Color.card)
            if household != nil {
                Section {
                    Toggle(isOn: $isArchived) { Text(kind == .trip ? .newHouseholdArchive : .householdsArchive) }
                } footer: {
                    Text(.householdsArchiveHint)
                }
                .listRowBackground(Color.card)
                Section {
                    Button(role: .destructive) {
                        asksToDelete = true
                    } label: {
                        Text(.actionDelete).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .confirmationDialog(Text(.householdDeleteQuestion(household: household?.name ?? "")), isPresented: $asksToDelete, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            delete()
                        } label: {
                            Text(.householdsDeleteConfirm)
                        }
                    }
                }
                .listRowBackground(Color.card)
            }
        }
        .presentationDetents(household == nil ? [.medium] : [.medium, .large])
        .failureAlert(submitter)
        .alert(Text(.householdsDeleteUsed), isPresented: $isUsed) {}
        .onAppear {
            name = household?.name ?? ""
            currency = household?.referenceCurrency ?? directory.currency
            timezone = household?.timezone ?? directory.me?.timezone ?? TimeZone.current.identifier
            isArchived = household?.archived ?? false
            isFocused = household == nil
        }
    }

    private func delete() {
        guard let household else { return }
        Task {
            if await submitter.run({ _ = try await connection.write { try await $0.deleteHousehold(path: .init(householdId: household.id)).noContent } }) {
                router.close(.trip(id: household.id))
                dismiss()
            } else if case .refused(let refusal) = submitter.failure, refusal.code == "conflict" {
                submitter.failure = nil
                isUsed = true
            }
        }
    }
}

struct TimeZonePicker: View {
    let title: LocalizedStringResource
    @Binding var timezone: String
    /// What an empty choice stands for.
    var automatic: LocalizedStringResource?

    var body: some View {
        let known = TimeZone.knownTimeZoneIdentifiers
        Picker(selection: $timezone) {
            if let automatic { Text(automatic).tag("") }
            ForEach(known + (known.contains(timezone) || timezone.isEmpty ? [] : [timezone]), id: \.self) { Text($0.replacing("_", with: " ")).tag($0) }
        } label: {
            Text(title)
        }
        .pickerStyle(.navigationLink)
    }
}

/// The currencies by name, those already used first.
struct CurrencyPicker: View {
    let title: LocalizedStringResource
    @Binding var currency: String
    /// What an empty choice stands for.
    var automatic: LocalizedStringResource?
    @Environment(Directory.self) private var directory
    @Environment(\.locale) private var locale

    var body: some View {
        let used = Set(directory.accounts.map(\.currency) + [directory.currency])
        let known = known
        Picker(selection: $currency) {
            if let automatic { Text(automatic).tag("") }
            ForEach(known.filter(used.contains) + known.filter { !used.contains($0) }, id: \.self) { Text("\(name($0)) (\($0))").tag($0) }
        } label: {
            Text(title)
        }
        .pickerStyle(.navigationLink)
    }

    /// Sorted once by language: the form is drawn again at each letter typed in it.
    private static var sorted: [String: [String]] = [:]

    private var known: [String] {
        if let known = Self.sorted[locale.identifier] { return known }
        let known = Money.currencies.map { (code: $0, name: name($0)) }.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }.map(\.code)
        Self.sorted[locale.identifier] = known
        return known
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
    @State private var from: Day?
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
                    TextField(text: $login) { Text(.inviteLogin) }.accessibilityLabel(Text(.inviteLogin)).textContentType(.username).textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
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
                if household.kind == .trip { ArrivalSection(householdID: household.id, from: $from) }
                BareSection {
                    Button {
                        Task {
                            let isSaved = await submitter.run {
                                _ = try await connection.write { [household, role, from] in
                                    try await $0.inviteMember(path: .init(householdId: household.id), body: .json(.init(login: trimmed, role: role, from: from))).accepted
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
        Reflow {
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
            .about(Text(invitation.inviteeLogin))
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
    }
}

/// From which day someone who joins a trip shares its expenses.
private struct ArrivalSection: View {
    let householdID: String
    @Binding var from: Day?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var settlements = Loader<[API.Settlement]>()

    var body: some View {
        // what was already paid back is divided again when they were there for it
        let reopens = (settlements.value ?? []).contains { payment in payment.status != .cancelled && (from.map { payment.date >= $0 } ?? true) }
        Section {
            Toggle(
                isOn: Binding {
                    from == nil
                } set: {
                    from = $0 ? nil : directory.today
                }
            ) { Text(.guestAllAlong) }
            if let day = from {
                DayPicker(
                    title: .guestFrom,
                    day: Binding {
                        day
                    } set: {
                        from = $0
                    })
            }
        } footer: {
            if reopens { Text(.guestsReopens).foregroundStyle(.danger) } else if from == nil { Text(.guestAllAlongHint) }
        }
        .listRowBackground(Color.card)
        .task { await settlements.load(connection.client) { [householdID] in try await $0.listSettlements(path: .init(householdId: householdID)).ok.body.json } }
    }
}

/// Adds someone to a trip by name only.
struct GuestForm: View {
    let householdID: String
    @Environment(Connection.self) private var connection
    @State private var name = ""
    @State private var from: Day?
    @FocusState private var isFocused: Bool

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(.newHouseholdGuest, canSave: !trimmed.isEmpty, typed: [name]) {
            _ = try await connection.write { [householdID, from] in
                try await $0.createGuest(path: .init(householdId: householdID), body: .json(.init(name: trimmed, from: from))).created
            }
        } content: {
            Section {
                TextField(text: $name) { Text(.newHouseholdName) }.accessibilityLabel(Text(.newHouseholdName)).textContentType(.name).focused($isFocused).listRowBackground(
                    Color.card)
            } footer: {
                Text(.newHouseholdGuestHint)
            }
            ArrivalSection(householdID: householdID, from: $from)
        }
        .presentationDetents([.medium, .large])
        .onAppear { isFocused = true }
    }
}
