import UIKit

/// The colour of the page's background. Kept, so that the app opens in it.
struct Room {
    var red, green, blue: Int
    var dark: Bool
    /// A dark picture lies under the status bar right now.
    var over = false

    init?(hex: String, dark: Bool) {
        guard hex.utf8.count == 7, hex.first == "#", let n = Int(hex.dropFirst(), radix: 16), n >= 0 else { return nil }
        (red, green, blue, self.dark) = (n >> 16, n >> 8 & 255, n & 255, dark)
    }

    var color: UIColor { UIColor(red: CGFloat(red) / 255, green: CGFloat(green) / 255, blue: CGFloat(blue) / 255, alpha: 1) }

    /// The page may follow the system, and that may have gone from light to dark since.
    static func last(systemDark: Bool) -> Room {
        let d = UserDefaults.standard, dark = d.object(forKey: "dark") as? Bool ?? systemDark
        if let hex = d.string(forKey: "room"), dark == systemDark || !d.bool(forKey: "asSystem"), let r = Room(hex: hex, dark: dark) { return r }
        return Room(hex: systemDark ? "#111110" : "#f7f7f5", dark: systemDark)! // also in Assets.xcassets, for the launch screen
    }

    func remember(systemDark: Bool) {
        let d = UserDefaults.standard
        d.set(String(format: "#%02x%02x%02x", red, green, blue), forKey: "room")
        d.set(dark, forKey: "dark")
        d.set(dark == systemDark, forKey: "asSystem")
    }
}
