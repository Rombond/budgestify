#if DEBUG
    import BudgestifyCore
    import Foundation

    /// Development only: starts signed in to the demo server (ios/Tools/demo) and on a given screen, to look at it without tapping.
    /// `simctl launch booted com.brebond.budgestify -demoServer 127.0.0.1:8090 -demoScreen budget`
    enum DemoLaunch {
        static var screen: String? { UserDefaults.standard.string(forKey: "demoScreen") }

        static func signIn(_ session: Session) async {
            guard let typed = UserDefaults.standard.string(forKey: "demoServer"), let server = ServerAddress(typed: typed) else { return }
            await session.signOut()
            try? await session.signIn(
                to: server, login: UserDefaults.standard.string(forKey: "demoLogin") ?? "camille", password: "demo-password")
        }
    }
#endif
