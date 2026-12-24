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
                    router.sheet = .settings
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
    func rootTitle(_ title: String) -> some View { navigationTitle(title).toolbarTitleDisplayMode(.automatic) }

    func screenTitle(_ title: LocalizedStringResource) -> some View {
        navigationTitle(Text(title)).navigationBarTitleDisplayMode(.inline)
    }
}
