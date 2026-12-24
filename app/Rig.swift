#if DEBUG
import AppKit
import WebKit

/// With SERIFU_RIG=1 a debug build takes orders on standard input, one a line, and answers on standard
/// output. Tests use it to press, look and break things without touching the rest of the Mac.
@MainActor enum Rig {
    static func start(_ d: AppDelegate) {
        guard ProcessInfo.processInfo.environment["SERIFU_RIG"] != nil else { return }
        setvbuf(stdout, nil, _IOLBF, 0)
        Thread.detachNewThread {
            while let line = readLine() {
                let (order, rest) = line.firstIndex(of: " ").map { (String(line[..<$0]), String(line[line.index(after: $0)...])) } ?? (line, "")
                RunLoop.main.perform(inModes: [.common, .modalPanel]) { MainActor.assumeIsolated { obey(order, rest, d) } }
                CFRunLoopWakeUp(CFRunLoopGetMain())
            }
            DispatchQueue.main.async { d.quitSoon() } // the test is gone
        }
    }

    /// SERIFU_RIG=front keeps the window above all others: WebKit draws nothing in a window that can't be seen.
    static func prepare(_ w: NSWindow) {
        guard ProcessInfo.processInfo.environment["SERIFU_RIG"] == "front", let area = NSScreen.main?.visibleFrame else { return }
        w.level = .floating
        w.setFrame(NSRect(x: area.maxX - 640, y: area.minY, width: 640, height: 480), display: false)
    }

    private static func say(_ s: Any?) { print("\(s ?? "nil")".replacingOccurrences(of: "\n", with: "\\n")) }

    private static func obey(_ order: String, _ rest: String, _ d: AppDelegate) {
        let w = d.window!, v = d.page.view
        let words = rest.split(separator: " ").map(String.init)
        switch order {
        case "js": v.callAsyncJavaScript(rest, in: nil, in: .page) { r in
            switch r { case .success(let x): say(x); case .failure(let e): say("error \(e)") }
        }
        case "shot": shoot(d, to: rest)
        case "key": say(press(rest, w)) // like "f", "shift+N", "cmd+k"
        case "post": // the way of a real key: through the event queue, with the window as the key window
            NSApp.postEvent(key(.keyDown, rest, w), atStart: false)
            NSApp.postEvent(key(.keyUp, rest, w), atStart: false)
            say("ok")
        case "active": say("\(NSApp.isActive) \(w.isKeyWindow)")
        case "menu": say(menu(rest))
        case "click": // from the top left, as the page counts
            let p = NSPoint(x: Double(words[0])!, y: w.contentView!.bounds.height - Double(words[1])!)
            for t in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
                w.sendEvent(NSEvent.mouseEvent(with: t, location: p, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                               windowNumber: w.windowNumber, context: nil, eventNumber: 0, clickCount: Int(words.dropFirst(2).first ?? "1")!, pressure: 1)!)
            }
            say("ok")
        case "hit":
            let p = NSPoint(x: Double(words[0])!, y: w.contentView!.bounds.height - Double(words[1])!)
            say(w.contentView!.superview!.hitTest(p).map { "\(type(of: $0))" })
        case "lights":
            say([.closeButton, .miniaturizeButton, .zoomButton].compactMap { w.standardWindowButton($0) }.map { b in
                let r = b.convert(b.bounds, to: nil)
                return "\(r.minX),\(w.frame.height - r.maxY) \(r.width)x\(r.height) alpha \(b.alphaValue)"
            }.joined(separator: "; "))
        case "size": w.setContentSize(NSSize(width: Double(words[0])!, height: Double(words[1])!)); say(w.frame)
        case "frame": say(w.frame)
        case "place": w.setFrame(NSRect(x: Double(words[0])!, y: Double(words[1])!, width: w.frame.width, height: w.frame.height), display: true); say(w.frame)
        case "insight": w.keepInSight(); say(w.frame)
        case "full": w.toggleFullScreen(nil); say("ok")
        case "mark": d.page.fullScreen = rest == "full"; say("ok") // what full screen tells the page, without taking the screen
        case "reopen": say(d.applicationShouldHandleReopen(NSApp, hasVisibleWindows: false))
        case "sheet": say((w.attachedSheet ?? NSApp.modalWindow).map { s in texts(s.contentView!).joined(separator: " | ") })
        case "answer" where w.attachedSheet is NSOpenPanel: // drawn by the system, so there are no buttons to press
            let p = w.attachedSheet as! NSOpenPanel
            say(p.directoryURL?.path)
            w.endSheet(p, returnCode: rest == "Choose" ? .OK : .cancel)
        case "answer": say((w.attachedSheet ?? NSApp.modalWindow).map { s in buttons(s.contentView!).first { $0.title == rest }?.performClick(nil) } != nil)
        case "load": v.load(URLRequest(url: URL(string: rest)!)); say("ok")
        case "state": say("url \(v.url?.absoluteString ?? "none") title \(w.title) alive \(d.page.alive) player \(d.page.player) badge \(NSApp.dockTile.badgeLabel ?? "none") visible \(w.occlusionState.contains(.visible))")
        case "context": // what is left of a context menu with these entries
            let m = NSMenu()
            for x in words {
                let i = x == "-" ? NSMenuItem.separator() : NSMenuItem(title: x, action: nil, keyEquivalent: "")
                i.identifier = .init("WKMenuItemIdentifier" + x)
                m.addItem(i)
            }
            v.willOpenMenu(m, with: NSEvent())
            say(m.items.map { $0.isSeparatorItem ? "-" : $0.title }.joined(separator: " "))
        case "quit": say("ok"); d.quitSoon()
        default: say("unknown")
        }
    }

    private static func texts(_ v: NSView) -> [String] {
        ((v as? NSTextField).map { [$0.stringValue] } ?? (v as? NSButton).map { ["[\($0.title)]"] } ?? []) + v.subviews.flatMap(texts)
    }

    private static func buttons(_ v: NSView) -> [NSButton] { ((v as? NSButton).map { [$0] } ?? []) + v.subviews.flatMap(buttons) }

    private static func press(_ what: String, _ w: NSWindow) -> String {
        if NSApp.mainMenu!.performKeyEquivalent(with: key(.keyDown, what, w)) { return "menu" }
        w.sendEvent(key(.keyDown, what, w))
        w.sendEvent(key(.keyUp, what, w))
        return "page"
    }

    private static func key(_ type: NSEvent.EventType, _ what: String, _ w: NSWindow) -> NSEvent {
        var parts = what.components(separatedBy: "+"), flags: NSEvent.ModifierFlags = []
        let key = ["space": " ", "left": "\u{F702}", "right": "\u{F703}", "up": "\u{F700}", "esc": "\u{1B}", "return": "\r"][parts.last!] ?? parts.last!
        parts.removeLast()
        for p in parts { flags.insert(["cmd": .command, "shift": .shift, "ctrl": .control, "opt": .option][p]!) }
        if key >= "\u{F700}" { flags.insert([.function, .numericPad]) }
        let codes: [String: UInt16] = [" ": 49, "\u{F702}": 123, "\u{F703}": 124, "\u{F700}": 126, "\u{1B}": 53, "\r": 36, "a": 0, "s": 1, "f": 3, "c": 8, "r": 15, "t": 17,
                                       "1": 18, "2": 19, "p": 35, "l": 37, "j": 38, "k": 40, "n": 45, "m": 46, "b": 11]
        return NSEvent.keyEvent(with: type, location: .zero, modifierFlags: flags, timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: w.windowNumber, context: nil,
                                characters: key, charactersIgnoringModifiers: key, isARepeat: false, keyCode: codes[key.lowercased()] ?? 0)!
    }

    /// "Playback" lists that menu; "Playback/Play" chooses an entry.
    private static func menu(_ path: String) -> String {
        let p = path.components(separatedBy: "/")
        guard let m = NSApp.mainMenu!.items.compactMap(\.submenu).first(where: { $0.title == p[0] }) else { return "no such menu" }
        m.update()
        if p.count == 1 {
            return m.items.filter { !$0.isHidden }.map { i in i.isSeparatorItem ? "-" : "\(i.title)\(i.keyEquivalent.isEmpty ? "" : " <\(i.keyEquivalentModifierMask.rawValue >> 16):\(i.keyEquivalent)>")\(i.isEnabled ? "" : " (off)")" }.joined(separator: ", ")
        }
        guard let i = m.items.firstIndex(where: { $0.title == p[1] }), m.items[i].isEnabled else { return "off" }
        m.performActionForItem(at: i)
        return "ok"
    }

    /// The page as it is drawn, with the lights where they are.
    private static func shoot(_ d: AppDelegate, to path: String) {
        d.page.view.takeSnapshot(with: nil) { image, error in
            guard let image else { return say("error \(error!)") }
            let w = d.window!, size = w.contentView!.bounds.size
            let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size.width * 2), pixelsHigh: Int(size.height * 2), bitsPerSample: 8, samplesPerPixel: 4,
                                       hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
            rep.size = size
            NSGraphicsContext.saveGraphicsState()
            NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
            image.draw(in: NSRect(origin: .zero, size: size))
            for b in [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton].compactMap({ w.standardWindowButton($0) }) where b.alphaValue > 0 {
                let r = b.bitmapImageRepForCachingDisplay(in: b.bounds)!
                b.cacheDisplay(in: b.bounds, to: r)
                r.draw(in: b.convert(b.bounds, to: nil))
            }
            NSGraphicsContext.restoreGraphicsState()
            try? rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: path))
            say("ok")
        }
    }
}
#endif
