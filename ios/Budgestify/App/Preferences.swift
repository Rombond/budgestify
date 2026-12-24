import SwiftUI

/// Choices kept on this device only.
@Observable
final class Preferences {
    enum Appearance: String, CaseIterable {
        case system, light, dark

        var colorScheme: ColorScheme? {
            switch self {
            case .system: nil
            case .light: .light
            case .dark: .dark
            }
        }
    }

    var appearance: Appearance { didSet { defaults.set(appearance.rawValue, forKey: "appearance") } }
    var isLockOn: Bool { didSet { defaults.set(isLockOn, forKey: "lock") } }
    var hidesAmounts: Bool { didSet { defaults.set(hidesAmounts, forKey: "hidesAmounts") } }

    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        appearance = defaults.string(forKey: "appearance").flatMap(Appearance.init) ?? .system
        isLockOn = defaults.bool(forKey: "lock")
        hidesAmounts = defaults.bool(forKey: "hidesAmounts")
    }
}
