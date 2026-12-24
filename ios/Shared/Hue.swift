import SwiftUI

/// The nine hues of the design: a soft background, an ink on it, and a solid for bars and charts.
nonisolated enum Hue: String, Codable {
    case green, orange, blue, yellow, violet, teal, pink, red, slate

    @MainActor var soft: Color {
        switch self {
        case .green: .hueGreenSoft
        case .orange: .hueOrangeSoft
        case .blue: .hueBlueSoft
        case .yellow: .hueYellowSoft
        case .violet: .hueVioletSoft
        case .teal: .hueTealSoft
        case .pink: .huePinkSoft
        case .red: .hueRedSoft
        case .slate: .hueSlateSoft
        }
    }
    @MainActor var ink: Color {
        switch self {
        case .green: .hueGreenInk
        case .orange: .hueOrangeInk
        case .blue: .hueBlueInk
        case .yellow: .hueYellowInk
        case .violet: .hueVioletInk
        case .teal: .hueTealInk
        case .pink: .huePinkInk
        case .red: .hueRedInk
        case .slate: .hueSlateInk
        }
    }
    @MainActor var solid: Color {
        switch self {
        case .green: .hueGreenSolid
        case .orange: .hueOrangeSolid
        case .blue: .hueBlueSolid
        case .yellow: .hueYellowSolid
        case .violet: .hueVioletSolid
        case .teal: .hueTealSolid
        case .pink: .huePinkSolid
        case .red: .hueRedSolid
        case .slate: .hueSlateSolid
        }
    }

    /// People get a hue from their place in a list, the same everywhere.
    static func person(_ index: Int) -> Hue { [.green, .violet, .orange, .blue, .pink, .teal][index % 6] }
}

/// The symbol and the hue something is drawn with.
nonisolated struct Look: Hashable, Codable {
    let symbol: String
    let hue: Hue

    init(_ symbol: String, _ hue: Hue) {
        self.symbol = symbol
        self.hue = hue
    }

    static let noCategory = Look("questionmark", .slate)
    static let transfer = Look("arrow.left.arrow.right", .slate)
}
