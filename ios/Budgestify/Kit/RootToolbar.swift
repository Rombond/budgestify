import BudgestifyAPI
import SwiftUI

/// The top right of the first screens: their one action, then the User, who opens the settings. On iPad with the sidebar, the User is in it.
struct RootToolbar<Action: View>: ToolbarContent {
    @ViewBuilder var action: Action
    @Environment(Router.self) private var router
    @Environment(Directory.self) private var directory
    @Environment(\.tabBarPlacement) private var placement

    var body: some ToolbarContent {
        ToolbarItem(placement: .topBarTrailing) { action }
        if placement != .sidebar {
            ToolbarSpacer(.fixed, placement: .topBarTrailing)
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    router.sheet = .settings()
                } label: {
                    Avatar(directory.me?.displayName ?? "", hue: .green, size: 36)
                }
                .accessibilityLabel(Text(.settingsTitle))
            }
            .sharedBackgroundVisibility(.hidden)
        }
    }
}

extension View {
    /// Large titles on the first screens, small ones on the others.
    func rootTitle(_ title: Text) -> some View { modifier(RootTitle(title: title)) }

    func screenTitle(_ title: LocalizedStringResource) -> some View {
        navigationTitle(Text(title)).navigationBarTitleDisplayMode(.inline)
    }
}

private struct RootTitle: ViewModifier {
    let title: Text
    @Environment(\.horizontalSizeClass) private var horizontal

    // with room, a large title shares the line of the buttons
    func body(content: Content) -> some View { content.navigationTitle(title).toolbarTitleDisplayMode(horizontal == .regular ? .inlineLarge : .automatic) }
}

/// "+" on a screen that adds one kind of thing.
struct AddButton: View {
    let sheet: AppSheet
    @Environment(Router.self) private var router

    var body: some View {
        Button {
            router.sheet = sheet
        } label: {
            Label {
                Text(.actionAdd)
            } icon: {
                Image(systemName: "plus")
            }
        }
    }
}
