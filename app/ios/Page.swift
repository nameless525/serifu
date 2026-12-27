import UIKit
import WebKit

/// What the page says about its player.
struct Player: Equatable { var open = false, playing = false }

/// The web view, which only ever shows the page of our own server.
@MainActor final class Page: NSObject {
    let view: PageView
    var onRoom: (Room) -> Void = { _ in }
    var onPlayer: () -> Void = {}
    var onMessage: ([String: Any]) -> Void = { _ in }
    var onTrouble: (_ title: String, _ words: String) -> Void = { _, _ in }
    /// Where the next load begins when there is no page yet.
    var begin: String?

    private(set) var player = Player()
    /// The page is there and can be told what to do.
    private var alive = false
    private var server: URL?
    private var waiting: String?
    private let cover = UIView()
    private var painted = false
    private var crashes: [Date] = []

    override init() {
        let c = WKWebViewConfiguration()
        c.allowsInlineMediaPlayback = true
        c.allowsAirPlayForMediaPlayback = true
        c.allowsPictureInPictureMediaPlayback = true
        c.mediaTypesRequiringUserActionForPlayback = []
        c.dataDetectorTypes = []
        // An iPhone reads only the head of a video file until it is told to play, and the page waits for a
        // picture before it does that. The way to change it isn't public, so it may be gone one day.
        if c.responds(to: NSSelectorFromString("_setMediaDataLoadsAutomatically:")) { c.setValue(true, forKey: "mediaDataLoadsAutomatically") }
        view = PageView(frame: UIScreen.main.bounds, configuration: c)
        super.init()
        #if targetEnvironment(simulator)
        view.isInspectable = true
        #endif
        view.navigationDelegate = self
        view.uiDelegate = self
        view.allowsLinkPreview = false
        view.allowsBackForwardNavigationGestures = true
        view.scrollView.contentInsetAdjustmentBehavior = .never
        view.isOpaque = false // else it is white where nothing is drawn yet

        let messages = c.userContentController
        messages.add(Listener(self), contentWorld: .page, name: "serifu")
        messages.add(Listener(self), contentWorld: .defaultClient, name: "painted")
        // The page is made for the size of the screen. Without this it grows when a field is typed in.
        messages.addUserScript(WKUserScript(source: "document.querySelector('meta[name=viewport]')?.setAttribute('content', 'width=device-width,initial-scale=1,maximum-scale=1,user-scalable=no,viewport-fit=cover')",
                                            injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: .defaultClient))
        messages.addUserScript(WKUserScript(source: """
            new PerformanceObserver((l, o) => { if (l.getEntriesByName("first-contentful-paint").length) { o.disconnect(); webkit.messageHandlers.painted.postMessage(0) } })
                .observe({ type: "paint", buffered: true })
            """, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .defaultClient))
        // What was paused from the lock screen would play again by itself just before the page is seen.
        messages.addUserScript(WKUserScript(source: """
            let stopped = false, again = -1e9;
            addEventListener("pause", () => { stopped = document.hidden }, true);
            addEventListener("play", (e) => { if (stopped) { stopped = false; again = e.timeStamp } }, true);
            document.addEventListener("visibilitychange", (e) => {
              if (!document.hidden && e.timeStamp - again < 300) for (const v of document.querySelectorAll("video")) v.pause();
            });
            """, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .defaultClient))

        cover.frame = view.bounds
        cover.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(cover)
        trace("web view made")
    }

    func paint(_ room: Room) {
        for v in [view, view.scrollView, cover] { v.backgroundColor = room.color }
        view.underPageBackgroundColor = room.color
    }

    // MARK: Loading

    /// Where the page is, to begin there another time. For the player it is the page of the title: the player
    /// would start to play by itself.
    var place: String? { place(inPlayer: false) }

    private func place(inPlayer: Bool) -> String? {
        guard let u = view.url, isOurs(u), var c = URLComponents(url: u, resolvingAgainstBaseURL: false) else { return begin }
        let parts = c.path.split(separator: "/")
        if !inPlayer, parts.first == "watch", parts.count > 1 { (c.path, c.query) = ("/title/\(parts[1])", nil) }
        c.queryItems = c.queryItems?.filter { $0.name != "key" }
        return c.path + (c.percentEncodedQuery.map { $0.isEmpty ? "" : "?" + $0 } ?? "")
    }

    /// Shows the page of this server. One that is there and still answers stays as it is.
    func show(_ url: URL) {
        let same = server?.port == url.port
        if !same { begin = place }
        server = url
        guard alive, same else { return load() }
        var answered = false
        view.evaluateJavaScript("1") { _, e in answered = e == nil }
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) { [weak self] in
            guard let self, alive, !answered else { return }
            trace("page does not answer")
            // It gets a new process. That isn't public either, and without it a load is worth a try.
            let end = NSSelectorFromString("_killWebContentProcess")
            if view.responds(to: end) { view.perform(end) }
            gone()
            load()
        }
    }

    private func load() {
        guard let server else { return }
        var to = URLComponents(url: server, resolvingAgainstBaseURL: false)!
        let was = (begin ?? place).flatMap { URLComponents(string: $0) }
        to.path = was?.path ?? "/"
        to.queryItems = (was?.queryItems ?? []) + (to.queryItems ?? []) // the key lets us in
        begin = nil
        view.load(URLRequest(url: to.url!))
    }

    /// Lets the page save the place. It gets a second.
    func leave(then done: @escaping () -> Void) {
        guard alive else { return done() }
        var next: (() -> Void)? = done
        let go = { next?(); next = nil }
        view.callAsyncJavaScript("await window.serifuLeave?.()", in: nil, in: .page) { _ in trace("page left"); go() }
        DispatchQueue.main.asyncAfter(deadline: .now() + 1) { go() }
    }

    /// WebKit pauses a picture that nobody can see. The sound should go on, so what was playing starts again.
    func playOn() {
        guard alive, player.playing else { return }
        view.callAsyncJavaScript("""
            for (const v of document.querySelectorAll("video")) {
              const on = () => v.ended || v.play().catch(() => {});
              if (v.paused) on();
              else {
                v.addEventListener("pause", on, { once: true });
                setTimeout(() => v.removeEventListener("pause", on), 1500);
              }
            }
            """, in: nil, in: .defaultClient)
    }

    private func liftCover() {
        guard painted, !cover.isHidden else { return }
        // The page says that it painted a moment before that is on the screen.
        let c = WKSnapshotConfiguration()
        c.rect = CGRect(x: 0, y: 0, width: 1, height: 1)
        view.takeSnapshot(with: c) { [weak self] _, _ in
            guard let self, painted else { return }
            cover.isHidden = true
            trace("first paint")
        }
    }

    // MARK: Telling the page

    /// The names are in the spec, section 12. One that comes too early waits for the page.
    func perform(_ command: String) {
        if painted { tell("do", command) } else { waiting = command }
    }

    /// Sends the event "serifu:name" with this detail.
    func tell(_ name: String, _ detail: Any) {
        guard alive else { return }
        view.callAsyncJavaScript("window.dispatchEvent(new CustomEvent('serifu:' + name, { detail }))", arguments: ["name": name, "detail": detail], in: nil, in: .page)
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

    static func openOutside(_ url: URL?) {
        if let url, let s = url.scheme?.lowercased(), s == "http" || s == "https" { UIApplication.shared.open(url) }
    }

    fileprivate func received(_ m: WKScriptMessage) {
        guard isOurs(m.frameInfo) else { return }
        if m.name == "painted" {
            painted = true
            liftCover()
            if let w = waiting { waiting = nil; perform(w) }
            return
        }
        guard let body = m.body as? [String: Any] else { return }
        switch body["type"] as? String {
        case "room":
            guard let bg = body["bg"] as? String, var r = Room(hex: bg, dark: body["dark"] as? Bool ?? true) else { return }
            r.over = body["over"] as? Bool ?? false
            onRoom(r)
        case "player":
            setPlayer(Player(open: body["open"] as? Bool ?? false, playing: body["playing"] as? Bool ?? false))
        default: onMessage(body)
        }
    }

    private func setPlayer(_ p: Player) {
        guard p != player else { return }
        player = p
        view.allowsBackForwardNavigationGestures = !p.open // a swipe there is for the player
        onPlayer()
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
        guard let url = a.request.url, !a.shouldPerformDownload else { return decide(.cancel) }
        if isOurs(url), a.targetFrame?.isMainFrame != false { return decide(.allow) }
        if a.navigationType == .linkActivated, isOurs(a.sourceFrame) { Page.openOutside(url) }
        decide(.cancel)
    }

    func webView(_: WKWebView, decidePolicyFor r: WKNavigationResponse, decisionHandler decide: @escaping (WKNavigationResponsePolicy) -> Void) {
        decide(r.canShowMIMEType ? .allow : .cancel)
    }

    /// Links that want a window of their own.
    func webView(_ v: WKWebView, createWebViewWith _: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures _: WKWindowFeatures) -> WKWebView? {
        guard let url = a.request.url, isOurs(a.sourceFrame) else { return nil }
        if isOurs(url) { v.load(URLRequest(url: url)) } else { Page.openOutside(url) }
        return nil
    }

    func webView(_: WKWebView, didCommit _: WKNavigation!) {
        trace("page arrived")
        alive = true
        setPlayer(Player())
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
        trace("load failed: \(e.domain) \(e.code)")
        if e.code == NSURLErrorCancelled || e.domain == "WebKitErrorDomain" { return } // replaced by another load
        onTrouble("Serifu does not answer.", e.localizedDescription)
    }

    private func gone(whileWatched: Bool = false) {
        begin = begin ?? place(inPlayer: whileWatched)
        (alive, painted) = (false, false)
        cover.isHidden = false
        setPlayer(Player())
    }

    /// It is loaded again at once when somebody is looking, and else on the way back to the front.
    func webViewWebContentProcessDidTerminate(_: WKWebView) {
        let watched = UIApplication.shared.applicationState != .background
        gone(whileWatched: watched)
        let now = Date()
        crashes = crashes.filter { now.timeIntervalSince($0) < 60 } + [now]
        trace("page gone, \(crashes.count) in a minute")
        if crashes.count > 3 {
            crashes = []
            onTrouble("Serifu’s page keeps stopping.", "It stopped several times in a row.")
        } else if watched {
            load()
        }
    }
}

final class PageView: WKWebView {
    /// Without the bar over the keyboard, which is for forms with many fields.
    override var inputAccessoryView: UIView? { nil }
}
