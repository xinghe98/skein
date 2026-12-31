import Foundation
#if canImport(AVFoundation)
import AVFoundation
#endif

// MARK: - Notification Sound Types

public enum SkeinSoundCue: String, CaseIterable, Sendable {
    case done = "done"
    case input = "needs_input"
    case attention = "attention"
}

public struct NotificationSoundPrefs: Codable, Sendable, Equatable {
    public var enabled: Bool
    public var onDone: Bool
    public var onInput: Bool
    public var onAttention: Bool

    public init(
        enabled: Bool = true,
        onDone: Bool = true,
        onInput: Bool = true,
        onAttention: Bool = true
    ) {
        self.enabled = enabled
        self.onDone = onDone
        self.onInput = onInput
        self.onAttention = onAttention
    }

    public func isEnabled(for cue: SkeinSoundCue) -> Bool {
        guard enabled else { return false }
        switch cue {
        case .done: return onDone
        case .input: return onInput
        case .attention: return onAttention
        }
    }
}

// MARK: - 22,050 Hz 16-bit Mono PCM WAV Synthesizer

public enum SkeinSoundSynthesizer: Sendable {
    public static let sampleRate: Int = 22_050
    public static let bitsPerSample: Int = 16
    public static let channels: Int = 1

    private struct PulseSpec {
        let freqHz: Double
        let durationMs: Int
        let amplitude: Double
    }

    private struct CueSpec {
        let first: PulseSpec
        let gapMs: Int
        let second: PulseSpec
    }

    private static func spec(for cue: SkeinSoundCue) -> CueSpec {
        switch cue {
        case .done:
            return CueSpec(
                first: PulseSpec(freqHz: 523.25, durationMs: 78, amplitude: 0.24),
                gapMs: 14,
                second: PulseSpec(freqHz: 392.00, durationMs: 88, amplitude: 0.22)
            )
        case .input:
            return CueSpec(
                first: PulseSpec(freqHz: 440.00, durationMs: 82, amplitude: 0.24),
                gapMs: 16,
                second: PulseSpec(freqHz: 587.33, durationMs: 92, amplitude: 0.25)
            )
        case .attention:
            return CueSpec(
                first: PulseSpec(freqHz: 349.23, durationMs: 92, amplitude: 0.26),
                gapMs: 18,
                second: PulseSpec(freqHz: 277.18, durationMs: 100, amplitude: 0.24)
            )
        }
    }

    public static func synthesizeWavData(for cue: SkeinSoundCue) -> Data {
        let s = spec(for: cue)
        let nFirst = (sampleRate * s.first.durationMs) / 1000
        let nGap = (sampleRate * s.gapMs) / 1000
        let nSecond = (sampleRate * s.second.durationMs) / 1000
        let total = nFirst + nGap + nSecond
        var samples = [Int16](repeating: 0, count: total)
        renderRoundedPulse(into: &samples, offset: 0, count: nFirst, pulse: s.first)
        renderRoundedPulse(into: &samples, offset: nFirst + nGap, count: nSecond, pulse: s.second)
        return encodeWav(samples: samples, sampleRate: sampleRate)
    }

    private static func renderRoundedPulse(into dst: inout [Int16], offset: Int, count: Int, pulse: PulseSpec) {
        guard count > 0 else { return }
        let attackN = max(1, Int(Double(count) * 0.18))
        var releaseN = max(1, Int(Double(count) * 0.55))
        if attackN + releaseN > count { releaseN = count - attackN }
        let releaseStart = count - releaseN
        let releaseDenom = max(1, count - 1 - releaseStart)

        for i in 0..<count {
            let env: Double
            if i == 0 || i == count - 1 {
                env = 0.0
            } else if i < attackN {
                let u = Double(i) / Double(attackN)
                env = 0.5 * (1.0 - cos(Double.pi * u))
            } else if i >= releaseStart {
                let u = Double(i - releaseStart) / Double(releaseDenom)
                env = 0.5 * (1.0 + cos(Double.pi * u))
            } else {
                env = 1.0
            }
            let t = Double(i) / Double(sampleRate)
            let phase = 2.0 * Double.pi * pulse.freqHz * t
            let progress = Double(i) / Double(count)
            let harm2 = 0.12 * (1.0 - 0.7 * progress) * sin(2.0 * phase)
            let sampleVal = (sin(phase) + harm2) / 1.12
            let scaled = max(-32768.0, min(32767.0, sampleVal * env * pulse.amplitude * 32767.0))
            dst[offset + i] = Int16(scaled.rounded())
        }
    }

    private static func encodeWav(samples: [Int16], sampleRate: Int) -> Data {
        let bytesPerSample = bitsPerSample / 8
        let dataSize = samples.count * bytesPerSample * channels
        var data = Data()
        data.reserveCapacity(44 + dataSize)

        func appendAscii(_ s: String) {
            data.append(contentsOf: s.utf8)
        }
        func appendUInt16LE(_ v: UInt16) {
            var le = v.littleEndian
            withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
        }
        func appendUInt32LE(_ v: UInt32) {
            var le = v.littleEndian
            withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
        }

        appendAscii("RIFF")
        appendUInt32LE(UInt32(36 + dataSize))
        appendAscii("WAVE")
        appendAscii("fmt ")
        appendUInt32LE(16)
        appendUInt16LE(1)
        appendUInt16LE(UInt16(channels))
        appendUInt32LE(UInt32(sampleRate))
        appendUInt32LE(UInt32(sampleRate * channels * bytesPerSample))
        appendUInt16LE(UInt16(channels * bytesPerSample))
        appendUInt16LE(UInt16(bitsPerSample))
        appendAscii("data")
        appendUInt32LE(UInt32(dataSize))
        for sample in samples {
            var le = sample.littleEndian
            withUnsafeBytes(of: &le) { data.append(contentsOf: $0) }
        }
        return data
    }
}

// MARK: - Non-Blocking Audio Player

#if canImport(AVFoundation)
private final class SoundPlayerDelegate: NSObject, AVAudioPlayerDelegate, @unchecked Sendable {
    private let onFinished: @Sendable () -> Void

    init(onFinished: @escaping @Sendable () -> Void) {
        self.onFinished = onFinished
        super.init()
    }

    func audioPlayerDidFinishPlaying(_ player: AVAudioPlayer, successfully flag: Bool) {
        onFinished()
    }

    func audioPlayerDecodeErrorDidOccur(_ player: AVAudioPlayer, error: Error?) {
        if let error {
            NSLog("SkeinSoundPlayer: decode error: %@", String(describing: error))
        }
        onFinished()
    }
}
#endif

public final class SkeinSoundPlayer: @unchecked Sendable {
    private let lock = NSLock()
    private let playbackQueue = DispatchQueue(label: "io.github.xinghe98.skein.soundplayer", qos: .userInitiated)
    private var prefs: NotificationSoundPrefs
    private var wavCache: [SkeinSoundCue: Data] = [:]
    #if canImport(AVFoundation)
    // Accessed strictly on `playbackQueue`.
    private var activePlayer: AVAudioPlayer?
    private var activeDelegate: SoundPlayerDelegate?
    private var playbackToken: UInt64 = 0
    #endif

    public init(initialPrefs: NotificationSoundPrefs = NotificationSoundPrefs()) {
        self.prefs = initialPrefs
    }

    public func updatePrefs(_ newPrefs: NotificationSoundPrefs) {
        lock.lock()
        prefs = newPrefs
        lock.unlock()
    }

    public func currentPrefs() -> NotificationSoundPrefs {
        lock.lock()
        defer { lock.unlock() }
        return prefs
    }

    public func play(_ cue: SkeinSoundCue) {
        lock.lock()
        let allowed = prefs.isEnabled(for: cue)
        let cached = wavCache[cue]
        lock.unlock()
        guard allowed else { return }

        let wav = cached ?? {
            let generated = SkeinSoundSynthesizer.synthesizeWavData(for: cue)
            lock.lock()
            wavCache[cue] = generated
            lock.unlock()
            return generated
        }()

        #if canImport(AVFoundation)
        playbackQueue.async { [weak self] in
            guard let self else { return }
            #if os(iOS)
            do {
                let session = AVAudioSession.sharedInstance()
                try session.setCategory(.ambient, mode: .default, options: [.mixWithOthers])
                try session.setActive(true)
            } catch {
                NSLog("SkeinSoundPlayer: AVAudioSession configuration failed: %@", String(describing: error))
            }
            #endif

            self.activePlayer?.delegate = nil
            self.activePlayer?.stop()
            self.activePlayer = nil
            self.activeDelegate = nil

            self.playbackToken &+= 1
            let token = self.playbackToken

            do {
                let player = try AVAudioPlayer(data: wav)
                let delegate = SoundPlayerDelegate { [weak self] in
                    guard let self else { return }
                    self.playbackQueue.async { [weak self] in
                        guard let self, self.playbackToken == token else { return }
                        self.activePlayer = nil
                        self.activeDelegate = nil
                    }
                }
                player.delegate = delegate
                player.prepareToPlay()
                self.activePlayer = player
                self.activeDelegate = delegate
                if !player.play() {
                    NSLog("SkeinSoundPlayer: AVAudioPlayer.play() returned false for cue %@", cue.rawValue)
                    self.activePlayer = nil
                    self.activeDelegate = nil
                }
            } catch {
                NSLog("SkeinSoundPlayer: failed to play cue %@: %@", cue.rawValue, String(describing: error))
                self.activePlayer = nil
                self.activeDelegate = nil
            }
        }
        #endif
    }
}
