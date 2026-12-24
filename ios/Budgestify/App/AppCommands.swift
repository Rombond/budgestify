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
        // a form may also be open from a screen, not only from here
        let isBusy = router.map { $0.sheet != nil || $0.openForms > 0 } ?? true
        CommandGroup(replacing: .newItem) {
            Button {
                router?.sheet = .newTransaction()
            } label: {
                Text(.intentsNewTransaction)
            }
            .keyboardShortcut("n")
            .disabled(isBusy)
        }
        CommandGroup(replacing: .appSettings) {
            Button {
                router?.sheet = .settings()
            } label: {
                Text(.settingsTitle)
            }
            .keyboardShortcut(",")
            .disabled(isBusy)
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
            .disabled(isBusy)
        }
    }
}
