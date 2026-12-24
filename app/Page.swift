import AppKit
import WebKit

/// What the page says about its player.
struct Player: Equatable { var open = false, playing = false, controls = true }

/// The web view, which only ever shows the page of our own server.
@MainActor final class Page: NSObject {
    let view: PageView
    var onRoom: (Room) -> Void = { _ in }
    var onPlayer: () -> Void = {}
    var onTitle: (String) -> Void = { _ in }
    var onTrouble: (String) -> Void = { _ in }

    private(set) var player = Player()
    /// The page is there and can be told what to do.
    private(set) var alive = false
    var fullScreen = false { didSet { if fullScreen != oldValue { markFullScreen() } } }

    private var server: URL?
    private let cover = NSView()
    private var painted = false
    private var lifting = false
    private var crashes: [Date] = []
    private var watching: [NSKeyValueObservation] = []

    override init() {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = Setup.webData()
        c.preferences.isElementFullscreenEnabled = true
        c.mediaTypesRequiringUserActionForPlayback = []
        view = PageView(frame: NSRect(x: 0, y: 0, width: 1280, height: 820), configuration: c)
        super.init()
        #if DEBUG
        view.isInspectable = true
        #endif
        view.navigationDelegate = self
        view.uiDelegate = self
        view.allowsLinkPreview = false
        view.allowsBackForwardNavigationGestures = false
        view.autoresizingMask = [.width, .height]
        // Page and system decide between light and dark. The window follows the page, so it can't be asked.
        watching.append(NSApp.observe(\.effectiveAppearance, options: [.initial]) { [weak self] app, _ in
            MainActor.assumeIsolated { self?.view.appearance = app.effectiveAppearance }
        })
        watching.append(view.observe(\.title) { [weak self] v, _ in MainActor.assumeIsolated { self?.onTitle(v.title ?? "") } })

        let messages = c.userContentController
        messages.add(Listener(self), contentWorld: .page, name: "serifu")
        messages.add(Listener(self), contentWorld: .defaultClient, name: "painted")
        addScripts()

        cover.wantsLayer = true
        cover.frame = view.bounds
        cover.autoresizingMask = [.width, .height]
        view.addSubview(cover)
        paint(Room.last)
        trace("web view made")
    }

    func paint(_ room: Room) {
        view.underPageBackgroundColor = room.color
        cover.layer?.backgroundColor = room.color.cgColor
    }

    // MARK: Loading

    /// Shows the page of this server, at the place where it was.
    func open(_ url: URL) {
        let old = view.url.flatMap { isOurs($0) ? $0 : nil }
        server = url
        var place = URLComponents(url: url, resolvingAgainstBaseURL: false)!
        place.path = old?.path ?? "/"
        place.percentEncodedQuery = old?.query(percentEncoded: true)
        let load = { _ = self.view.load(URLRequest(url: place.url!)) }
        // The last server is gone, but the page may still know what it could not save.
        if old != nil, alive { leave(then: load) } else { load() }
    }

    /// Lets the page save the place. It gets half a second.
    func leave(then done: @escaping () -> Void) {
        guard alive else { return done() }
        var next: (() -> Void)? = done
        let go = { next?(); next = nil }
        view.callAsyncJavaScript("await window.serifuLeave?.()", in: nil, in: .page) { _ in go() }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { go() }
    }

    private func addScripts() {
        let c = view.configuration.userContentController
        c.removeAllUserScripts()
        c.addUserScript(WKUserScript(source: "document.documentElement.dataset.app = '\(fullScreen ? "mac-full" : "mac")'",
                                     injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .page))
        c.addUserScript(WKUserScript(source: """
            new PerformanceObserver((l, o) => { if (l.getEntriesByName("first-contentful-paint").length) { o.disconnect(); webkit.messageHandlers.painted.postMessage(0) } })
                .observe({ type: "paint", buffered: true })
            """, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .defaultClient))
    }

    private func markFullScreen() {
        addScripts() // for the next load
        view.evaluateJavaScript("document.documentElement.dataset.app = '\(fullScreen ? "mac-full" : "mac")'", completionHandler: nil)
    }

    /// The page says that it painted a moment before that is on the screen, and lifting the cover then
    /// can show a white frame. A picture "after screen updates" is only taken once the frame is there.
    /// Behind other windows nothing is drawn, so the cover stays until the window is seen.
    func liftCover() {
        guard painted, !lifting, !cover.isHidden, view.window?.occlusionState.contains(.visible) == true else { return }
        lifting = true
        let c = WKSnapshotConfiguration()
        c.afterScreenUpdates = true
        c.rect = CGRect(x: 0, y: 0, width: 1, height: 1)
        c.snapshotWidth = 1
        view.takeSnapshot(with: c) { [weak self] _, _ in
            // After a crash WebKit answers too early, and a moment more of the room colour hurts nobody.
            DispatchQueue.main.asyncAfter(deadline: .now() + (self?.crashes.isEmpty == false ? 0.15 : 0)) {
                guard let self else { return }
                self.lifting = false
                guard self.painted else { return } // it crashed in between
                self.cover.isHidden = true
                trace("first paint")
            }
        }
    }

    /// The names are in the spec, section 12.
    func perform(_ command: String) {
        guard alive else { return }
        view.evaluateJavaScript("window.dispatchEvent(new CustomEvent('serifu:do', { detail: '\(command)' }))", completionHandler: nil)
    }

    // MARK: Whom we listen to

    private func isOurs(_ url: URL) -> Bool {
        guard let server else { return false }
        return url.scheme == "http" && url.host == server.host && url.port == server.port
    }

    private func isOurs(_ frame: WKFrameInfo) -> Bool {
        guard let server else { return false }
        let o = frame.securityOrigin
        return frame.isMainFrame && o.protocol == "http" && o.host == server.host && o.port == server.port
    }

    private func openOutside(_ url: URL) {
        if let s = url.scheme?.lowercased(), s == "http" || s == "https" { NSWorkspace.shared.open(url) }
    }
}

// MARK: Messages

extension Page {
    fileprivate func received(_ m: WKScriptMessage) {
        guard isOurs(m.frameInfo) else { return }
        if m.name == "painted" {
            painted = true
            return liftCover()
        }
        guard let body = m.body as? [String: Any], let window = view.window else { return }
        switch body["type"] as? String {
        case "drag":
            if let down = view.lastMouseDown, NSEvent.pressedMouseButtons & 1 == 1 { window.performDrag(with: down) }
        case "zoom":
            (window as? MainWindow)?.titleBarDoubleClick()
        case "room":
            guard let bg = body["bg"] as? String, let room = Room(hex: bg, dark: body["dark"] as? Bool ?? true) else { return }
            room.remember()
            paint(room)
            onRoom(room)
        case "player":
            player = Player(open: body["open"] as? Bool ?? false, playing: body["playing"] as? Bool ?? false, controls: body["controls"] as? Bool ?? true)
            onPlayer()
        case "badge":
            let n = body["n"] as? Int ?? 0
            NSApp.dockTile.badgeLabel = n > 0 ? String(n) : nil
        case "folder":
            chooseFolder(startingAt: body["dir"] as? String ?? "", over: window)
        default: break
        }
    }

    /// Asks for a folder and tells the page its path, or nothing when the person changed their mind.
    private func chooseFolder(startingAt dir: String, over window: NSWindow) {
        if window.attachedSheet is NSOpenPanel { return } // asked twice, and answered once
        guard window.attachedSheet == nil else { return tellFolder(nil) }
        let p = NSOpenPanel()
        p.canChooseFiles = false
        p.canChooseDirectories = true
        p.canCreateDirectories = true
        p.message = "Choose where downloads go."
        p.prompt = "Choose"
        // The first download makes the folder, so before that the nearest one above it is shown.
        var start = URL(fileURLWithPath: dir, isDirectory: true).standardizedFileURL
        while start.path != "/", !FileManager.default.fileExists(atPath: start.path) { start.deleteLastPathComponent() }
        if dir.hasPrefix("/") { p.directoryURL = start }
        p.beginSheetModal(for: window) { [weak self] answer in self?.tellFolder(answer == .OK ? p.url?.path : nil) }
    }

    private func tellFolder(_ path: String?) {
        guard alive else { return }
        view.callAsyncJavaScript("window.dispatchEvent(new CustomEvent('serifu:folder', { detail: path }))",
                                 arguments: ["path": path ?? NSNull()], in: nil, in: .page)
    }
}

/// The web view keeps its listeners alive, so it gets one that doesn't keep us alive in turn.
private final class Listener: NSObject, WKScriptMessageHandler {
    private weak var page: Page?
    init(_ page: Page) { self.page = page }
    func userContentController(_: WKUserContentController, didReceive m: WKScriptMessage) { page?.received(m) }
}

// MARK: Navigation

extension Page: WKNavigationDelegate, WKUIDelegate {
    func webView(_: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler decide: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = a.request.url else { return decide(.cancel) }
        if a.shouldPerformDownload { return decide(isOurs(a.sourceFrame) ? .download : .cancel) }
        if isOurs(url) { return decide(.allow) }
        if a.navigationType == .linkActivated, isOurs(a.sourceFrame) { openOutside(url) }
        decide(.cancel)
    }

    func webView(_: WKWebView, decidePolicyFor r: WKNavigationResponse, decisionHandler decide: @escaping (WKNavigationResponsePolicy) -> Void) {
        decide(r.canShowMIMEType ? .allow : .cancel)
    }

    /// Links that want a window of their own.
    func webView(_ v: WKWebView, createWebViewWith _: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures _: WKWindowFeatures) -> WKWebView? {
        guard let url = a.request.url, isOurs(a.sourceFrame) else { return nil }
        if isOurs(url) { v.load(URLRequest(url: url)) } else { openOutside(url) }
        return nil
    }

    func webView(_: WKWebView, didCommit _: WKNavigation!) {
        trace("page arrived")
        alive = true
        // A new page starts from nothing, and says so only when there is something.
        NSApp.dockTile.badgeLabel = nil
        player = Player()
        onPlayer()
    }

    func webView(_: WKWebView, didFinish _: WKNavigation!) {
        trace("page loaded")
        // In case it never says that it painted.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { [weak self] in
            guard let self, alive else { return }
            painted = true
            liftCover()
        }
    }

    func webView(_: WKWebView, didFailProvisionalNavigation _: WKNavigation!, withError e: Error) {
        let e = e as NSError
        // Replaced by another load, or turned into a download. When the server is gone, its end is noticed elsewhere.
        if e.code == NSURLErrorCancelled || e.domain == "WebKitErrorDomain" || e.code == NSURLErrorCannotConnectToHost || e.code == NSURLErrorNetworkConnectionLost { return }
        onTrouble(e.localizedDescription)
    }

    func webViewWebContentProcessDidTerminate(_ v: WKWebView) {
        (alive, painted) = (false, false)
        cover.isHidden = false
        player = Player()
        onPlayer()
        let now = Date()
        crashes = crashes.filter { now.timeIntervalSince($0) < 60 } + [now]
        trace("page gone, \(crashes.count) in a minute")
        if crashes.count > 3 {
            crashes = []
            onTrouble("The page stopped working several times in a row.")
        } else if let server {
            open(server)
        }
    }

    func webView(_: WKWebView, navigationAction _: WKNavigationAction, didBecome d: WKDownload) { d.delegate = self }
}

// MARK: Saved pictures

extension Page: WKDownloadDelegate {
    func download(_ d: WKDownload, decideDestinationUsing _: URLResponse, suggestedFilename name: String, completionHandler done: @escaping (URL?) -> Void) {
        do {
            try FileManager.default.createDirectory(at: Setup.pictures, withIntermediateDirectories: true)
            done(Page.free(name, in: Setup.pictures))
        } catch {
            done(nil)
            failed(error)
        }
    }

    func download(_: WKDownload, didFailWithError e: Error, resumeData _: Data?) { failed(e) }

    private func failed(_ e: Error) {
        guard let window = view.window, window.attachedSheet == nil else { return }
        let a = NSAlert()
        a.messageText = "The picture couldn’t be saved."
        a.informativeText = e.localizedDescription
        a.beginSheetModal(for: window)
    }

    /// A name that nothing has yet: "Show 5.png", "Show 5 2.png" and so on.
    static func free(_ name: String, in folder: URL) -> URL {
        var name = name.replacingOccurrences(of: "/", with: "-").replacingOccurrences(of: ":", with: "-")
        name = String(name.drop { $0 == "." || $0 == " " })
        if name.isEmpty { name = "Picture.png" }
        let ext = (name as NSString).pathExtension
        let stem = String((name as NSString).deletingPathExtension.prefix(120))
        var n = 1
        while true {
            let u = folder.appendingPathComponent((n == 1 ? stem : "\(stem) \(n)") + (ext.isEmpty ? "" : ".\(ext)"))
            if !FileManager.default.fileExists(atPath: u.path) { return u }
            n += 1
        }
    }
}

// MARK: The view

final class PageView: WKWebView {
    /// The page asks for a drag a moment after the click, so the click is kept.
    private(set) var lastMouseDown: NSEvent?

    override func mouseDown(with e: NSEvent) {
        lastMouseDown = e
        super.mouseDown(with: e)
    }

    /// Without the entries that make sense in a browser only.
    override func willOpenMenu(_ menu: NSMenu, with e: NSEvent) {
        super.willOpenMenu(menu, with: e)
        let browser = ["Reload", "GoBack", "GoForward", "OpenLinkInNewWindow", "OpenImageInNewWindow", "OpenMediaInNewWindow", "OpenFrameInNewWindow",
                       "DownloadLinkedFile", "DownloadImage", "DownloadMedia"]
        for i in menu.items where browser.contains(where: { i.identifier?.rawValue == "WKMenuItemIdentifier\($0)" }) { menu.removeItem(i) }
        // Lines with nothing between them any more.
        var line = true
        for i in menu.items {
            if i.isSeparatorItem, line { menu.removeItem(i) }
            line = i.isSeparatorItem
        }
        if let last = menu.items.last, last.isSeparatorItem { menu.removeItem(last) }
    }
}
