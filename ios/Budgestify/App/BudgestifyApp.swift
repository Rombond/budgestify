import BudgestifyCore
import SwiftUI

@main
struct BudgestifyApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    @State private var session: Session
    @State private var preferences = Preferences()
    @State private var lock = AppLock()
    /// Of the whole app: on iPad, leaving one window does not lock the other.
    @Environment(\.scenePhase) private var scenePhase
    @State private var leftAt: ContinuousClock.Instant?

    init() {
        let folder = URL.applicationSupportDirectory.appending(path: "Budgestify")
        let vault = KeychainVault(service: Bundle.main.bundleIdentifier ?? "budgestify")
        // the Keychain outlives the app: a new installation starts signed out
        // a file and not a preference: preferences read as empty when the system starts the app before the first unlock
        let mark = folder.appending(path: "installed")
        if !FileManager.default.fileExists(atPath: mark.path) {
            // a version from before the file left a preference: an update must not sign out
            if !UserDefaults.standard.bool(forKey: "installed") { vault.delete() }
            try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            FileManager.default.createFile(atPath: mark.path, contents: nil, attributes: [.protectionKey: FileProtectionType.none])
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
        .onChange(of: scenePhase, initial: true) {
            switch scenePhase {
            case .background:
                leftAt = .now
                if preferences.lockDelay == 0 { lock.lock() }
            case .active:
                preferences.readAgain()
                session.readAgain()
                if let leftAt, leftAt.duration(to: .now) >= .seconds(preferences.lockDelay) { lock.lock() }
                leftAt = nil
            default: break
            }
        }
    }
}

/// Sign-in, or the app; and the lock above both.
struct RootView: View {
    @Environment(Session.self) private var session
    @Environment(Preferences.self) private var preferences
    @Environment(AppLock.self) private var lock
    @Environment(\.scenePhase) private var scenePhase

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
            .onChange(of: session.connection == nil) { _, isSignedOut in
                if isSignedOut {
                    PushRegistration.shared.forget()
                    WidgetFeed.clear()
                } else if session.connection?.isRestored == false {
                    // a password was just typed: no need for Face ID on top of it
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
