import AuthenticationServices
import BudgestifyAPI
import BudgestifyCore
import SwiftUI

struct SignInView: View {
    let server: ServerAddress

    @Environment(Session.self) private var session
    @Environment(\.webAuthenticationSession) private var loginBrowser
    @State private var login = ""
    @State private var password = ""
    @State private var hasSSO = false
    @State private var isWorking = false
    @State private var failure: Failure?
    @FocusState private var focus: Field?

    private enum Field { case login, password }
    private var canSignIn: Bool { !login.isEmpty && !password.isEmpty && !isWorking }

    var body: some View {
        SignInColumn {
            VStack(spacing: 8) {
                AppMark().padding(.bottom, 12)
                Text(.authLoginTitle).font(.largeTitle.bold()).accessibilityAddTraits(.isHeader)
                Text(server.name).foregroundStyle(.secondaryInk)
            }
            .multilineTextAlignment(.center)
            .padding(.top, 24)
            if session.hasExpired {
                Text(.signInExpired)
                    .foregroundStyle(.onSoftTint)
                    .padding(16)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(.softTint, in: .rect(cornerRadius: 24))
            }
            FieldCard {
                NamedField(name: .authFieldLogin) {
                    TextField(text: $login, prompt: Text(verbatim: "")) { Text(.authFieldLogin) }
                        .textContentType(.username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.next)
                        .focused($focus, equals: .login)
                        .onSubmit { focus = .password }
                }
                NamedField(name: .authFieldPassword) {
                    SecureField(text: $password, prompt: Text(verbatim: "")) { Text(.authFieldPassword) }
                        .textContentType(.password)
                        .submitLabel(.go)
                        .focused($focus, equals: .password)
                        .onSubmit { if canSignIn { signIn() } }
                }
            }
            EncryptionWarning(address: server)
            ProblemText(failure: failure)
            VStack(spacing: 12) {
                Button(action: signIn) {
                    if isWorking { ProgressView().mainAction() } else { Text(.authLoginSubmit).mainAction() }
                }
                .buttonStyle(.main)
                .disabled(!canSignIn)
                if hasSSO {
                    Button(action: signInWithSSO) { Text(.signInWithSSO).mainAction() }
                        .buttonStyle(.glass)
                        .controlSize(.large)
                        .disabled(isWorking)
                }
            }
        } actions: {
            Button(action: session.forgetServer) { Text(.signInChangeServer).mainAction() }
                .buttonStyle(.borderless)
                .controlSize(.large)
        }
        .toolbar(.hidden, for: .navigationBar)
        .task {
            // asked until the server answers: it may be the only way in
            while !Task.isCancelled {
                if let found = try? await session.find(server) {
                    hasSSO = found.providers.oidc
                    return
                }
                try? await Task.sleep(for: .seconds(5))
            }
        }
    }

    private func signIn() {
        run { try await session.signIn(to: server, login: login, password: password) }
    }

    private func signInWithSSO() {
        run {
            let attempt = OIDCLogin(server: server)
            let callback = try await loginBrowser.authenticate(using: attempt.url, callback: .customScheme(OIDCLogin.callbackScheme), additionalHeaderFields: [:])
            try await session.finish(attempt, callback: callback)
        }
    }

    private func run(_ attempt: @escaping () async throws -> Void) {
        isWorking = true
        failure = nil
        Task {
            defer { isWorking = false }
            do { try await attempt() } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
                // the person closed the browser
            } catch { failure = Failure(error) }
        }
    }
}
