import Photos
import UIKit

/// What is in the window: the page, or why there is none. It does for the page what only the system can.
final class Face: UIViewController {
    let page = Page()
    private var room: Room!
    private var trouble: Trouble?
    private var wide = false
    private let corner = UIView()
    private let grace = Grace()
    private let silence = Silence()
    private var away = false { didSet { silence.on = away && page.player.playing } }

    /// path is where to begin, if not at Home.
    init(path: String?) {
        super.init(nibName: nil, bundle: nil)
        page.begin = path
    }

    required init?(coder _: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        paint(Room.last(systemDark: systemDark))
        page.onRoom = { [unowned self] in
            $0.remember(systemDark: systemDark)
            paint($0)
        }
        page.onPlayer = { [unowned self] in playerChanged() }
        page.onMessage = { [unowned self] in told($0) }
        page.onTrouble = { [unowned self] in explain($0, $1) }
        core.onReady = { [unowned self] in ready($0) }
        core.onTrouble = { [unowned self] in explain("Serifu could not start.", $0) }
        core.onEvent = { [unowned self] in asked($0) }
        Downloads.shared.onShow = { [unowned self] in page.perform("downloads") }
        view.addSubview(page.view)
        #if targetEnvironment(simulator)
        Rig.start(page)
        #endif
        // The server may have been quicker than the window.
        if let url = core.url { ready(url) } else if let t = core.trouble { core.onTrouble(t) }
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        page.view.frame = view.bounds
        trouble?.frame = view.bounds
        clearCorner()
    }

    override func viewSafeAreaInsetsDidChange() {
        super.viewSafeAreaInsetsDidChange()
        view.setNeedsLayout()
    }

    /// A small window on an iPad has its buttons in the corner. The page begins below them.
    private func clearCorner() {
        guard #available(iOS 26.0, *), let w = view.window else { return }
        if corner.superview == nil {
            // Only a guide tells when the buttons come and go, so an empty view hangs on it.
            corner.translatesAutoresizingMaskIntoConstraints = false
            corner.isHidden = true
            view.addSubview(corner)
            let free = w.layoutGuide(for: .safeArea(cornerAdaptation: .vertical))
            NSLayoutConstraint.activate([
                corner.topAnchor.constraint(equalTo: free.topAnchor), corner.leadingAnchor.constraint(equalTo: view.leadingAnchor),
                corner.widthAnchor.constraint(equalToConstant: 0), corner.heightAnchor.constraint(equalToConstant: 0),
            ])
            return
        }
        let more = max(0, corner.frame.minY - w.safeAreaInsets.top)
        if additionalSafeAreaInsets.top != more { additionalSafeAreaInsets.top = more }
    }

    private var systemDark: Bool { UITraitCollection.current.userInterfaceStyle == .dark }

    private func paint(_ r: Room) {
        room = r
        view.backgroundColor = r.color
        page.paint(r)
        trouble?.paint(r)
        UIView.animate(withDuration: 0.2) { self.setNeedsStatusBarAppearanceUpdate() }
    }

    // MARK: Coming and going

    private func ready(_ url: URL) {
        trouble?.removeFromSuperview()
        trouble = nil
        page.show(url)
    }

    /// The system may have taken the server's port or ended the page while the app was away.
    func comeBack() {
        away = false
        core.start()
    }

    func leave() {
        grace.begin("leaving")
        page.leave { [grace] in
            // The library is written a moment after the page has said where it is.
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) { grace.end() }
        }
    }

    func left() {
        away = true
        page.playOn()
    }

    private func explain(_ title: String, _ words: String) {
        trouble?.removeFromSuperview()
        let t = Trouble(title: title, words: words.replacingOccurrences(of: NSHomeDirectory() + "/", with: "")) { [unowned self] in
            trouble?.busy = true
            core.start()
        }
        t.paint(room)
        t.frame = view.bounds
        view.addSubview(t)
        trouble = t
        UIAccessibility.post(notification: .screenChanged, argument: t)
    }

    // MARK: The player

    private func playerChanged() {
        UIApplication.shared.isIdleTimerDisabled = page.player.playing
        silence.on = away && page.player.playing
        if !page.player.open, wide { turn(false) }
        UIView.animate(withDuration: 0.2) { self.setNeedsStatusBarAppearanceUpdate() }
        setNeedsUpdateOfHomeIndicatorAutoHidden()
    }

    override var prefersStatusBarHidden: Bool { page.player.open }
    override var preferredStatusBarUpdateAnimation: UIStatusBarAnimation { .fade }
    override var preferredStatusBarStyle: UIStatusBarStyle { room.dark || room.over ? .lightContent : .darkContent }
    override var prefersHomeIndicatorAutoHidden: Bool { page.player.open }

    override var supportedInterfaceOrientations: UIInterfaceOrientationMask {
        wide ? .landscape : UIDevice.current.userInterfaceIdiom == .pad ? .all : .allButUpsideDown
    }

    /// Keeps it landscape, or lets it be as the device is held.
    private func turn(_ to: Bool) {
        wide = to
        setNeedsUpdateOfSupportedInterfaceOrientations()
        page.tell("turned", to)
        guard let scene = view.window?.windowScene, scene.interfaceOrientation.isLandscape != to else { return }
        // An iPad lies on a table more often than not, so it stays as it is.
        if !to, UIDevice.current.orientation.isLandscape || UIDevice.current.userInterfaceIdiom == .pad { return }
        scene.requestGeometryUpdate(.iOS(interfaceOrientations: to ? .landscape : .portrait)) { [weak self] e in
            trace("not turned: \(e.localizedDescription)")
            guard let self, to, wide else { return }
            wide = false
            setNeedsUpdateOfSupportedInterfaceOrientations()
            page.tell("turned", false)
        }
    }

    // MARK: What the page and the core ask for

    private func told(_ m: [String: Any]) {
        switch m["type"] as? String {
        case "turn": turn(m["wide"] as? Bool ?? false)
        case "picture": if let f = m["file"] as? String { keep(URL(fileURLWithPath: f)) }
        default: break
        }
    }

    private func asked(_ e: [String: Any]) {
        switch e["type"] as? String {
        case "open": if let t = e["target"] as? String { open(t) }
        case "file": if let f = e["file"] as? String { share(URL(fileURLWithPath: f)) }
        default: Downloads.shared.heard(e)
        }
    }

    /// An address goes to the browser, and a folder to the Files app.
    private func open(_ target: String) {
        guard target.hasPrefix("/") else { return Page.openOutside(URL(string: target)) }
        var u = URLComponents()
        (u.scheme, u.host, u.path) = ("shareddocuments", "", URL(fileURLWithPath: target).resolvingSymlinksInPath().path)
        if let u = u.url { UIApplication.shared.open(u) }
    }

    /// Puts a saved frame into Photos, or offers it where that isn't allowed.
    private func keep(_ file: URL) {
        let file = file.standardizedFileURL.resolvingSymlinksInPath()
        guard file.path.hasPrefix(Setup.pictures.resolvingSymlinksInPath().path + "/") else { return }
        PHPhotoLibrary.requestAuthorization(for: .addOnly) { may in
            guard may == .authorized || may == .limited else { return DispatchQueue.main.async { self.share(file, andDelete: true) } }
            PHPhotoLibrary.shared().performChanges {
                let o = PHAssetResourceCreationOptions()
                o.shouldMoveFile = true
                PHAssetCreationRequest.forAsset().addResource(with: .photo, fileURL: file, options: o)
            } completionHandler: { done, e in
                trace("picture \(done ? "added" : "not added: \(e?.localizedDescription ?? "")")")
                if !done { DispatchQueue.main.async { self.share(file, andDelete: true) } }
            }
        }
    }

    private func share(_ file: URL, andDelete: Bool = false) {
        guard FileManager.default.fileExists(atPath: file.path) else { return }
        let s = UIActivityViewController(activityItems: [file], applicationActivities: nil)
        s.completionWithItemsHandler = { _, _, _, _ in if andDelete { try? FileManager.default.removeItem(at: file) } }
        if let p = s.popoverPresentationController {
            let at = (view.window as? TouchedWindow)?.touched ?? CGPoint(x: view.bounds.midX, y: view.bounds.midY)
            p.sourceView = view
            p.sourceRect = CGRect(origin: at, size: .zero).insetBy(dx: -12, dy: -12)
        }
        if let old = presentedViewController { old.dismiss(animated: false) }
        present(s, animated: true)
    }
}

/// A plain screen that says why there is no page.
final class Trouble: UIView {
    private let title = UILabel(), words = UILabel(), button = UIButton(configuration: .filled()), again: () -> Void

    var busy = false {
        didSet {
            button.configuration?.showsActivityIndicator = busy
            button.isEnabled = !busy
        }
    }

    init(title t: String, words w: String, again: @escaping () -> Void) {
        self.again = again
        super.init(frame: .zero)
        (title.text, words.text) = (t, w)
        title.font = .preferredFont(forTextStyle: .title2)
        words.font = .preferredFont(forTextStyle: .body)
        title.accessibilityTraits = .header
        button.configuration?.title = "Try again"
        button.configuration?.buttonSize = .large
        button.addAction(UIAction { [unowned self] _ in self.again() }, for: .primaryActionTriggered)
        for l in [title, words] {
            (l.numberOfLines, l.adjustsFontForContentSizeCategory) = (0, true)
        }
        let stack = UIStackView(arrangedSubviews: [title, words, button])
        (stack.axis, stack.alignment, stack.spacing) = (.vertical, .leading, 12)
        stack.setCustomSpacing(24, after: words)
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        let wide = stack.widthAnchor.constraint(equalTo: safeAreaLayoutGuide.widthAnchor, constant: -48)
        wide.priority = .defaultHigh
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: safeAreaLayoutGuide.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: safeAreaLayoutGuide.centerYAnchor),
            stack.widthAnchor.constraint(lessThanOrEqualToConstant: 420), wide,
        ])
    }

    required init?(coder _: NSCoder) { nil }

    func paint(_ r: Room) {
        backgroundColor = r.color
        overrideUserInterfaceStyle = r.dark ? .dark : .light
        title.textColor = .label
        words.textColor = .secondaryLabel
        button.configuration?.baseBackgroundColor = .label
        button.configuration?.baseForegroundColor = r.color
    }
}
