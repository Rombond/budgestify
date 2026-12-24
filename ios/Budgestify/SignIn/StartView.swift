import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// First launch: where is the server?
struct StartView: View {
    let open: (SignInFlow.Step) -> Void

    @Environment(Session.self) private var session
    @State private var typed = ""
    @State private var search = Search.idle
    @FocusState private var isTyping: Bool

    private enum Search: Equatable {
        case idle, searching, notAnAddress
        case notFound(ServerAddress)
        case found(ServerAddress, version: String, isNew: Bool)
    }

    var body: some View {
        SignInColumn {
            HouseScene(height: 210)
                .frame(height: 224)
                .clipShape(.rect(cornerRadius: 30))
            VStack(spacing: 8) {
                Text(.startTitle).font(.largeTitle.bold()).accessibilityAddTraits(.isHeader)
                Text(.startSubtitle).foregroundStyle(.secondaryInk)
            }
            .multilineTextAlignment(.center)
            VStack(alignment: .leading, spacing: 8) {
                addressField
                status.font(.footnote).padding(.horizontal, 8)
            }
        } actions: {
            Button(action: next) { Text(.actionContinue).mainAction() }
                .buttonStyle(.main)
                .disabled(!canContinue)
            Button {
                open(.invitation)
            } label: {
                Text(.startHaveInvitation).mainAction()
            }
            .buttonStyle(.borderless)
            .controlSize(.large)
        }
        .toolbar(.hidden, for: .navigationBar)
        .task(id: typed) { await look() }
    }

    private var addressField: some View {
        HStack(spacing: 12) {
            Image(systemName: "server.rack").foregroundStyle(.secondaryInk).accessibilityHidden(true)
            TextField(text: $typed, prompt: Text(.startAddressExample)) { Text(.startAddress) }.accessibilityLabel(Text(.startAddress))
                .textContentType(.URL)
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.continue)
                .focused($isTyping)
                .onSubmit(next)
            switch search {
            case .searching: ProgressView()
            case .found: Image(systemName: "checkmark.circle").foregroundStyle(.accent).accessibilityHidden(true)
            default: EmptyView()
            }
        }
        .padding(16)
        .background(.card, in: .rect(cornerRadius: 24))
        .overlay { RoundedRectangle(cornerRadius: 24).strokeBorder(isTyping ? .accent : .hairline, lineWidth: isTyping ? 2 : 1) }
    }

    @ViewBuilder private var status: some View {
        switch search {
        case .idle: EmptyView()
        case .searching: Text(.startSearching).foregroundStyle(.secondaryInk)
        case .notAnAddress: Text(.startNotAnAddress).foregroundStyle(.danger).announces(.startNotAnAddress)
        case .notFound(let address):
            let message: LocalizedStringResource = address.isLocal && address.isEncrypted ? .startNotFoundSecure : .startNotFound
            Text(message).foregroundStyle(.danger).announces(message)
        case .found(let address, let version, _):
            VStack(alignment: .leading, spacing: 8) {
                Text(.startFound(version: version)).foregroundStyle(.accent).announces(.startFound(version: version))
                EncryptionWarning(address: address)
            }
        }
    }

    private var canContinue: Bool { if case .found = search { true } else { false } }

    private func look() async {
        guard !typed.trimmingCharacters(in: .whitespaces).isEmpty else {
            search = .idle
            return
        }
        search = .searching
        // not at each letter
        guard (try? await Task.sleep(for: .milliseconds(600))) != nil else { return }
        guard let address = ServerAddress(typed: typed) else {
            search = .notAnAddress
            return
        }
        do {
            let found = try await session.find(address)
            search = .found(address, version: found.version, isNew: found.providers.setupRequired)
        } catch {
            if !Task.isCancelled { search = .notFound(address) }
        }
    }

    private func next() {
        guard case .found(let address, _, let isNew) = search else { return }
        if isNew { open(.register(address, invitation: nil)) } else { session.choose(address) }
    }
}
