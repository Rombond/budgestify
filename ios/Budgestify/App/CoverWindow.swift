import SwiftUI
import UIKit

extension View {
    /// Covers everything the app shows in this window, its sheets and alerts included: an overlay would stay under them.
    func cover<Cover: View>(isShown: Bool, takesFocus: Bool, style: UIUserInterfaceStyle, @ViewBuilder _ cover: () -> Cover) -> some View {
        background(CoverWindow(isShown: isShown, takesFocus: takesFocus, style: style, cover: cover()))
    }
}

/// A window of its own, above the alerts.
private struct CoverWindow<Cover: View>: UIViewRepresentable {
    let isShown: Bool
    /// The lock closes the keyboard; what hides the app from the app switcher leaves it open.
    let takesFocus: Bool
    let style: UIUserInterfaceStyle
    let cover: Cover

    func makeUIView(context: Context) -> Anchor { Anchor() }
    func updateUIView(_ anchor: Anchor, context: Context) {
        anchor.wanted = self
        anchor.update()
    }
    static func dismantleUIView(_ anchor: Anchor, coordinator: ()) { anchor.cover?.isHidden = true }

    /// Knows which scene the app is in.
    final class Anchor: UIView {
        var wanted: CoverWindow?
        private(set) var cover: UIWindow?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            update()
        }

        func update() {
            guard let wanted, let main = window, let scene = main.windowScene else { return }
            guard wanted.isShown else {
                if cover?.isKeyWindow == true { main.makeKey() }
                cover?.isHidden = true
                cover = nil
                return
            }
            if let host = cover?.rootViewController as? UIHostingController<Cover> {
                host.rootView = wanted.cover
            } else {
                let window = UIWindow(windowScene: scene)
                window.windowLevel = .alert + 1
                window.rootViewController = UIHostingController(rootView: wanted.cover)
                cover = window
            }
            cover?.overrideUserInterfaceStyle = wanted.style
            cover?.isHidden = false
            if wanted.takesFocus, cover?.isKeyWindow == false { cover?.makeKey() }
        }
    }
}
