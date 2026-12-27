import AVFoundation
import Foundation

/// A short, independent mix for speech recognition. Neither the audio threads
/// nor the files wait for a reader. Unavailable sources contribute silence.
final class PreviewMix: @unchecked Sendable {
    static let rate = 16_000
    private static let capacity = 4 * rate
    private let lock = NSLock()
    private var samples = [Float](repeating: 0, count: capacity)
    private var cursor = 0
    let format: AVAudioFormat

    init?() {
        guard let f = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(Self.rate),
                                    channels: 1, interleaved: false) else { return nil }
        format = f
    }

    // Advance over samples already read or too old to be useful. Clear them
    // before reusing their slots, including after a gap in either device.
    private func advance(to end: Int) {
        guard end > cursor else { return }
        for i in cursor..<min(end, cursor + Self.capacity) { samples[i % Self.capacity] = 0 }
        cursor = end
    }

    func add(_ audio: AVAudioPCMBuffer, at start: Int) {
        guard let data = audio.floatChannelData?[0] else { return }
        let end = start + Int(audio.frameLength)
        lock.withLock {
            guard end > cursor else { return }
            advance(to: end - Self.capacity)
            for i in max(cursor, start)..<end { samples[i % Self.capacity] += data[i - start] }
        }
    }

    func read(elapsed: Double, flush: Bool = false) -> Data {
        // Leave 200 ms for the slower track. The clock stops during pauses.
        let end = Int(elapsed * Double(Self.rate)) - (flush ? 0 : Self.rate / 5)
        return lock.withLock {
            guard end > cursor else { return Data() }
            advance(to: end - Self.capacity)
            var result = Data(count: (end - cursor) * 2)
            result.withUnsafeMutableBytes { bytes in
                let pcm = bytes.bindMemory(to: Int16.self)
                for i in cursor..<end {
                    let v = samples[i % Self.capacity]
                    pcm[i - cursor] = v.isFinite ? Int16(max(-1, min(1, v)) * 32767).littleEndian : 0
                }
            }
            advance(to: end)
            return result
        }
    }
}
