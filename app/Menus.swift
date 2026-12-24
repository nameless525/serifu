import AppKit

/// An entry that the page carries out.
final class Command: NSMenuItem {
    let name: String

    init(_ title: String, _ name: String, _ key: String = "", _ flags: NSEvent.ModifierFlags = .command) {
        self.name = name
        super.init(title: title, action: #selector(AppDelegate.runCommand(_:)), keyEquivalent: key)
        keyEquivalentModifierMask = flags
    }

    @available(*, unavailable) required init(coder: NSCoder) { fatalError() }
}

/// The player's keys belong to the page, because it knows whether someone is typing. The Playback menu
/// shows them and never takes them. (NSMenuDelegate has a method for this, but AppKit takes the keys all the same.)
final class MenuBar: NSMenu {
    weak var shownOnly: NSMenu?

    override func performKeyEquivalent(with e: NSEvent) -> Bool {
        if e.modifierFlags.isDisjoint(with: [.command, .control, .option]), let key = e.charactersIgnoringModifiers?.lowercased(),
           shownOnly?.items.contains(where: { $0.keyEquivalent == key }) == true { return false }
        return super.performKeyEquivalent(with: e)
    }
}

enum Menus {
    static func make() -> NSMenu {
        func item(_ title: String, _ action: Selector?, _ key: String = "", _ flags: NSEvent.ModifierFlags = .command) -> NSMenuItem {
            let i = NSMenuItem(title: title, action: action, keyEquivalent: key)
            i.keyEquivalentModifierMask = flags
            return i
        }
        func arrow(_ code: Int) -> String { String(UnicodeScalar(code)!) }
        let line = NSMenuItem.separator
        let bar = MenuBar()
        @discardableResult func menu(_ title: String, _ items: [NSMenuItem]) -> NSMenu {
            let m = NSMenu(title: title), top = NSMenuItem()
            m.items = items
            top.submenu = m
            bar.addItem(top)
            return m
        }

        let services = item("Services", nil)
        services.submenu = NSMenu()
        NSApp.servicesMenu = services.submenu
        menu("Serifu", [
            item("About Serifu", #selector(AppDelegate.showAbout(_:))),
            line(),
            Command("Settings…", "settings", ","),
            line(),
            services,
            line(),
            item("Hide Serifu", #selector(NSApplication.hide(_:)), "h"),
            item("Hide Others", #selector(NSApplication.hideOtherApplications(_:)), "h", [.command, .option]),
            item("Show All", #selector(NSApplication.unhideAllApplications(_:))),
            line(),
            item("Quit Serifu", #selector(NSApplication.terminate(_:)), "q"),
        ])
        menu("File", [
            item("Show Saved Pictures", #selector(AppDelegate.showPictures(_:))),
            line(),
            item("Close Window", #selector(AppDelegate.closeWindow(_:)), "w"),
        ])
        let alsoSearch = Command("Search", "search", "k") // two keys, one entry
        alsoSearch.isHidden = true
        alsoSearch.allowsKeyEquivalentWhenHidden = true
        menu("Edit", [
            item("Undo", Selector(("undo:")), "z"),
            item("Redo", Selector(("redo:")), "z", [.command, .shift]),
            line(),
            item("Cut", #selector(NSText.cut(_:)), "x"),
            item("Copy", #selector(NSText.copy(_:)), "c"),
            item("Paste", #selector(NSText.paste(_:)), "v"),
            item("Paste and Match Style", #selector(NSTextView.pasteAsPlainText(_:)), "v", [.command, .option, .shift]),
            item("Delete", #selector(NSText.delete(_:))),
            item("Select All", #selector(NSText.selectAll(_:)), "a"),
            line(),
            Command("Search", "search", "f"),
            alsoSearch,
        ])
        menu("View", [
            Command("Reload", "reload", "r"),
            line(),
            item("Enter Full Screen", #selector(AppDelegate.toggleFullScreen(_:)), "f", [.command, .control]),
        ])
        menu("Go", [
            Command("Back", "back", "["),
            Command("Forward", "forward", "]"),
            line(),
            Command("Home", "home", "1"),
            Command("Browse", "browse", "2"),
            Command("Week", "week", "3"),
            Command("Library", "library", "4"),
            Command("Downloads", "downloads", "5"),
        ])
        bar.shownOnly = menu("Playback", [
            Command("Play", "play", " ", []),
            Command("Next Episode", "next-episode", "n", .shift),
            Command("Previous Episode", "previous-episode", "b", .shift),
            line(),
            Command("Hear It Again", "again", "r", []),
            Command("Next Line", "next-line", arrow(NSRightArrowFunctionKey), .shift),
            Command("Previous Line", "previous-line", arrow(NSLeftArrowFunctionKey), .shift),
            Command("Forward 10 Seconds", "forward-10", "l", []),
            Command("Back 10 Seconds", "back-10", "j", []),
            line(),
            Command("Script", "script", "t", []),
            Command("Subtitles", "subtitles", "c", []),
            Command("Night Audio", "night-audio", "a", []),
            Command("Picture in Picture", "pip", "p", []),
            Command("Save Picture", "save-picture", "s", []),
            Command("Download Episode", "download", "d", []),
            line(),
            Command("Louder", "louder", arrow(NSUpArrowFunctionKey), []),
            Command("Quieter", "quieter", arrow(NSDownArrowFunctionKey), []),
            Command("Mute", "mute", "m", []),
        ])
        NSApp.windowsMenu = menu("Window", [
            item("Minimize", #selector(NSWindow.performMiniaturize(_:)), "m"),
            item("Zoom", #selector(NSWindow.performZoom(_:))),
            line(),
            item("Bring All to Front", #selector(NSApplication.arrangeInFront(_:))),
        ])
        NSApp.helpMenu = menu("Help", [
            Command("Keyboard Shortcuts", "shortcuts", "/"),
        ])
        return bar
    }

    /// What only the player understands.
    static let playback: Set = ["play", "next-episode", "previous-episode", "back-10", "forward-10", "next-line", "previous-line", "again", "script",
                                "subtitles", "night-audio", "pip", "save-picture", "download", "louder", "quieter", "mute"]
}
