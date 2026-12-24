import BudgestifyAPI
import BudgestifyCore
import LocalAuthentication
import SwiftUI
import UserNotifications

extension AppLock {
    static var title: LocalizedStringResource {
        switch biometry {
        case .touchID: .setLockTouch
        case .faceID: .setLock
        default: .setLockPlain
        }
    }
}

/// Face ID when the app opens. Turning it on or off asks for it once.
struct LockSettingsView: View {
    @Environment(Preferences.self) private var preferences
    @Environment(AppLock.self) private var lock

    var body: some View {
        @Bindable var preferences = preferences
        List {
            Section {
                Toggle(
                    isOn: Binding {
                        preferences.isLockOn
                    } set: { isOn in
                        Task { if await lock.unlock() { preferences.isLockOn = isOn && AppLock.isAvailable } }
                    }
                ) {
                    Row(title: Text(.lockOpen)) {
                        SolidTile(AppLock.biometry == .touchID ? "touchid" : AppLock.biometry == .faceID ? "faceid" : "lock", .hueGreenSolid)
                    } trailing: {
                        EmptyView()
                    }
                }
                .disabled(!AppLock.isAvailable)
                if preferences.isLockOn {
                    Picker(selection: $preferences.lockDelay) {
                        Text(.lockNow).tag(0)
                        Text(.lockOneMinute).tag(60)
                        Text(.lockFiveMinutes).tag(300)
                    } label: {
                        Text(.lockAfter)
                    }
                }
            } footer: {
                Text(AppLock.isAvailable ? .lockHint : .lockUnavailable)
            }
            .listRowBackground(Color.card)
        }
        .appListStyle()
        .screenTitle(AppLock.title)
    }
}

extension Preferences.Appearance {
    var title: LocalizedStringResource {
        switch self {
        case .system: .looksSystem
        case .light: .looksLight
        case .dark: .looksDark
        }
    }
}

struct AppearanceView: View {
    @Environment(Preferences.self) private var preferences

    var body: some View {
        @Bindable var preferences = preferences
        List {
            Section {
                Reflow {
                    ForEach([Preferences.Appearance.light, .dark, .system], id: \.self) { choice in
                        let isChosen = preferences.appearance == choice
                        Button {
                            preferences.appearance = choice
                        } label: {
                            VStack(spacing: 10) {
                                Miniature(choice: choice).overlay { RoundedRectangle(cornerRadius: 14).stroke(isChosen ? .accent : .clear, lineWidth: 3) }
                                Text(choice.title).font(.subheadline.weight(isChosen ? .semibold : .regular)).foregroundStyle(isChosen ? .accent : .ink)
                            }
                            .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(isChosen ? .isSelected : [])
                    }
                }
                .padding(.vertical, 12)
            }
            Section {
                Toggle(isOn: $preferences.hidesAmounts) { Text(.looksHideAmounts) }
            } footer: {
                Text(.looksHideHint)
            }
        }
        .listRowBackground(Color.card)
        .appListStyle()
        .screenTitle(.setAppearance)
    }

    private struct Miniature: View {
        let choice: Preferences.Appearance

        var body: some View {
            VStack(spacing: 9) { ForEach(0..<3, id: \.self) { _ in RoundedRectangle(cornerRadius: 5).fill(card).frame(height: 18) } }
                .padding(10)
                .frame(width: 72, height: 110)
                .background(back, in: .rect(cornerRadius: 14))
                .overlay { RoundedRectangle(cornerRadius: 14).stroke(.secondaryInk.opacity(0.25)) }
                .accessibilityHidden(true)
        }

        private var card: Color { choice == .light ? .white : choice == .dark ? Color(white: 0.2) : .softTint }
        private var back: Color { choice == .light ? Color(white: 0.95) : choice == .dark ? Color(white: 0.06) : Color(white: 0.55) }
    }
}

/// Registers this device with the server's Push relay, and forgets it.
@Observable
final class PushRegistration {
    static let shared = PushRegistration()

    private(set) var isOn = UserDefaults.standard.string(forKey: "pushDevice") != nil
    @ObservationIgnored private var waiting: CheckedContinuation<String, any Error>?

    /// The device's token, that Apple may change: read again at each launch.
    private func token() async throws -> String {
        waiting?.resume(throwing: CancellationError())
        waiting = nil
        return try await withCheckedThrowingContinuation {
            waiting = $0
            UIApplication.shared.registerForRemoteNotifications()
        }
    }

    func received(_ result: Result<Data, any Error>) {
        waiting?.resume(with: result.map { $0.map { String(format: "%02x", $0) }.joined() })
        waiting = nil
    }

    /// False when the person refused notifications.
    func turnOn(_ connection: Connection) async throws -> Bool {
        guard try await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) else { return false }
        try await register(connection)
        return true
    }

    func refresh(_ connection: Connection) async {
        guard isOn, await UNUserNotificationCenter.current().notificationSettings().authorizationStatus == .authorized else { return }
        try? await register(connection)
    }

    private func register(_ connection: Connection) async throws {
        let token = try await token()
        let device = try await connection.client.registerPushDevice(
            body: .json(.init(platform: .ios, token: token, locale: Bundle.main.preferredLocalizations.first, sandbox: Self.isSandbox))
        ).ok.body.json
        UserDefaults.standard.set(device.id, forKey: "pushDevice")
        isOn = true
    }

    /// An app signed for development gets a token of Apple's sandbox, and the relay must be told. The App Store and TestFlight leave no profile in the app.
    private static var isSandbox: Bool {
        #if targetEnvironment(simulator)
            true
        #else
            Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision").flatMap { try? Data(contentsOf: $0) }
                .map { String(decoding: $0, as: UTF8.self).contains(/<key>aps-environment<\/key>\s*<string>development/) } ?? false
        #endif
    }

    func turnOff(_ connection: Connection) async throws {
        if let id = UserDefaults.standard.string(forKey: "pushDevice") { _ = try await connection.client.deletePushDevice(path: .init(deviceId: id)).noContent }
        forget()
    }

    /// Signed out: the server forgets the device with its session.
    func forget() {
        // the server may not have heard of the sign-out: nothing more reaches this device
        UIApplication.shared.unregisterForRemoteNotifications()
        UserDefaults.standard.removeObject(forKey: "pushDevice")
        isOn = false
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        return true
    }
    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken token: Data) { PushRegistration.shared.received(.success(token)) }
    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) { PushRegistration.shared.received(.failure(error)) }

    /// Shown even when the app is open.
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }
}

struct NotificationsView: View {
    struct Content: Sendable {
        var choices: API.NotificationPreferences
        let hasRelay: Bool
    }

    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.openURL) private var openURL
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var isDenied = false
    private let push = PushRegistration.shared

    var body: some View {
        AppList(loader) { client in
            async let choices = client.getNotificationPreferences().ok.body.json
            async let devices = client.listPushDevices().ok.body.json
            return try await Content(choices: choices, hasRelay: devices.available)
        } content: { content in
            Section {
                Toggle(
                    isOn: Binding {
                        push.isOn
                    } set: { isOn in
                        Task { await submitter.run { try await turn(isOn) } }
                    }
                ) {
                    Row(title: Text(.alertsDevice)) {
                        SolidTile("bell", .hueRedSolid)
                    } trailing: {
                        EmptyView()
                    }
                }
                .disabled(!content.hasRelay)
                if push.isOn {
                    Button {
                        Task { await submitter.run { _ = try await connection.client.sendTestToPushDevices().ok } }
                    } label: {
                        Text(.alertsTest)
                    }
                }
                if isDenied {
                    Button {
                        if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
                    } label: {
                        Text(.alertsOpenSettings)
                    }
                }
            } footer: {
                if !content.hasRelay { Text(.alertsNoRelay) } else if isDenied { Text(.alertsDenied) }
            }
            .listRowBackground(Color.card)
            Section {
                toggle(.alertsDue, content, \.dueItems)
                toggle(.alertsCapNear, content, \.capNear.orTrue)
                toggle(.alertsCapOver, content, \.capOver)
                toggle(.alertsCoherence, content, \.coherence)
                toggle(.alertsBank, content, \.connections.orTrue)
            } header: {
                GroupTitle(title: String(localized: .alertsTellMe))
            } footer: {
                if directory.homes.isEmpty { Text(.alertsOthers) }
            }
            .listRowBackground(Color.card)
            if !directory.homes.isEmpty {
                Section {
                    ForEach(directory.homes, id: \.id) { household in
                        Toggle(
                            isOn: Binding {
                                !content.choices.mutedHouseholdIds.contains(household.id)
                            } set: { isOn in
                                var choices = content.choices
                                choices.mutedHouseholdIds.removeAll { $0 == household.id }
                                if !isOn { choices.mutedHouseholdIds.append(household.id) }
                                save(choices)
                            }
                        ) { Text(household.name) }
                    }
                } header: {
                    GroupTitle(title: String(localized: .notificationsPrefsHouseholds))
                } footer: {
                    Text(.alertsOthers)
                }
                .listRowBackground(Color.card)
            }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.notificationsTitle)
        .task { isDenied = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus == .denied }
    }

    private func toggle(_ title: LocalizedStringResource, _ content: Content, _ path: WritableKeyPath<API.NotificationPreferences, Bool>) -> some View {
        Toggle(
            isOn: Binding {
                content.choices[keyPath: path]
            } set: {
                var choices = content.choices
                choices[keyPath: path] = $0
                save(choices)
            }
        ) { Text(title) }
    }

    private func save(_ choices: API.NotificationPreferences) {
        guard let hasRelay = loader.value?.hasRelay else { return }
        Task {
            await submitter.run {
                let kept = try await connection.client.putNotificationPreferences(body: .json(choices)).ok.body.json
                loader.replace(Content(choices: kept, hasRelay: hasRelay))
            }
        }
    }

    private func turn(_ isOn: Bool) async throws {
        if isOn { isDenied = try await !push.turnOn(connection) } else { try await push.turnOff(connection) }
    }
}

extension Bool? {
    /// Absent means the default, on.
    fileprivate var orTrue: Bool {
        get { self ?? true }
        set { self = newValue }
    }
}
