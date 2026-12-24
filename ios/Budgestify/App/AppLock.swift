import LocalAuthentication
import SwiftUI

/// Hides the app until its owner is recognised: Face ID, Touch ID, or the device's passcode.
@Observable
final class AppLock {
    private(set) var isLocked = true
    @ObservationIgnored private var isAsking = false

    /// What the device recognises its owner with.
    static var biometry: LABiometryType {
        let context = LAContext()
        // `biometryType` is only set once a policy has been evaluated
        _ = context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: nil)
        return context.biometryType
    }

    /// A device without a passcode has nothing to recognise its owner with.
    static var isAvailable: Bool { LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) }

    func lock() { isLocked = true }
    func open() { isLocked = false }

    @discardableResult
    func unlock() async -> Bool {
        guard !isAsking else { return false }
        isAsking = true
        defer { isAsking = false }
        // the passcode was removed since: the lock cannot hold any more, and the device itself is open
        guard Self.isAvailable else {
            open()
            return true
        }
        let reason = String(localized: .lockReason)
        guard (try? await LAContext().evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)) == true else { return false }
        open()
        return true
    }
}

struct LockView: View {
    /// The app's: a window made by hand does not know it.
    let scenePhase: ScenePhase
    @Environment(AppLock.self) private var lock
    /// Asked by itself once each time the app comes back: closing the system's dialog makes the app active again.
    @State private var hasAsked = false

    private var biometry: LABiometryType { AppLock.biometry }
    private var label: LocalizedStringResource {
        switch biometry {
        case .faceID: .lockUnlockFaceID
        case .touchID: .lockUnlockTouchID
        default: .lockUnlock
        }
    }
    private var symbol: String {
        switch biometry {
        case .faceID: "faceid"
        case .touchID: "touchid"
        default: "lock.open"
        }
    }

    var body: some View {
        PrivacyCover()
            .overlay {
                ScrollView {
                    VStack(spacing: 12) {
                        AppMark()
                        Text(.lockTitle).font(.title2.bold()).accessibilityAddTraits(.isHeader)
                        Text(.lockSubtitle).foregroundStyle(.secondaryInk)
                    }
                    .multilineTextAlignment(.center)
                    .padding()
                    .frame(maxWidth: .infinity)
                }
                .scrollBounceBehavior(.basedOnSize)
                .defaultScrollAnchor(.center, for: .alignment)
                .safeAreaBar(edge: .bottom) {
                    Button {
                        Task { await lock.unlock() }
                    } label: {
                        Label {
                            Text(label)
                        } icon: {
                            Image(systemName: symbol)
                        }.mainAction()
                    }
                    .buttonStyle(.main)
                    .padding()
                }
            }
            .accessibilityAddTraits(.isModal)
            .task(id: scenePhase) {
                if scenePhase == .background { hasAsked = false }
                guard scenePhase == .active, !hasAsked else { return }
                hasAsked = true
                await lock.unlock()
            }
    }
}

/// What stands in front of the amounts when they must not be seen.
struct PrivacyCover: View {
    var body: some View { Color.appBackground.ignoresSafeArea() }
}
