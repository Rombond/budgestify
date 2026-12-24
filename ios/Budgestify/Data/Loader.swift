import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// What a screen shows, read from the server. The last value stays on screen while it is read again.
@Observable
final class Loader<Value: Sendable> {
    private(set) var value: Value?
    private(set) var failure: Failure?
    /// What `value` is about: a month's figures are never those of another one.
    private(set) var key: AnyHashable?
    @ObservationIgnored private var wanted: AnyHashable?
    @ObservationIgnored private var latest = 0

    /// Reads what the screen is about from now on.
    func open(_ client: Client, key: AnyHashable = 0, _ read: (Client) async throws -> Value) async {
        if wanted != key { failure = nil }
        wanted = key
        await load(client, key: key, read)
    }

    /// What a write answered is what is there now: a change made right after starts from it, not from the last reading.
    func replace(_ answer: Value) {
        latest += 1
        value = answer
    }

    /// Reads again. The answer is dropped when the screen went on to something else, or asked again since.
    func load(_ client: Client, key: AnyHashable = 0, _ read: (Client) async throws -> Value) async {
        guard wanted ?? key == key else { return }
        latest += 1
        let turn = latest
        do {
            let answer = try await Failure.unwrapping { try await read(client) }
            guard turn == latest else { return }
            value = answer
            self.key = key
            failure = nil
        } catch let error as Failure {
            if turn == latest { failure = error }
        } catch {
            // the screen went away, or asks for something else
        }
    }
}

/// A screen made of a list: reads its data, reads it again after each write, and shows the waiting, error and offline states.
struct AppList<Value: Sendable, Key: Hashable, Header: View, Content: View>: View {
    let loader: Loader<Value>
    /// What the data is about: another month, other filters.
    let key: Key
    let read: (Client) async throws -> Value
    /// Stays in use while the content is read, and when it cannot be: the choice of the month.
    @ViewBuilder let header: Header
    @ViewBuilder let content: (Value) -> Content
    /// Done first when the list is pulled down.
    var beforeRefresh: () async -> Void = {}

    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory

    init(
        _ loader: Loader<Value>, key: Key = 0, read: @escaping (Client) async throws -> Value,
        @ViewBuilder header: () -> Header, @ViewBuilder content: @escaping (Value) -> Content
    ) {
        self.loader = loader
        self.key = key
        self.read = read
        self.header = header()
        self.content = content
    }

    private struct LoadID: Hashable {
        let key: Key
        let revision: Int
    }

    var body: some View {
        let isCurrent = loader.key == AnyHashable(key)
        let failure = loader.value == nil || !isCurrent ? loader.failure : nil
        List {
            OfflineBanner()
            if failure == nil, let stale = loader.failure { StaleNote(failure: stale) { await loader.load(connection.client, key: key, read) } }
            header
            if let failure {
                if Header.self != EmptyView.self { Section { state(failure).listRowBackground(Color.clear) } }
            } else if let value = loader.value {
                // while another month is read, the shapes of the last one, without its figures
                content(value).redacted(reason: isCurrent ? [] : .placeholder).disabled(!isCurrent)
            } else {
                SkeletonRows()
            }
        }
        .appListStyle()
        .overlay { if let failure, Header.self == EmptyView.self { state(failure) } }
        .task(id: LoadID(key: key, revision: connection.revision)) { await loader.open(connection.client, key: key, read) }
        .refreshable {
            await beforeRefresh()
            await directory.load()
            await loader.load(connection.client, key: key, read)
        }
    }

    private func state(_ failure: Failure) -> some View {
        FailureState(failure: failure) { await loader.load(connection.client, key: key, read) }
    }

    func beforeRefresh(_ action: @escaping () async -> Void) -> AppList {
        var list = self
        list.beforeRefresh = action
        return list
    }
}

extension AppList where Header == EmptyView {
    init(_ loader: Loader<Value>, key: Key = 0, read: @escaping (Client) async throws -> Value, @ViewBuilder content: @escaping (Value) -> Content) {
        self.init(loader, key: key, read: read, header: { EmptyView() }, content: content)
    }
}

extension View {
    /// Grouped cards on the app's background.
    func appListStyle() -> some View {
        listStyle(.insetGrouped)
            .scrollContentBackground(.hidden)
            .background(.appBackground)
            .listSectionSpacing(16)
            .contentMargins(.top, 8, for: .scrollContent)
            .environment(\.defaultMinListRowHeight, 52)
    }
}
