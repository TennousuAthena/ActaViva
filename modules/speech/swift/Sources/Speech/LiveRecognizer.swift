import Foundation
import MLX
import SpeechVAD

/// One recording's preview. Feed is called serially, off the audio threads.
/// Keep a quarter second of lead-in between utterances and at most one
/// decoding window while someone speaks. The saved transcript is independent.
final class LiveRecognizer: Preview, @unchecked Sendable {
    private let detector: StreamingVADProcessor
    private let decode: ([Float]) async throws -> String
    private let onClose: () -> Void
    private var audio = [Float]()
    private var base = 0
    private var start: Int?
    private var lastPartial = 0
    private static let rate = SpeechEngine.rate
    private static let lead = Int(Recognizer.preRollSeconds * Double(rate))
    private static let limit = Int(Recognizer.maxSegmentSeconds) * rate

    init(vad: SileroVADModel, decode: @escaping ([Float]) async throws -> String, onClose: @escaping () -> Void) {
        detector = StreamingVADProcessor(model: vad, config: .sileroDefault)
        self.decode = decode
        self.onClose = onClose
    }

    func close() throws { onClose() }

    func feed(pcm: Data) async throws -> [Caption] {
        try Task.checkCancellation()
        let samples = pcm.withUnsafeBytes { data in
            data.bindMemory(to: Int16.self).map { Float(Int16(littleEndian: $0)) / 32768 }
        }
        audio.append(contentsOf: samples)
        let events = try MLX.withError { errors in
            let events = detector.process(samples: samples)
            try errors.check()
            return events
        }
        let end = base + audio.count
        func position(_ time: Float) -> Int { min(end, Int((time * Float(Self.rate)).rounded())) }
        var out = [Caption]()
        func emit(to stop: Int, final: Bool) async throws {
            guard let start, stop > start else { return }
            let text = try await decode(Array(audio[(start - base)..<(stop - base)]))
            if final || !text.isEmpty {
                out.append(Caption(text: text, final: final, startSample: start, endSample: stop))
            }
            lastPartial = stop
        }
        var committed = base
        for event in events {
            switch event {
            case .speechStarted(let time):
                start = max(committed, position(time) - Self.lead)
                lastPartial = position(time)
            case .speechEnded(let segment):
                let stop = position(segment.endTime)
                try await emit(to: stop, final: true)
                start = nil
                committed = max(committed, stop)
            }
        }
        if let first = start {
            if end - first >= Self.limit {
                try await emit(to: end, final: true)
                start = end
            } else if end - lastPartial >= (lastPartial - first < Self.rate ? Self.rate : Self.rate * 3 / 2) {
                try await emit(to: end, final: false)
            }
        }
        // Silero confirms speech after onset. Retain that delay as well as the lead-in.
        let keepFrom = max(committed, start ?? (end - Self.rate))
        if keepFrom > base {
            audio.removeFirst(keepFrom - base)
            base = keepFrom
        }
        return out
    }
}
