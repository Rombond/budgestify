import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// A Member of a Household: their role, and how they leave it.
struct MemberSheet: View {
    let household: API.Household
    let member: API.Member
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var asksToLeave = false
    @State private var asksToStepDown = false
    /// A Household keeps an admin.
    @State private var isLastAdmin = false

    var body: some View {
        let isMe = member.userId == directory.me?.id
        let isAdmin = directory.isAdmin(of: household.id)
        // read again after a change of role
        let role = directory.members[household.id]?.first { $0.userId == member.userId }?.role ?? member.role
        NavigationStack {
            List {
                BareSection {
                    VStack(spacing: 8) {
                        Avatar(member.displayName, hue: directory.hue(of: member.userId), size: 72)
                        Text(member.displayName).font(.title2.bold())
                        Text(member.login).foregroundStyle(.secondaryInk)
                    }
                    .frame(maxWidth: .infinity)
                    .accessibilityElement(children: .combine)
                }
                Section {
                    if isAdmin {
                        Picker(
                            selection: Binding {
                                role
                            } set: { new in
                                if isMe, new != .admin { asksToStepDown = true } else { set(new) }
                            }
                        ) {
                            Text(.inviteMember).tag(API.Role.member)
                            Text(.inviteAdmin).tag(API.Role.admin)
                        } label: {
                            Text(.inviteRole)
                        }
                        .confirmationDialog(Text(.householdsConfirmLowerRole), isPresented: $asksToStepDown, titleVisibility: .visible) {
                            Button(role: .destructive) {
                                set(.member)
                            } label: {
                                Text(.memberStepDown)
                            }
                        }
                    } else {
                        LabeledContent {
                            Text(role == .admin ? .inviteAdmin : .inviteMember)
                        } label: {
                            Text(.inviteRole)
                        }
                    }
                } footer: {
                    Text(.memberRoleHint)
                }
                .listRowBackground(Color.card)
                if isMe || isAdmin {
                    Section {
                        Button(role: .destructive) {
                            asksToLeave = true
                        } label: {
                            Text(household.kind == .trip ? (isMe ? .householdsLeave : .householdsRemove) : isMe ? .memberLeave : .memberRemove).frame(maxWidth: .infinity)
                        }
                        .tint(.danger)
                        .confirmationDialog(Text(isMe ? .householdsConfirmLeave : .householdsConfirmRemove), isPresented: $asksToLeave, titleVisibility: .visible) {
                            Button(role: .destructive) {
                                leave(isMe)
                            } label: {
                                Text(isMe ? .householdsLeave : .householdsRemove)
                            }
                        } message: {
                            Text(.memberLeaveMessage)
                        }
                    }
                    .listRowBackground(Color.card)
                }
            }
            .appListStyle()
            .screenTitle(.householdMember)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .alert(Text(.householdsRoleLastAdmin), isPresented: $isLastAdmin) {}
    }

    private func set(_ role: API.Role) {
        Task {
            await submitter.run { [household, member] in
                _ = try await connection.write { try await $0.setMemberRole(path: .init(householdId: household.id, userId: member.userId), body: .json(.init(role: role))).ok }
            }
            explainLastAdmin()
            await directory.load()
        }
    }

    private func leave(_ isMe: Bool) {
        Task {
            let hasLeft = await submitter.run { [household, member] in
                _ = try await connection.write { try await $0.removeMember(path: .init(householdId: household.id, userId: member.userId)).noContent }
            }
            explainLastAdmin()
            guard hasLeft else { return }
            if isMe { router.close(.trip(id: household.id)) }
            dismiss()
        }
    }

    private func explainLastAdmin() {
        guard case .refused(let refusal) = submitter.failure, refusal.code == "conflict" else { return }
        submitter.failure = nil
        isLastAdmin = true
    }
}

/// The people of a Household. One opens their sheet; an admin can remove a Guest.
struct PeopleSection<Trailing: View>: View {
    let household: API.Household
    var guests: [API.Guest] = []
    @ViewBuilder let trailing: (API.Member) -> Trailing
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @State private var submitter = Submitter()
    @State private var leaving: API.Guest?

    var body: some View {
        let isAdmin = directory.isAdmin(of: household.id)
        Section {
            ForEach(directory.members[household.id] ?? [], id: \.userId) { member in
                Button {
                    router.sheet = .member(household, member)
                } label: {
                    HStack {
                        Row(title: Text(member.displayName), subtitle: Text(role(member))) {
                            Avatar(member.displayName, hue: directory.hue(of: member.userId))
                        } trailing: {
                            trailing(member)
                        }
                        Chevron()
                    }
                }
                .foregroundStyle(.primary)
            }
            ForEach(guests, id: \.id) { guest in
                HStack {
                    Row(title: Text(guest.name), subtitle: Text(.splitGuest)) {
                        Avatar(guest.name, hue: directory.hue(of: guest.id))
                    } trailing: {
                        EmptyView()
                    }
                    if isAdmin { MoreMenu(subject: guest.name) { remove(guest) } }
                }
                .swipeActions(allowsFullSwipe: false) { if isAdmin { remove(guest, isSwipe: true) } }
                .contextMenu { if isAdmin { remove(guest) } }
                .confirmationDialog(Text(.guestsConfirmRemove), isPresented: $leaving.isSet(to: guest), titleVisibility: .visible) {
                    Button(role: .destructive) {
                        Task {
                            await submitter.run { [household] in
                                _ = try await connection.write { try await $0.removeGuest(path: .init(householdId: household.id, guestId: guest.id)).noContent }
                            }
                        }
                    } label: {
                        Text(.guestsRemove)
                    }
                }
            }
        } header: {
            SectionTitle(title: .householdMembers) {
                if isAdmin {
                    Button {
                        router.sheet = .invite(householdID: household.id)
                    } label: {
                        Text(.householdInvite)
                    }
                }
            }
        }
        .listRowBackground(Color.card)
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
    }

    /// A swipe with the destructive role would take the row away before the answer, and the question with it.
    private func remove(_ guest: API.Guest, isSwipe: Bool = false) -> some View {
        Button(role: isSwipe ? nil : .destructive) {
            leaving = guest
        } label: {
            Label {
                Text(.guestsRemove)
            } icon: {
                Image(systemName: "person.badge.minus")
            }
        }.tint(.danger)
    }

    private func role(_ member: API.Member) -> LocalizedStringResource {
        let isMe = member.userId == directory.me?.id
        return member.role == .admin ? (isMe ? .householdAdminYou : .householdAdmin) : (isMe ? .householdMemberYou : .householdMember)
    }
}
