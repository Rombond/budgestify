import BudgestifyAPI
import BudgestifyCore
import SwiftUI

/// What a screen shows, read from the server. The last value stays on screen while it is read again.
@Observable
final class Loader<Value: Sendable> {
    private(set) var value: Value?
    private(set) var failure: Failure?

    func load(_ client: Client, _ read: (Client) async throws -> Value) async {
        do {
            value = try await Failure.unwrapping { try await read(client) }
            failure = nil
        } catch let error as Failure {
            failure = error
        } catch {
            // the screen went away, or asks for something else
        }
    }
}

/// A screen made of a list: reads its data, reads it again after each write, and shows the waiting, error and offline states.
struct AppList<Value: Sendable, Key: Hashable, Content: View>: View {
    let loader: Loader<Value>
    /// What the data depends on: another month, other filters.
    let key: Key
    let read: (Client) async throws -> Value
    @ViewBuilder let content: (Value) -> Content

    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory

    init(
        _ loader: Loader<Value>, key: Key = 0, read: @escaping (Client) async throws -> Value,
        @ViewBuilder content: @escaping (Value) -> Content
    ) {
        self.loader = loader
        self.key = key
        self.read = read
        self.content = content
    }

    private struct LoadID: Hashable {
        let key: Key
        let revision: Int
    }

    var body: some View {
        List {
            OfflineBanner()
            if let value = loader.value {
                content(value)
            } else if loader.failure == nil {
                SkeletonRows()
            }
        }
        .appListStyle()
        .overlay {
            if loader.value == nil, let failure = loader.failure {
                FailureState(failure: failure) { await loader.load(connection.client, read) }
            }
        }
        .task(id: LoadID(key: key, revision: connection.revision)) { await loader.load(connection.client, read) }
        .refreshable {
            await directory.load()
            await loader.load(connection.client, read)
        }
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
