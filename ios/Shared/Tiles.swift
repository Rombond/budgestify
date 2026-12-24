import SwiftUI

/// The rounded square with a symbol at the start of a row.
struct IconTile: View {
    let look: Look
    private let most: CGFloat
    @ScaledMetric private var size: CGFloat

    init(_ look: Look, size: CGFloat = 40) {
        self.look = look
        most = size * 1.4
        _size = ScaledMetric(wrappedValue: size, relativeTo: .body)
    }

    var body: some View {
        // a picture needs to grow less than words do
        let size = min(size, most)
        return RoundedRectangle(cornerRadius: size * 0.28)
            .fill(look.hue.soft)
            .frame(width: size, height: size)
            .overlay { Image(systemName: look.symbol).font(.system(size: size * 0.42, weight: .medium)).foregroundStyle(look.hue.ink) }
            .accessibilityHidden(true)
    }
}

/// How much of something is used. Decorative: the text beside it says the same.
struct UsageBar: View {
    let ratio: Double
    let color: Color
    var height = 8.0

    var body: some View {
        Capsule()
            .fill(.hairline)
            .frame(height: height)
            .overlay(alignment: .leading) {
                GeometryReader { geometry in
                    Capsule().fill(color).frame(width: geometry.size.width * min(max(ratio, 0), 1))
                }
            }
            .clipShape(.capsule)
            .accessibilityHidden(true)
    }
}
