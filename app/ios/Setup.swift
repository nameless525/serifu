import UIKit

/// Where everything is. Worked out before the core starts, since that sets HOME for the whole process.
enum Setup {
    #if targetEnvironment(simulator)
    // A simulator is on the network of its Mac, where Serifu may be running too.
    private static let env = ProcessInfo.processInfo.environment
    static let port = env["SERIFU_PORT"].flatMap { Int($0) } ?? 47290
    static let demo = env["SERIFU_DEMO"].map { !$0.isEmpty } ?? false
    static let tracing = env["SERIFU_TRACE"].map { !$0.isEmpty } ?? false
    #else
    static let port = 0 // the usual one
    static let demo = false
    static let tracing = false
    #endif

    private static func folder(_ d: FileManager.SearchPathDirectory) -> URL { FileManager.default.urls(for: d, in: .userDomainMask)[0] }

    static let state = folder(.applicationSupportDirectory).appendingPathComponent(demo ? "serifu-demo" : "serifu", isDirectory: true)
    /// Documents, which the Files app shows.
    static let videos = folder(.documentDirectory)
    /// Frames that were saved, until they are in Photos.
    static let pictures = folder(.cachesDirectory).appendingPathComponent("pictures", isDirectory: true)
    private static let temp = FileManager.default.temporaryDirectory.appendingPathComponent("work", isDirectory: true)

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "dev"

    static let places = ProcessInfo.processInfo.environment.filter { $0.key == "HOME" || $0.key == "TMPDIR" }

    #if targetEnvironment(simulator)
    /// The demo begins anew each time. It keeps its downloads in its own folder, and here that is Documents too.
    static func prepareDemo() {
        guard demo else { return }
        let f = FileManager.default
        try? f.removeItem(at: state)
        try? f.createDirectory(at: state, withIntermediateDirectories: true)
        try? f.createSymbolicLink(at: state.appendingPathComponent("downloads"), withDestinationURL: videos)
    }
    #endif

    /// phone.Config, see internal/phone/phone.go.
    static let config: String = {
        let c: [String: Any] = [
            "state": state.path, "tools": Bundle.main.bundleURL.appendingPathComponent("tools").path, "videos": videos.path,
            "pictures": pictures.path, "temp": temp.path, "system": "ios",
            "name": UIDevice.current.userInterfaceIdiom == .pad ? "This tablet" : "This phone",
            "zone": TimeZone.current.identifier, "version": version, "port": port, "demo": demo,
        ]
        return String(decoding: try! JSONSerialization.data(withJSONObject: c), as: UTF8.self)
    }()

    /// Videos are large and can be fetched again. Everything else belongs in a backup.
    static func keepVideosOutOfBackups() {
        DispatchQueue.global(qos: .utility).async {
            var v = URLResourceValues()
            v.isExcludedFromBackup = true
            let inside = (try? FileManager.default.contentsOfDirectory(at: videos, includingPropertiesForKeys: nil)) ?? []
            for var u in [videos] + inside { try? u.setResourceValues(v) }
        }
    }
}

/// In a simulator with SERIFU_TRACE=1, prints how long after the start of the process something happened.
func trace(_ what: @autoclosure () -> String) {
    guard Setup.tracing else { return }
    let line = String(format: "serifu %6.0f ms  %@\n", (Date().timeIntervalSince1970 - started) * 1000, what())
    write(out, line, line.utf8.count)
}

private let out = dup(2) // the core puts something else in the place of standard error

private let started: Double = {
    var info = kinfo_proc(), size = MemoryLayout<kinfo_proc>.stride
    var name = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
    sysctl(&name, 4, &info, &size, nil, 0)
    let t = info.kp_proc.p_starttime
    return Double(t.tv_sec) + Double(t.tv_usec) / 1e6
}()
