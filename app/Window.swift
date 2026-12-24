import AppKit

/// The one window: no title bar of its own, only the three lights over the page's corner.
final class MainWindow: NSWindow {
    private var lights: [NSButton] { [.closeButton, .miniaturizeButton, .zoomButton].compactMap { standardWindowButton($0) } }

    init() {
        super.init(contentRect: NSRect(x: 0, y: 0, width: 1280, height: 820),
                   styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered, defer: false)
        title = "Serifu"
        titleVisibility = .hidden
        titlebarAppearsTransparent = true
        titlebarSeparatorStyle = .none
        // An empty bar of this kind is as high as the page's own, so the lights have room to be in the middle of it.
        toolbar = NSToolbar()
        toolbarStyle = .unified
        toolbar?.showsBaselineSeparator = false
        minSize = NSSize(width: 480, height: 400)
        collectionBehavior = [.fullScreenPrimary]
        isReleasedWhenClosed = false
        isRestorable = false
        animationBehavior = .none // it should be there, not arrive
        paint(Room.last)
        if let frame = Setup.defaults.string(forKey: "frame") { setFrame(from: frame) } else { center() }
        keepInSight()
        guard lights.count == 3, let bar = lights[0].superview else { return }
        step = lights[1].frame.minX - lights[0].frame.minX
        let placer = LightPlacer()
        bar.addSubview(placer)
        // The system puts the lights back whenever it lays out the title bar.
        for v in lights + [bar] {
            v.postsFrameChangedNotifications = true
            NotificationCenter.default.addObserver(placer, selector: #selector(LightPlacer.again), name: NSView.frameDidChangeNotification, object: v)
        }
        placeLights()
    }

    /// The middle of the page's top bar, and where the first light begins. The page keeps this corner free.
    private static let lightsAt = NSPoint(x: 14, y: 28)
    private var step: CGFloat = 0

    /// In full screen the lights belong to the system's own bar, which comes down when asked.
    func placeLights() {
        guard !styleMask.contains(.fullScreen), let bar = lights.first?.superview, bar.window === self else { return }
        for (n, b) in lights.enumerated() {
            let corner = NSPoint(x: Self.lightsAt.x + CGFloat(n) * step, y: frame.height - Self.lightsAt.y - b.frame.height / 2)
            var origin = bar.convert(corner, from: nil)
            if bar.isFlipped { origin.y -= b.frame.height }
            if b.frame.origin != origin { b.setFrameOrigin(origin) }
        }
    }

    func paint(_ room: Room) {
        backgroundColor = room.color
        appearance = NSAppearance(named: room.dark ? .darkAqua : .aqua) // for the lights and our messages
    }

    /// The lights go when the player's controls go. In full screen the system shows them when asked.
    func showLights(_ show: Bool) {
        let alpha: CGFloat = show || styleMask.contains(.fullScreen) ? 1 : 0
        guard let first = lights.first, first.alphaValue != alpha else { return }
        NSAnimationContext.runAnimationGroup {
            $0.duration = 0.15
            for b in lights { b.animator().alphaValue = alpha }
        }
    }

    func remember() {
        if !styleMask.contains(.fullScreen) { Setup.defaults.set(frameDescriptor, forKey: "frame") }
    }

    /// A display may be gone since the frame was remembered, or go while we run.
    func keepInSight() {
        guard !styleMask.contains(.fullScreen), let screen = screen ?? NSScreen.main else { return }
        let bar = NSRect(x: frame.minX, y: frame.maxY - 40, width: frame.width, height: 40)
        if NSScreen.screens.contains(where: { let seen = $0.visibleFrame.intersection(bar); return seen.width >= 120 && seen.height >= 20 }) { return }
        let area = screen.visibleFrame
        let size = NSSize(width: min(frame.width, area.width), height: min(frame.height, area.height))
        setFrame(NSRect(x: area.midX - size.width / 2, y: area.midY - size.height / 2, width: size.width, height: size.height), display: true)
    }

    /// What a double click on a title bar does is the person's choice in System Settings.
    func titleBarDoubleClick() {
        switch UserDefaults.standard.string(forKey: "AppleActionOnDoubleClick") {
        case "None": break
        case "Minimize": performMiniaturize(nil)
        default: performZoom(nil)
        }
    }
}

/// Lies unseen among the lights and puts them in place when the title bar is laid out, which is always
/// before it is drawn. A light can't be moved back in the moment it is told to go somewhere.
private final class LightPlacer: NSView {
    @objc func again() { needsLayout = true }

    override func layout() {
        super.layout()
        (window as? MainWindow)?.placeLights()
    }
}

/// The colour of the page's background. Kept, so that the window opens in it.
struct Room {
    var red, green, blue: Int
    var dark: Bool

    init?(hex: String, dark: Bool) {
        guard hex.utf8.count == 7, hex.first == "#", let n = Int(hex.dropFirst(), radix: 16), n >= 0 else { return nil }
        (red, green, blue, self.dark) = (n >> 16, n >> 8 & 255, n & 255, dark)
    }

    var color: NSColor { NSColor(srgbRed: CGFloat(red) / 255, green: CGFloat(green) / 255, blue: CGFloat(blue) / 255, alpha: 1) }

    static var last: Room {
        Setup.defaults.string(forKey: "room").flatMap { Room(hex: $0, dark: Setup.defaults.object(forKey: "dark") as? Bool ?? true) }
            ?? Room(hex: "#11171b", dark: true)!
    }

    func remember() {
        Setup.defaults.set(String(format: "#%02x%02x%02x", red, green, blue), forKey: "room")
        Setup.defaults.set(dark, forKey: "dark")
    }
}
