import SwiftUI

/// The house at sunset, at night in dark mode. The house stands at the trailing edge; the hills run on for any width.
struct HouseScene: View {
    /// The height of the drawing; the sky fills what is above.
    let height: CGFloat

    var body: some View {
        Color.sceneSky
            .overlay(alignment: .bottomTrailing) {
                Image(.houseScene).resizable().flipsForRightToLeftLayoutDirection(true).scaledToFit().frame(height: height).fixedSize()
            }
            .clipped()
            .accessibilityHidden(true)
    }
}
