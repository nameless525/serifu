import AVFoundation
import UIKit
import UserNotifications

final class AppDelegate: UIResponder, UIApplicationDelegate {
    func application(_: UIApplication, didFinishLaunchingWithOptions _: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        // For Silence. WebKit has a session of its own for the video.
        try? AVAudioSession.sharedInstance().setCategory(.playback, options: .mixWithOthers)
        UNUserNotificationCenter.current().delegate = Downloads.shared
        Setup.keepVideosOutOfBackups()
        return true
    }

    func applicationWillTerminate(_: UIApplication) { core.stop() }
}

/// The one window. The system may close and open it again while the app goes on.
final class Scene: UIResponder, UIWindowSceneDelegate {
    var window: UIWindow?
    private var face: Face? { window?.rootViewController as? Face }
    private static let place = "app.serifu.place"

    func scene(_ s: UIScene, willConnectTo session: UISceneSession, options _: UIScene.ConnectionOptions) {
        guard let s = s as? UIWindowScene else { return }
        let w = TouchedWindow(windowScene: s)
        // After a long time people come for something else, and Home is the place for that.
        let was = session.stateRestorationActivity?.userInfo ?? [:], at = was["at"] as? Date ?? .distantPast
        w.rootViewController = Face(path: at.timeIntervalSinceNow > -6 * 3600 ? was["path"] as? String : nil)
        window = w
        w.makeKeyAndVisible()
        trace("window visible")
    }

    /// The system ended the app to make room, and the person never meant to leave that page.
    func stateRestorationActivity(for _: UIScene) -> NSUserActivity? {
        guard let path = face?.page.place else { return nil }
        let a = NSUserActivity(activityType: Scene.place)
        a.userInfo = ["path": path, "at": Date()]
        return a
    }

    func sceneWillEnterForeground(_: UIScene) { face?.comeBack() }
    func sceneWillResignActive(_: UIScene) { face?.leave() }
    func sceneDidEnterBackground(_: UIScene) {
        face?.left()
        Downloads.shared.front = false
    }

    func sceneDidBecomeActive(_: UIScene) { Downloads.shared.front = true }
}

/// Remembers where it was touched last, which is where a share sheet on an iPad points to.
final class TouchedWindow: UIWindow {
    private(set) var touched: CGPoint?

    override func sendEvent(_ e: UIEvent) {
        if e.type == .touches, let t = e.allTouches?.first { touched = t.location(in: self) }
        super.sendEvent(e)
    }
}

/// Time to finish something after the app has left the front.
final class Grace {
    private var id = UIBackgroundTaskIdentifier.invalid

    func begin(_ name: String, onEnd: @escaping () -> Void = {}) {
        guard id == .invalid else { return }
        id = UIApplication.shared.beginBackgroundTask(withName: name) { [weak self] in
            onEnd()
            self?.end()
        }
    }

    func end() {
        guard id != .invalid else { return }
        UIApplication.shared.endBackgroundTask(id)
        id = .invalid
    }
}
