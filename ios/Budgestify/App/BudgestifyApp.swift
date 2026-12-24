import BudgestifyCore
import SwiftUI

@main
struct BudgestifyApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    @State private var session: Session
    @State private var preferences = Preferences()
    @State private var lock = AppLock()

    init() {
        let folder = URL.applicationSupportDirectory.appending(path: "Budgestify")
        let vault = KeychainVault(service: Bundle.main.bundleIdentifier ?? "budgestify")
        // the Keychain outlives the app: a new installation starts signed out
        if !UserDefaults.standard.bool(forKey: "installed") {
            vault.delete()
            UserDefaults.standard.set(true, forKey: "installed")
        }
        session = Session(vault: vault, transport: ServerTransport(), folder: folder, deviceName: UIDevice.current.name)
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(session)
                .environment(preferences)
                .environment(lock)
                .preferredColorScheme(preferences.appearance.colorScheme)
                #if DEBUG
                    .task { await DemoLaunch.signIn(session) }
                #endif
        }
        .commands { AppCommands(isLocked: preferences.isLockOn && lock.isLocked) }
    }
}

/// Sign-in, or the app; and the lock above both.
struct RootView: View {
    @Environment(Session.self) private var session
    @Environment(Preferences.self) private var preferences
    @Environment(AppLock.self) private var lock
    @Environment(\.scenePhase) private var scenePhase
    @State private var leftAt: ContinuousClock.Instant?

    var body: some View {
        content
            // also covers the picture the system takes for the app switcher
            .cover(
                isShown: session.connection != nil && preferences.isLockOn && (lock.isLocked || scenePhase != .active), takesFocus: lock.isLocked,
                style: preferences.appearance.interfaceStyle
            ) {
                Group {
                    if lock.isLocked { LockView(scenePhase: scenePhase) } else { PrivacyCover() }
                }
                .environment(lock)
            }
            .onChange(of: scenePhase) {
                switch scenePhase {
                case .background:
                    leftAt = .now
                    if preferences.lockDelay == 0 { lock.lock() }
                case .active:
                    if let leftAt, leftAt.duration(to: .now) >= .seconds(preferences.lockDelay) { lock.lock() }
                    leftAt = nil
                default: break
                }
            }
            .onChange(of: session.connection == nil) { _, isSignedOut in
                // a password was just typed: no need for Face ID on top of it
                if isSignedOut {
                    PushRegistration.shared.forget()
                    WidgetFeed.clear()
                } else {
                    lock.open()
                }
            }
    }

    @ViewBuilder private var content: some View {
        if let connection = session.connection {
            MainView(connection: connection)
                .environment(connection)
                .id(connection.id)
        } else {
            SignInFlow()
        }
    }
}
