import AppKit
import WebKit

/// How this copy was started. Tests set these variables to stay away from the real library.
enum Setup {
    private static let env = ProcessInfo.processInfo.environment
    private static func text(_ name: String) -> String? { env[name].flatMap { $0.isEmpty ? nil : $0 } }

    static let state = text("SERIFU_STATE")
    static let port = text("SERIFU_PORT")
    static let demo = text("SERIFU_DEMO") != nil
    static let tracing = text("SERIFU_TRACE") != nil
    /// Another library, so its window and what its page keeps are apart from the real ones too.
    static let apart = state != nil || port != nil || demo

    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "dev"

    static let defaults = apart ? UserDefaults(suiteName: "app.serifu.mac.apart")! : .standard

    static let pictures = text("SERIFU_PICTURES").map { URL(fileURLWithPath: $0, isDirectory: true) }
        ?? FileManager.default.urls(for: .picturesDirectory, in: .userDomainMask)[0].appendingPathComponent("Serifu", isDirectory: true)

    /// Where the library is, or nil for the demo's own temporary one.
    static let library: URL? = state.map { URL(fileURLWithPath: $0, isDirectory: true) }
        ?? (demo ? nil : FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("serifu", isDirectory: true))

    static let serverFlags = ["--app"]
        + (port.map { ["--port", $0] } ?? [])
        + (state.map { ["--state", $0] } ?? [])
        + (demo ? ["--demo"] : [])

    @MainActor static func webData() -> WKWebsiteDataStore {
        apart ? WKWebsiteDataStore(forIdentifier: UUID(uuidString: "5E41F000-0000-4000-8000-000000000001")!) : .default()
    }
}

/// With SERIFU_TRACE=1, prints how long after the start of the process something happened.
func trace(_ what: @autoclosure () -> String) {
    guard Setup.tracing else { return }
    FileHandle.standardError.write(Data(String(format: "serifu %6.0f ms  %@\n", (Date().timeIntervalSince1970 - started) * 1000, what()).utf8))
}

private let started: Double = {
    var info = kinfo_proc(), size = MemoryLayout<kinfo_proc>.stride
    var name = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
    sysctl(&name, 4, &info, &size, nil, 0)
    let t = info.kp_proc.p_starttime
    return Double(t.tv_sec) + Double(t.tv_usec) / 1e6
}()
