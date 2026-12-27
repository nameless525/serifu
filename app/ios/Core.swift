import Foundation

/// The server, a C library in this process. cmd/serifu-phone/main.go says what its functions do.
/// Everything here is used and answers on the main thread.
final class Core {
    /// What it wants the app to do or to know: internal/phone/phone.go has the list.
    var onEvent: ([String: Any]) -> Void = { _ in }
    var onReady: (URL) -> Void = { _ in }
    var onTrouble: (String) -> Void = { _ in }

    private(set) var url: URL?
    private(set) var trouble: String?

    private let line = DispatchQueue(label: "app.serifu.core", qos: .userInitiated)
    private var starting = false
    private var listening = false

    /// Starts it, or makes sure that it still answers.
    func start() {
        if starting { return }
        starting = true
        listen()
        line.async {
            let config = strdup(Setup.config)
            let answer = Core.take(SerifuStart(config))
            free(config)
            // The core changes these for its shell, and has its own copy of them. The system's classes ask here.
            for (name, value) in Setup.places { setenv(name, value, 1) }
            DispatchQueue.main.async { self.heard(answer) }
        }
    }

    private func heard(_ answer: [String: Any]) {
        starting = false
        url = (answer["url"] as? String).flatMap { URL(string: $0) }
        trouble = url == nil ? answer["error"] as? String ?? "It gave no reason." : nil
        trace(trouble.map { "server: \($0)" } ?? "server ready")
        if let url { onReady(url) } else { onTrouble(trouble!) }
    }

    private func listen() {
        if listening { return }
        listening = true
        let t = Thread {
            while true {
                let event = Core.take(SerifuNext())
                DispatchQueue.main.async { self.onEvent(event) }
            }
        }
        t.name = "app.serifu.events"
        t.start()
    }

    /// Returns when everything is saved.
    func stop() { SerifuStop() }

    private static func take(_ text: UnsafeMutablePointer<CChar>?) -> [String: Any] {
        guard let text else { return [:] }
        defer { SerifuFree(text) }
        return (try? JSONSerialization.jsonObject(with: Data(bytes: text, count: strlen(text)))) as? [String: Any] ?? [:]
    }
}
