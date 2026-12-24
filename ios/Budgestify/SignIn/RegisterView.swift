import BudgestifyCore
import SwiftUI

/// A User made with an invitation, or the first one of a new server.
struct RegisterView: View {
    let address: ServerAddress
    let invitation: String?

    @Environment(Session.self) private var session
    @Environment(\.locale) private var locale
    @State private var login = ""
    @State private var displayName = ""
    @State private var password = ""
    @State private var isWorking = false
    @FocusState private var focus: Field?

    private enum Field { case login, name, password }
    @State private var failure: Failure?

    private var canRegister: Bool {
        !isWorking && !displayName.trimmingCharacters(in: .whitespaces).isEmpty && password.count >= 8
            && login.wholeMatch(of: /[A-Za-z0-9][A-Za-z0-9._@\-]{1,63}/) != nil
    }

    var body: some View {
        SignInColumn {
            VStack(spacing: 8) {
                AppMark().padding(.bottom, 12)
                Text(invitation == nil ? .authSetupTitle : .authRegisterTitle).font(.title2.bold()).accessibilityAddTraits(.isHeader)
                Text(invitation == nil ? .authSetupSubtitle : .authRegisterSubtitle).foregroundStyle(.secondaryInk)
                Text(address.name).font(.footnote).foregroundStyle(.secondaryInk)
            }
            .multilineTextAlignment(.center)
            VStack(alignment: .leading, spacing: 8) {
                FieldCard {
                    NamedField(name: .authFieldLogin) {
                        TextField(text: $login, prompt: Text(verbatim: "")) { Text(.authFieldLogin) }
                            .textContentType(.username)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .submitLabel(.next)
                            .focused($focus, equals: .login)
                            .onSubmit { focus = .name }
                    }
                    NamedField(name: .authFieldDisplayName) {
                        TextField(text: $displayName, prompt: Text(verbatim: "")) { Text(.authFieldDisplayName) }
                            .textContentType(.givenName)
                            .submitLabel(.next)
                            .focused($focus, equals: .name)
                            .onSubmit { focus = .password }
                    }
                    NamedField(name: .authFieldPassword) {
                        SecureField(text: $password, prompt: Text(verbatim: "")) { Text(.authFieldPassword) }
                            .textContentType(.newPassword)
                            .submitLabel(.go)
                            .focused($focus, equals: .password)
                            .onSubmit { if canRegister { register() } }
                    }
                }
                Group {
                    Text(.authFieldLoginHint)
                    Text(.joinPasswordHint)
                }
                .font(.footnote)
                .foregroundStyle(.secondaryInk)
                .padding(.horizontal, 8)
            }
            EncryptionWarning(address: address)
            ProblemText(failure: failure)
        } actions: {
            Button(action: register) {
                if isWorking {
                    ProgressView().mainAction()
                } else {
                    Text(invitation == nil ? .authSetupSubmit : .authRegisterSubmit).mainAction()
                }
            }
            .buttonStyle(.main)
            .disabled(!canRegister)
        }
        .navigationTitle(Text(.joinTitle))
        .navigationBarTitleDisplayMode(.inline)
    }

    private func register() {
        isWorking = true
        failure = nil
        Task {
            defer { isWorking = false }
            do {
                try await session.register(
                    on: address, login: login, displayName: displayName.trimmingCharacters(in: .whitespaces), password: password,
                    invitation: invitation, locale: locale.language.languageCode?.identifier ?? "en")
            } catch { failure = Failure(error) }
        }
    }
}

/// Where the invitation link is pasted.
struct InvitationView: View {
    let open: (InvitationLink) -> Void
    @State private var typed = ""
    @State private var isInvalid = false

    var body: some View {
        SignInColumn {
            VStack(alignment: .leading, spacing: 8) {
                FieldCard {
                    TextField(text: $typed, prompt: Text(verbatim: "https://…"), axis: .vertical) { Text(.joinLink) }.accessibilityLabel(Text(.joinLink))
                        .keyboardType(.URL)
                        .textContentType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Text(isInvalid ? .joinLinkInvalid : .joinLinkHint)
                    .font(.footnote)
                    .foregroundStyle(isInvalid ? .danger : .secondaryInk)
                    .padding(.horizontal, 8)
            }
            PasteButton(payloadType: String.self) { texts in
                // called off the main actor
                Task { @MainActor in typed = texts.first ?? "" }
            }
            .buttonBorderShape(.capsule)
        } actions: {
            Button(action: next) { Text(.actionContinue).mainAction() }
                .buttonStyle(.main)
                .disabled(typed.isEmpty)
        }
        .navigationTitle(Text(.joinLink))
        .navigationBarTitleDisplayMode(.inline)
        .onChange(of: typed) { isInvalid = false }
    }

    private func next() {
        if let link = InvitationLink(typed: typed) { open(link) } else { isInvalid = true }
    }
}
