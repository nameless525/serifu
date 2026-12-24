import Foundation

/// The Go server in Contents/Helpers, or another copy of Serifu that already has the library.
/// Everything here is used and answers on the main thread.
final class Server {
    enum Trouble {
        case older(version: String) // another version has the library
        case failed(String) // it did not start, and this is why
        case fell(String) // it keeps ending, and these are its last lines
    }

    var onReady: (URL) -> Void = { _ in }
    var onTrouble: (Trouble) -> Void = { _ in }

    private(set) var url: URL?
    /// The server belongs to another copy, so it goes on without us.
    private(set) var joined = false

    private var process: Process?
    private var stdin: FileHandle?
    private var log = Log()
    private var stopping = false
    private var whenStopped: (() -> Void)?
    private var falls: [Date] = []
    private let lock = NSLock()
    private var said: (Answer?, Process)?

    private struct Answer: Decodable {
        var url: URL?
        var joined: Bool?
        var version: String?
        var error: String?
    }

    func start() {
        let p = Process(), input = Pipe(), output = Pipe(), errors = Pipe()
        p.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/serifu")
        p.arguments = Setup.serverFlags
        p.environment = Server.environment
        p.currentDirectoryURL = URL(fileURLWithPath: "/")
        (p.standardInput, p.standardOutput, p.standardError) = (input, output, errors)
        let log = Log(), exited = DispatchSemaphore(value: 0), drained = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in exited.signal() }
        (process, stdin, self.log, joined) = (p, input.fileHandleForWriting, log, false)

        // Two threads that wait, which costs nothing. The server ends when `input` closes, even if we crash.
        Thread.detachNewThread {
            do { try p.run() } catch {
                DispatchQueue.main.async { self.ended(p, saying: error.localizedDescription) }
                return
            }
            trace("server started")
            Thread.detachNewThread {
                while case let data = errors.fileHandleForReading.availableData, !data.isEmpty { log.add(data) }
                drained.signal()
            }
            var line = Data()
            while !line.contains(0x0A), case let data = output.fileHandleForReading.availableData, !data.isEmpty { line += data }
            let answer = try? JSONDecoder().decode(Answer.self, from: line)
            self.lock.withLock { self.said = (answer, p) }
            DispatchQueue.main.async { self.catchUp() }
            exited.wait()
            _ = drained.wait(timeout: .now() + 0.2) // its last words may still be on the way
            DispatchQueue.main.async { self.ended(p, saying: nil) }
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 15) { [weak self] in
            guard let self, self.process === p, self.url == nil, p.isRunning else { return }
            log.add(Data("It did not answer within 15 seconds.\n".utf8))
            kill(p.processIdentifier, SIGKILL)
        }
    }

    /// Hears what the server said, now and not when the main thread gets round to it: that is busy
    /// with opening the window for longer than the server takes to start.
    func catchUp() {
        guard let (answer, p) = lock.withLock({ defer { said = nil }; return said }) else { return }
        heard(answer, from: p)
    }

    private func heard(_ answer: Answer?, from p: Process) {
        guard process === p, !stopping, let answer else { return }
        if let error = answer.error {
            process = nil
            onTrouble(error == "older" ? .older(version: answer.version ?? "") : .failed(error))
        } else if let url = answer.url, url.scheme == "http", url.host == "127.0.0.1", url.port != nil {
            trace("server ready\(answer.joined == true ? ", joined" : "")")
            self.url = url
            joined = answer.joined ?? false
            if joined {
                process = nil // that one only looked, and is done
                watchOther()
            }
            onReady(url)
        }
    }

    private func ended(_ p: Process, saying words: String?) {
        guard process === p else { return }
        (process, stdin, url) = (nil, nil, nil)
        if stopping {
            whenStopped?()
            whenStopped = nil
        } else {
            fell(words ?? log.text)
        }
    }

    /// Starts again without a word, unless that keeps happening.
    private func fell(_ words: String) {
        url = nil
        let now = Date()
        falls = falls.filter { now.timeIntervalSince($0) < 60 } + [now]
        trace("server gone, \(falls.count) in a minute")
        if falls.count > 3 {
            falls = []
            onTrouble(.fell(words))
        } else {
            start()
        }
    }

    /// The other copy holds the lock on the library for as long as it runs, so waiting for the lock
    /// is waiting for its end. Then the library is ours to serve.
    private func watchOther() {
        guard let path = Setup.library?.appendingPathComponent("lock").path else { return }
        Thread.detachNewThread {
            let f = open(path, O_RDWR | O_CLOEXEC)
            guard f >= 0 else { return }
            while flock(f, LOCK_SH) != 0 { if errno != EINTR { close(f); return } }
            close(f)
            DispatchQueue.main.async { if self.joined, !self.stopping { self.joined = false; self.fell("") } }
        }
    }

    /// Lets the server save and close: first politely, then less so.
    func stop(then done: @escaping () -> Void) {
        stopping = true
        guard let p = process, p.isRunning else { return done() }
        whenStopped = done
        try? stdin?.close()
        for (after, sig) in [(3.0, SIGTERM), (4.0, SIGKILL)] {
            DispatchQueue.main.asyncAfter(deadline: .now() + after) { if p.isRunning { kill(p.processIdentifier, sig) } }
        }
    }

    /// An app gets almost no environment. Text tools need to know that text is UTF-8.
    private static var environment: [String: String] {
        var e = ProcessInfo.processInfo.environment
        if e["LANG"] == nil, e["LC_ALL"] == nil, e["LC_CTYPE"] == nil { e["LC_CTYPE"] = "UTF-8" }
        return e
    }
}

/// The last lines a server wrote, for when it has to be explained why it is gone.
private final class Log: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()

    func add(_ more: Data) {
        if Setup.tracing { FileHandle.standardError.write(more) }
        lock.withLock { data = (data + more).suffix(4096) }
    }

    var text: String {
        let all = lock.withLock { String(decoding: data, as: UTF8.self) }
        return all.split(separator: "\n").suffix(6).joined(separator: "\n")
    }
}
