#if targetEnvironment(simulator)
import UIKit
import WebKit

/// With SERIFU_RIG=/path/to/a/fifo the app takes orders there, one a line, and answers in the trace.
/// Tests use it to look into the page and to break things.
@MainActor enum Rig {
    static func start(_ page: Page) {
        guard let path = ProcessInfo.processInfo.environment["SERIFU_RIG"], !path.isEmpty else { return }
        Thread.detachNewThread {
            guard let f = fopen(path, "r+") else { return } // also for writing, so that it never ends
            var line: UnsafeMutablePointer<CChar>?, room = 0
            while getline(&line, &room, f) > 0 {
                let text = String(cString: line!).trimmingCharacters(in: .newlines)
                let (order, rest) = text.firstIndex(of: " ").map { (String(text[..<$0]), String(text[text.index(after: $0)...])) } ?? (text, "")
                DispatchQueue.main.async { obey(order, rest, page) }
            }
        }
    }

    private static func obey(_ order: String, _ rest: String, _ page: Page) {
        let pid = page.view.value(forKey: "_webProcessIdentifier") as? Int32 ?? 0
        switch order {
        case "js": page.view.callAsyncJavaScript(rest, in: nil, in: .page) { r in
            switch r { case .success(let x): trace("= \(x)"); case .failure(let e): trace("= error \(e)") }
        }
        case "kill": trace("= \(kill(pid, SIGKILL))")
        case "freeze": trace("= \(kill(pid, SIGSTOP))")
        case "show": page.show(URL(string: rest)!); trace("= ok")
        case "ask": core.onEvent((try? JSONSerialization.jsonObject(with: Data(rest.utf8))) as? [String: Any] ?? [:]); trace("= ok")
        case "state": trace("= \(page.view.url?.absoluteString ?? "none") \(page.player) awake \(UIApplication.shared.isIdleTimerDisabled) left \(Int(min(UIApplication.shared.backgroundTimeRemaining, 9999)))")
        default: trace("= unknown")
        }
    }
}
#endif
