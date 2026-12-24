import SwiftUI

/// What opens above the app.
enum AppSheet: Identifiable, Hashable {
    case settings

    var id: Self { self }
}

struct SheetView: View {
    let sheet: AppSheet

    var body: some View {
        switch sheet {
        case .settings: Text(.settingsTitle)
        }
    }
}
