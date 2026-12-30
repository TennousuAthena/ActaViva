import Foundation

// A reader on the committed raw track, entirely independent of the tap and
// encoder. Closing the recorder never waits for a model to catch up.
@MainActor final class LiveReader: LiveTranscriber {
    private final class End: @unchecked Sendable {
        private let lock = NSLock()
        private var frame: Int?
        func set(_ value: Int) { lock.withLock { frame = value } }
        var value: Int? { lock.withLock { frame } }
    }
    // Keep the preview and map, then run the whole file with speaker separation.
    let requiresFilePass = true
    var usesSystemLanguage: Bool { route.usesSystemLanguage }
    private var end = End()
    private var job: Task<Void, Never>?
    private let route: LocalRoute
    private let decode: OfflineHost.Decode
    init(_ route: LocalRoute, decode: @escaping OfflineHost.Decode = OfflineHost.recognize) {
        self.route = route
        self.decode = decode
    }

    func open(_ audio: URL, from frame: Int) -> AsyncThrowingStream<LiveUpdate, Error> {
        cancel()
        end = End()
        let (stream, output) = AsyncThrowingStream<LiveUpdate, Error>.makeStream(bufferingPolicy: .bufferingOldest(80))
        job = Task.detached(priority: .utility) { [route, end, decode] in
            do {
                let input = try FileHandle(forReadingFrom: audio)
                defer { try? input.close() }
                let apple = route.source == .system ? try await makeDictation().listen(locale: route.locale) : nil
                defer { apple?.close() }
                let origin = Double(frame) / 16000
                func emit(_ update: LiveUpdate) throws {
                    try Task.checkCancellation()
                    guard case .enqueued = output.yield(update) else { throw NativeError.unsupported }
                }
                func captions(_ phrases: [Phrase]) throws {
                    for phrase in phrases where !phrase.text.isEmpty {
                        if phrase.final {
                            try emit(.confirmed(LiveTurn(index: 0, start: phrase.start + origin, end: phrase.end + origin, text: phrase.text)))
                        } else { try emit(.draft(phrase.text)) }
                    }
                }
                var position = frame
                let window = apple == nil ? 6 * 16000 : 3200
                while true {
                    try Task.checkCancellation()
                    let final = end.value
                    let available = Int(try input.seekToEnd() / 2) - position
                    guard available >= 0, available <= 60 * 16000 else { throw MediaError.unreadable }
                    if let final {
                        guard position + available == final else { throw MediaError.unreadable }
                        if position == final { break }
                    } else if available < window {
                        try await Task.sleep(for: .milliseconds(120))
                        continue
                    }
                    var count = min(window, available)
                    try input.seek(toOffset: UInt64(position * 2))
                    guard let data = try input.read(upToCount: count * 2), data.count == count * 2 else { throw MediaError.unreadable }
                    if let apple {
                        try captions(try await apple.feed(pcm: data))
                    } else {
                        var samples = data.withUnsafeBytes { raw in raw.bindMemory(to: Int16.self).map { Float($0) / 32768 } }
                        if count == window && (final == nil || available > window) {
                            count = OfflineHost.pause(in: samples)
                            samples.removeLast(samples.count - count)
                        }
                        if samples.contains(where: { abs($0) > 0.0005 }) {
                            let text = try await decode(samples, route.language).trimmingCharacters(in: .whitespacesAndNewlines)
                            if !text.isEmpty {
                                try emit(.confirmed(LiveTurn(index: 0, start: Double(position) / 16000,
                                                             end: Double(position + count) / 16000, text: text)))
                            }
                        }
                    }
                    position += count
                }
                if let apple { try captions(try await apple.finish()) }
                try emit(.complete(position))
                output.finish()
            } catch { output.finish(throwing: error) }
        }
        return stream
    }
    func finish(at frame: Int) { end.set(frame) }
    func cancel() { job?.cancel(); job = nil }
}
