import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// The Households and trips the User is invited to, to join or to refuse. They expire: they are shown where they are looked for, not only in the settings.
struct InvitationsSection: View {
    @Environment(Directory.self) private var directory

    var body: some View {
        ForEach(directory.invitations, id: \.id) { invitation in Section { InvitationCard(invitation: invitation) }.listRowBackground(Color.softTint) }
    }
}

private struct InvitationCard: View {
    let invitation: API.HouseholdInvitation
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @State private var submitter = Submitter()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label {
                Text(.setInvited(name: invitation.invitedByName, household: invitation.householdName)).fontWeight(.semibold)
            } icon: {
                Image(systemName: "envelope")
            }
            Reflow(spacing: 10) {
                PillButton(title: .setAccept, isMain: true, action: join)
                PillButton(title: .setDecline, isMain: false, action: decline)
            }
        }
        .foregroundStyle(.onSoftTint)
        .padding(.vertical, 6)
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
    }

    /// Then shows what was joined.
    private func join() {
        Task {
            await submitter.run {
                let joined = try await connection.write { [invitation] in try await $0.acceptHouseholdInvitation(path: .init(invitationId: invitation.id)).ok.body.json }
                await directory.load()
                if joined.kind != .trip { directory.householdID = joined.id }
                // what was opened in the meantime stays
                guard router.openForms == 0 else { return }
                if case .settings = router.sheet { router.sheet = nil }
                guard router.sheet == nil else { return }
                router.tab = .household
                router.paths[.household] = joined.kind == .trip ? [.trip(id: joined.id)] : []
            }
        }
    }

    private func decline() {
        Task {
            await submitter.run {
                _ = try await connection.write { [invitation] in try await $0.declineHouseholdInvitation(path: .init(invitationId: invitation.id)).noContent }
            }
        }
    }
}
