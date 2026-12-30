import Foundation

/// Reads committed PCM through Go's TinyPreview on a dedicated background task.
/// Never touches the audio tap or blocks PCM writes; falling behind stops
/// captions cleanly while recording continues. Each open() carries a monotonic
/// session token so a late stop or poll from a superseded job can never close
/// or rewind a newer session on the same directory.
@MainActor final class TinyLiveReader: LiveTranscriber {
    private final class End: @unchecked Sendable {
        private let lock = NSLock()
        private var frame: Int?
        func set(_ value: Int) { lock.withLock { frame = value } }
        var value: Int? { lock.withLock { frame } }
    }
    private struct Request: Encodable, Sendable {
        let value: String
        let was: String
        let index: Int
        let enabled: Bool
    }
    private struct Segment: Decodable, Sendable {
        let start, end: Double
        let text: String
    }
    private struct Reply: Decodable, Sendable {
        let turns: [Segment]?
        let warn: String?
        let frames: Int
    }

    let requiresFilePass = true
    let usesSystemLanguage = false
    private let route: LocalRoute
    private var end = End()
    private var job: Task<Void, Never>?
    private var generation: UInt64 = 0

    init(_ route: LocalRoute) {
        self.route = route
    }

    func open(_ audio: URL, from frame: Int) -> AsyncThrowingStream<LiveUpdate, Error> {
        cancel()
        end = End()
        generation += 1
        let token = String(generation)
        let directory = audio.deletingLastPathComponent().path
        let (stream, output) = AsyncThrowingStream<LiveUpdate, Error>.makeStream(bufferingPolicy: .bufferingOldest(80))
        job = Task.detached(priority: .utility) { [end] in
            defer {
                Task.detached(priority: .utility) {
                    // Only closes Go's session if it still matches this token.
                    let _: Reply? = try? await Library.shared.call("tinyPreview", Request(value: directory, was: token, index: 0, enabled: true))
                }
            }
            do {
                await OfflineHost.unload()
                var position = frame
                while true {
                    try Task.checkCancellation()
                    let final = end.value
                    let reply: Reply = try await Library.shared.call("tinyPreview", Request(value: directory, was: token, index: frame, enabled: false))
                    try Task.checkCancellation()
                    if let warning = reply.warn, !warning.isEmpty {
                        _ = output.yield(.notice(warning))
                    }
                    for segment in reply.turns ?? [] {
                        let text = segment.text.trimmingCharacters(in: .whitespacesAndNewlines)
                        guard !text.isEmpty else { continue }
                        guard case .enqueued = output.yield(.confirmed(LiveTurn(index: 0, start: segment.start, end: segment.end, text: text))) else {
                            throw NativeError.unsupported
                        }
                    }
                    position = max(position, reply.frames)
                    if let final {
                        if position >= final {
                            _ = output.yield(.complete(final))
                            output.finish()
                            return
                        }
                        try await Task.sleep(for: .milliseconds(80))
                        continue
                    }
                    try await Task.sleep(for: .milliseconds(350))
                }
            } catch {
                if let failure = error as? Library.Failure, !failure.message.isEmpty {
                    _ = output.yield(.notice(failure.message))
                }
                output.finish(throwing: error)
            }
        }
        return stream
    }

    func finish(at frame: Int) { end.set(frame) }

    func cancel() {
        job?.cancel()
        job = nil
    }
}
