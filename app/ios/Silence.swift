import AVFoundation

/// WebKit plays the sound in a process of its own, and that is the one the system surely keeps awake. The
/// video comes from our process, so it has to stay awake too. Playing silence beside it does that.
@MainActor final class Silence {
    var on = false {
        didSet {
            guard on != oldValue else { return }
            if on {
                try? AVAudioSession.sharedInstance().setActive(true)
                let playing = player?.play() ?? false
                trace("silence \(playing ? "on" : "failed")")
            } else {
                player?.stop()
                trace("silence off")
            }
        }
    }

    /// One second of nothing, over and over: 8000 samples of 8 bits, whose middle is 128.
    private lazy var player: AVAudioPlayer? = {
        func n4(_ n: UInt32) -> Data { withUnsafeBytes(of: n.littleEndian) { Data($0) } }
        func n2(_ n: UInt16) -> Data { withUnsafeBytes(of: n.littleEndian) { Data($0) } }
        let form = n2(1) + n2(1) + n4(8000) + n4(8000) + n2(1) + n2(8)
        let wav = Data("RIFF".utf8) + n4(8036) + Data("WAVEfmt ".utf8) + n4(16) + form + Data("data".utf8) + n4(8000) + Data(repeating: 128, count: 8000)
        let p = try? AVAudioPlayer(data: wav)
        p?.numberOfLoops = -1
        return p
    }()
}
