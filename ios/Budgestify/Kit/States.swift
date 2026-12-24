import BudgestifyCore
import SwiftUI

/// Grey shapes where rows will be.
struct SkeletonRows: View {
    var body: some View {
        Section {
            ForEach(0..<4, id: \.self) { _ in
                Row(title: Text(verbatim: "Placeholder"), subtitle: Text(verbatim: "Placeholder text")) {
                    RoundedRectangle(cornerRadius: 11).fill(.hairline).frame(width: 40, height: 40)
                } trailing: {
                    Text(verbatim: "000,00 $")
                }
                .redacted(reason: .placeholder)
            }
            .listRowBackground(Color.card)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(.commonLoading))
    }
}

/// An empty or failed screen: a symbol, what happened, and what to do about it.
struct MessageState<Actions: View>: View {
    let look: Look
    let title: LocalizedStringResource
    var message: LocalizedStringResource?
    /// Clear where what is behind stays in use, like the quick filters.
    var background = Color.appBackground
    @ViewBuilder var actions: Actions

    var body: some View {
        ContentUnavailableView {
            VStack(spacing: 20) {
                IconTile(look, size: 88)
                Text(title).font(.title2.bold()).foregroundStyle(.ink)
            }
        } description: {
            if let message { Text(message).font(.body).foregroundStyle(.secondaryInk) }
        } actions: {
            VStack(spacing: 12) { actions }.controlSize(.large)
        }
        .background(background)
    }
}

extension MessageState where Actions == EmptyView {
    init(look: Look, title: LocalizedStringResource, message: LocalizedStringResource? = nil) {
        self.init(look: look, title: title, message: message) { EmptyView() }
    }
}

struct FailureState: View {
    let failure: Failure
    let retry: () async -> Void
    @State private var isTrying = false

    var body: some View {
        MessageState(look: Look(failure == .unreachable ? "wifi.slash" : "exclamationmark.triangle", .red), title: .errorTitle, message: failure.message) {
            Button {
                isTrying = true
                Task {
                    await retry()
                    isTrying = false
                }
            } label: {
                Text(.errorRetry).mainAction()
            }
            .buttonStyle(.main)
            .disabled(isTrying)
        }
    }
}

/// Says that the server does not answer, and how old what is on screen is.
struct OfflineBanner: View {
    @Environment(Connection.self) private var connection
    @Environment(\.place) private var place

    var body: some View {
        // said once: the first column is always beside the second one
        if place.column != .second, let date = connection.offlineSince {
            Section {
                Row(title: Text(.offlineTitle), subtitle: Text(.offlineSubtitle(when: date.formatted(.relative(presentation: .named))))) {
                    Image(systemName: "wifi.slash").foregroundStyle(.hueYellowInk).accessibilityHidden(true)
                } trailing: {
                    EmptyView()
                }
                .foregroundStyle(.hueYellowInk)
                .listRowBackground(Color.hueYellowSoft)
            }
        }
    }
}

/// The last reading failed: what is on screen is the one before.
struct StaleNote: View {
    let failure: Failure
    let retry: () async -> Void

    var body: some View {
        // the banner already says that the server does not answer
        if failure != .unreachable {
            Section {
                HStack {
                    Row(title: Text(.stateStale), subtitle: Text(failure.message)) {
                        Image(systemName: "exclamationmark.triangle").foregroundStyle(.hueYellowInk).accessibilityHidden(true)
                    } trailing: {
                        EmptyView()
                    }
                    Button {
                        Task { await retry() }
                    } label: {
                        Text(.errorRetry)
                    }
                    .buttonStyle(.borderless)
                }
                .foregroundStyle(.hueYellowInk)
                .listRowBackground(Color.hueYellowSoft)
            }
        }
    }
}

/// Some amounts are in none of the figures above.
struct UnconvertedNote: View {
    let count: Int

    var body: some View {
        if count > 0 { Text(.figuresUnconverted(count: count)).font(.footnote).foregroundStyle(.danger) }
    }
}
