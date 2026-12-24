import BudgestifyCore
import SwiftUI

/// From nothing to a signed-in User: the server, then a password, SSO or an invitation.
struct SignInFlow: View {
    @Environment(Session.self) private var session
    @State private var path: [Step] = []

    enum Step: Hashable {
        case register(ServerAddress, invitation: String?)
        case invitation
    }

    var body: some View {
        NavigationStack(path: $path) {
            Group {
                if let server = session.server {
                    SignInView(server: server)
                } else {
                    StartView(open: { path.append($0) })
                }
            }
            .navigationDestination(for: Step.self) { step in
                switch step {
                case .register(let address, let invitation): RegisterView(address: address, invitation: invitation)
                case .invitation: InvitationView { path.append(.register($0.address, invitation: $0.token)) }
                }
            }
        }
    }
}

/// A column that stays readable on any width, over the app's background.
struct SignInColumn<Content: View, Actions: View>: View {
    @ViewBuilder let content: Content
    @ViewBuilder let actions: Actions

    var body: some View {
        ScrollView {
            VStack(spacing: 20) { content }
                .frame(maxWidth: 480)
                .padding()
                .frame(maxWidth: .infinity)
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .safeAreaBar(edge: .bottom) { VStack(spacing: 8) { actions }.padding() }
        .background(.appBackground)
    }
}

/// Fields one above the other on a card, each with its name.
struct FieldCard<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        VStack(spacing: 0) {
            Group(subviews: content) { fields in
                ForEach(fields) { field in
                    field.padding(.horizontal, 16).padding(.vertical, 8).frame(minHeight: 52)
                    if field.id != fields.last?.id { Divider().overlay(.hairline).padding(.leading, 16) }
                }
            }
        }
        .background(.card, in: .rect(cornerRadius: 24))
    }
}

/// A named field; the name goes above at the largest text sizes.
struct NamedField<Field: View>: View {
    let name: LocalizedStringResource
    @ViewBuilder let field: Field
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout(spacing: 16))
        layout {
            Text(name).foregroundStyle(.secondaryInk).accessibilityHidden(true)
            field.accessibilityLabel(Text(name)).multilineTextAlignment(typeSize.isAccessibilitySize ? .leading : .trailing).frame(maxWidth: .infinity)
        }
    }
}

/// Said wherever a password is typed for a server reached with plain http.
struct EncryptionWarning: View {
    let address: ServerAddress

    var body: some View {
        if !address.isEncrypted {
            Label {
                Text(.startNotEncrypted)
            } icon: {
                Image(systemName: "lock.open")
            }
            .font(.footnote)
            .foregroundStyle(.danger)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct ProblemText: View {
    let failure: Failure?

    var body: some View {
        if let failure {
            Label {
                Text(failure.message)
            } icon: {
                Image(systemName: "exclamationmark.circle")
            }
            .font(.footnote)
            .foregroundStyle(.danger)
            .frame(maxWidth: .infinity, alignment: .leading)
            .announces(failure.message)
        }
    }
}

extension View {
    /// Has VoiceOver read what just appeared, or changed, away from where it is.
    func announces(_ text: LocalizedStringResource) -> some View {
        onChange(of: text, initial: true) { AccessibilityNotification.Announcement(String(localized: text)).post() }
    }
}
