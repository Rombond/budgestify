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

        var interfaceStyle: UIUserInterfaceStyle {
            switch self {
            case .system: .unspecified
            case .light: .light
            case .dark: .dark
            }
        }
    }

    var appearance: Appearance { didSet { defaults.set(appearance.rawValue, forKey: "appearance") } }
    var isLockOn: Bool { didSet { defaults.set(isLockOn, forKey: "lock") } }
    /// Seconds in the background before the lock comes back.
    var lockDelay: Int { didSet { defaults.set(lockDelay, forKey: "lockDelay") } }
    var hidesAmounts: Bool { didSet { defaults.set(hidesAmounts, forKey: "hidesAmounts") } }
    /// For the widgets and Siri: they cannot know who is looking, so the lock hides the amounts there too.
    var hidesAmountsOutside: Bool { hidesAmounts || isLockOn }

    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        appearance = defaults.string(forKey: "appearance").flatMap(Appearance.init) ?? .system
        isLockOn = defaults.bool(forKey: "lock")
        lockDelay = defaults.integer(forKey: "lockDelay")
        hidesAmounts = defaults.bool(forKey: "hidesAmounts")
    }

    /// They read as empty when the system starts the app before the device was unlocked: the lock would be off for as long as the app runs.
    func readAgain() {
        let now = Preferences(defaults: defaults)
        if appearance != now.appearance { appearance = now.appearance }
        if isLockOn != now.isLockOn { isLockOn = now.isLockOn }
        if lockDelay != now.lockDelay { lockDelay = now.lockDelay }
        if hidesAmounts != now.hidesAmounts { hidesAmounts = now.hidesAmounts }
    }
}
