// Serifu.app: one window with the page in it, and the server that serves it. docs/SPEC.md, section 12.
import AppKit

trace("main")
let server = Server()
server.start() // before anything else, so that it gets ready while the window opens
MainActor.assumeIsolated {
    let app = NSApplication.shared, delegate = AppDelegate()
    app.delegate = delegate
    withExtendedLifetime(delegate) { app.run() }
}
