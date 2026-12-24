import SwiftUI

extension FocusedValues {
    /// Of the window in front; nil before sign-in.
    @Entry var router: Router?
}

/// The menu bar of the iPad, and the shortcuts of a keyboard.
struct AppCommands: Commands {
    let isLocked: Bool
    @FocusedValue(\.router) private var router

    var body: some Commands {
        let router = isLocked ? nil : router
        CommandGroup(replacing: .newItem) {
            Button {
                router?.sheet = .newTransaction()
            } label: {
                Text(.intentsNewTransaction)
            }
            .keyboardShortcut("n")
            .disabled(router == nil || router?.sheet != nil)
        }
        CommandGroup(replacing: .appSettings) {
            Button {
                router?.sheet = .settings()
            } label: {
                Text(.settingsTitle)
            }
            .keyboardShortcut(",")
            .disabled(router == nil || router?.sheet != nil)
        }
        CommandMenu(Text(.menuGoTo)) {
            ForEach(Array([AppTab.home, .transactions, .budget, .wealth, .household].enumerated()), id: \.element) { index, tab in
                Button {
                    router?.tab = tab
                } label: {
                    Text(tab.title)
                }
                .keyboardShortcut(KeyEquivalent(Character("\(index + 1)")))
            }
            .disabled(router == nil || router?.sheet != nil)
        }
    }
}
