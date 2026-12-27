import UIKit
import UserNotifications

/// Keeps the app awake for downloads as long as the system allows, and says how they ended when nobody is looking.
@MainActor final class Downloads: NSObject {
    static let shared = Downloads()

    /// Asked to show the page with the downloads.
    var onShow: () -> Void = {}

    var front = true {
        didSet {
            guard front != oldValue else { return }
            if front {
                spent = false
                grace.end()
                UNUserNotificationCenter.current().removeAllDeliveredNotifications()
            } else {
                stayAwake()
            }
        }
    }

    private static let waiting = "waiting"
    private var running = 0
    private let grace = Grace()
    /// The system's time is over. Whoever asks for more then is ended a few seconds later.
    private var spent = false

    func heard(_ event: [String: Any]) {
        switch event["type"] as? String {
        case "downloads":
            let n = event["n"] as? Int ?? 0
            if n > 0, running == 0 { askOnce() }
            running = n
            if n == 0 { UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [Downloads.waiting]) }
            if !front { stayAwake() }
        case "downloaded":
            Setup.keepVideosOutOfBackups()
            say(event, "is ready.")
        case "undownloaded":
            say(event, "could not be downloaded.")
        default: break
        }
    }

    private func stayAwake() {
        guard running > 0 else { return grace.end() }
        if spent { return }
        grace.begin("downloads") { [self] in
            spent = true
            say(running == 1 ? "A download is waiting" : "\(running) downloads are waiting", "\(running == 1 ? "It goes" : "They go") on when you open Serifu again.", key: Downloads.waiting)
        }
    }

    private func say(_ event: [String: Any], _ what: String) {
        let ep = event["ep"] as? String ?? ""
        say(event["title"] as? String ?? "", "\(ep.isEmpty ? "The download" : "Episode \(ep)") \(what)", key: event["key"] as? String)
    }

    /// The system asks the person the first time only.
    private func askOnce() { UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { _, _ in } }

    private func say(_ title: String, _ words: String, key: String?) {
        guard !front else { return }
        let c = UNMutableNotificationContent()
        (c.title, c.body, c.threadIdentifier) = (title, words, "downloads")
        if key != Downloads.waiting { c.sound = .default }
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: key ?? UUID().uuidString, content: c, trigger: nil))
    }
}

extension Downloads: UNUserNotificationCenterDelegate {
    nonisolated func userNotificationCenter(_: UNUserNotificationCenter, didReceive _: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void) {
        DispatchQueue.main.async {
            trace("notification tapped")
            self.onShow()
            done()
        }
    }
}
