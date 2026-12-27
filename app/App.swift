import AppKit
import Carbon.HIToolbox
import WebKit

@MainActor final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, NSMenuItemValidation {
    private(set) var window: MainWindow!
    private(set) var page: Page!

    // MARK: Starting

    func applicationWillFinishLaunching(_: Notification) {
        if let first = firstCopy() {
            first.activate()
            exit(0) // our server ends with us
        }
        NSWindow.allowsAutomaticWindowTabbing = false
        window = MainWindow()
        window.delegate = self
        #if DEBUG
        Rig.prepare(window)
        #endif
        window.makeKeyAndOrderFront(nil)
        CATransaction.flush() // on screen now, and not after the web view is made
        trace("window visible")

        page = Page()
        page.onRoom = { [unowned self] in window.paint($0) }
        page.onPlayer = { [unowned self] in window.showLights(!page.player.open || page.player.controls) }
        page.onTitle = { [unowned self] in window.title = $0.isEmpty ? "Serifu" : $0 }
        page.onTrouble = { [unowned self] in explain(.fell($0)) }
        server.onReady = { [unowned self] in page.open($0) }
        server.onTrouble = { [unowned self] in explain($0) }
        server.catchUp()
        page.view.frame = window.contentView!.bounds
        window.contentView!.addSubview(page.view)
        window.makeFirstResponder(page.view)
        NSApp.mainMenu = Menus.make()
    }

    #if DEBUG
    func applicationDidFinishLaunching(_: Notification) { Rig.start(self) }
    #endif

    /// The one that already runs, if there is one with the same library.
    private func firstCopy() -> NSRunningApplication? {
        guard !Setup.apart, let id = Bundle.main.bundleIdentifier else { return nil }
        return NSRunningApplication.runningApplications(withBundleIdentifier: id).first { $0 != .current && !$0.isTerminated }
    }

    func applicationShouldHandleReopen(_: NSApplication, hasVisibleWindows _: Bool) -> Bool {
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        return false
    }

    func applicationSupportsSecureRestorableState(_: NSApplication) -> Bool { true }

    // MARK: Trouble

    private func explain(_ t: Server.Trouble) {
        let a = NSAlert()
        switch t {
        case .older(let version):
            a.messageText = "Serifu is still running in a terminal."
            a.informativeText = "That is version \(version), and this is \(Setup.version). Close the other one, then try again."
        case .failed(let words):
            a.messageText = "Serifu couldn’t start."
            a.informativeText = words
        case .fell(let words):
            a.messageText = "Serifu keeps stopping."
            a.informativeText = words.isEmpty ? "It left no message." : "The last thing it wrote:\n\(words)"
        }
        a.addButton(withTitle: "Try Again")
        a.addButton(withTitle: "Quit")
        trace("message: \(a.messageText) \(a.informativeText)")
        if let old = window.attachedSheet { window.endSheet(old) }
        a.beginSheetModal(for: window) { [unowned self] answer in
            if answer == .alertFirstButtonReturn {
                if let url = server.url { page.open(url) } else { server.start() }
            } else if answer == .alertSecondButtonReturn {
                quitSoon()
            }
        }
    }

    // MARK: Ending

    /// Quitting waits for things that arrive on the main queue, so it can't start from there.
    func quitSoon() { NSApp.perform(#selector(NSApplication.terminate(_:)), with: nil, afterDelay: 0) }

    func windowShouldClose(_: NSWindow) -> Bool {
        NSApp.terminate(nil)
        return false
    }

    func applicationShouldTerminate(_: NSApplication) -> NSApplication.TerminateReply {
        guard !leaving else { return .terminateLater }
        leaving = true
        wouldStop { [self] n, watching in
            if !watching.isEmpty && !ask(aboutPhones: watching) || n > 0 && !ask(aboutDownloads: n) {
                leaving = false
                NSApp.reply(toApplicationShouldTerminate: false)
                return
            }
            window.remember()
            let end = { [self] in
                window.orderOut(nil)
                trace("page left")
                server.stop {
                    trace("server stopped")
                    NSApp.reply(toApplicationShouldTerminate: true)
                }
            }
            page.leave(then: end)
        }
        return .terminateLater
    }

    private var leaving = false

    /// How many downloads would stop with us, and which phones are watching. None when the server isn't ours, or when the Mac itself shuts down.
    private func wouldStop(_ done: @escaping (Int, [String]) -> Void) {
        let why = NSAppleEventManager.shared().currentAppleEvent?.attributeDescriptor(forKeyword: AEKeyword(kAEQuitReason))?.typeCodeValue ?? 0
        guard why == 0, !server.joined, let url = server.url else { return done(0, []) }
        struct Download: Decodable { var state: String }
        struct Watching: Decodable { var names: [String] }
        // A second for each, whatever the server does.
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForResource = 1
        let session = URLSession(configuration: c)
        session.dataTask(with: url.appendingPathComponent("api/downloads")) { data, _, _ in
            let list = data.flatMap { try? JSONDecoder().decode([Download].self, from: $0) } ?? []
            let n = list.filter { ["queued", "finding", "downloading"].contains($0.state) }.count
            session.dataTask(with: url.appendingPathComponent("api/phones/watching")) { data, _, _ in
                let names = data.flatMap { try? JSONDecoder().decode(Watching.self, from: $0) }?.names ?? []
                // Not on the main queue, which would stand still for as long as the question is open.
                RunLoop.main.perform(inModes: [.common, .modalPanel]) { done(n, names) }
                CFRunLoopWakeUp(CFRunLoopGetMain())
            }.resume()
            session.finishTasksAndInvalidate()
        }.resume()
    }

    private func ask(aboutPhones names: [String]) -> Bool {
        let a = NSAlert()
        let last = names.last ?? ""
        a.messageText = names.count == 1 ? "\(last) is still watching." : "\(names.dropLast().joined(separator: ", ")) and \(last) are still watching."
        a.informativeText = "If you quit now, it stops there too."
        a.addButton(withTitle: "Quit")
        a.addButton(withTitle: "Keep Serifu Open")
        trace("message: \(a.messageText)")
        return a.runModal() == .alertFirstButtonReturn
    }

    private func ask(aboutDownloads n: Int) -> Bool {
        let a = NSAlert()
        a.messageText = n == 1 ? "An episode is still downloading." : "\(n) episodes are still downloading."
        a.informativeText = "If you quit now, \(n == 1 ? "it starts" : "they start") again the next time you open Serifu."
        a.addButton(withTitle: "Quit")
        a.addButton(withTitle: "Keep Downloading")
        trace("message: \(a.messageText)")
        return a.runModal() == .alertFirstButtonReturn
    }

    // MARK: Window

    func window(_: NSWindow, willUseFullScreenPresentationOptions o: NSApplication.PresentationOptions) -> NSApplication.PresentationOptions {
        [.fullScreen, .autoHideToolbar, .autoHideMenuBar, .autoHideDock]
    }

    func windowWillEnterFullScreen(_: Notification) {
        window.remember()
        page.fullScreen = true
    }

    func windowDidEnterFullScreen(_: Notification) { window.showLights(true) }
    func windowDidFailToEnterFullScreen(_: NSWindow) { page.fullScreen = false }
    func windowWillExitFullScreen(_: Notification) { page.fullScreen = false }
    func windowDidExitFullScreen(_: Notification) {
        window.placeLights()
        page.onPlayer()
    }

    func windowDidChangeOcclusionState(_: Notification) { page?.liftCover() }

    func applicationDidChangeScreenParameters(_: Notification) { window.keepInSight() }

    // MARK: Menu

    @objc func runCommand(_ sender: Command) { page.perform(sender.name) }

    @objc func closeWindow(_: Any?) { window.performClose(nil) }

    @objc func toggleFullScreen(_: Any?) {
        // When the player fills the screen by itself, that is what to leave.
        if page.view.fullscreenState != .notInFullscreen {
            page.view.evaluateJavaScript("document.exitFullscreen()", completionHandler: nil)
        } else {
            window.toggleFullScreen(nil)
        }
    }

    @objc func showPictures(_: Any?) { NSWorkspace.shared.open(Setup.pictures) }

    @objc func showAbout(_: Any?) {
        NSApp.orderFrontStandardAboutPanel(options: [.credits: NSAttributedString(string: "A front end for ani-cli.", attributes: [
            .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize), .foregroundColor: NSColor.secondaryLabelColor,
        ])])
    }

    func validateMenuItem(_ item: NSMenuItem) -> Bool {
        if item.action == #selector(showPictures(_:)) { return FileManager.default.fileExists(atPath: Setup.pictures.path) }
        if item.action == #selector(toggleFullScreen(_:)) {
            let full = window.styleMask.contains(.fullScreen) || page.view.fullscreenState != .notInFullscreen
            item.title = full ? "Exit Full Screen" : "Enter Full Screen"
            return true
        }
        guard let c = item as? Command else { return true }
        guard page.alive, window.attachedSheet == nil else { return false }
        switch c.name {
        case "play": c.title = page.player.playing ? "Pause" : "Play"
        case "back": return page.view.canGoBack
        case "forward": return page.view.canGoForward
        default: break
        }
        return !Menus.playback.contains(c.name) || page.player.open
    }
}
