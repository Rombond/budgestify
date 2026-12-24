import SwiftUI

extension View {
    /// The label of a wide button at the bottom of a screen: full width, never wider than a hand needs.
    func mainAction(isBusy: Bool = false) -> some View {
        opacity(isBusy ? 0 : 1).overlay { if isBusy { ProgressView() } }.font(.body.weight(.semibold)).frame(maxWidth: 480, minHeight: 28)
    }
}

/// The one tinted button of a screen.
struct MainButtonStyle: PrimitiveButtonStyle {
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        Button(role: configuration.role, action: configuration.trigger) {
            configuration.label.foregroundStyle(isEnabled ? AnyShapeStyle(.onAccent) : AnyShapeStyle(.secondaryInk))
        }
        .buttonStyle(.glassProminent)
        .buttonBorderShape(.capsule)
        .controlSize(.large)
        // narrower than a wide sheet, it stays in the middle
        .frame(maxWidth: .infinity)
    }
}

extension PrimitiveButtonStyle where Self == MainButtonStyle {
    static var main: MainButtonStyle { MainButtonStyle() }
}

/// The app's house on its green tile.
struct AppMark: View {
    @ScaledMetric private var size = 72.0

    var body: some View {
        RoundedRectangle(cornerRadius: size * 0.26)
            .fill(.accent)
            .frame(width: size, height: size)
            .overlay { Image(systemName: "house").font(.system(size: size * 0.4, weight: .medium)).foregroundStyle(.onAccent) }
            .accessibilityHidden(true)
    }
}
