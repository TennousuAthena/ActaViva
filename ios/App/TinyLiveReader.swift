import Foundation

/// Reads committed PCM through Go's TinyPreview on a dedicated background task.
/// Never touches the audio tap or blocks PCM writes; falling behind stops
/// captions cleanly while recording continues. Each open() carries a monotonic
/// session token so a late stop or poll from a superseded job can never close
/// or rewind a newer session on the same directory.
@MainActor final class TinyLiveReader: LiveTranscriber {
    private final class Control: @unchecked Sendable {
        private let lock = NSLock()
        private var endFrame: Int?
        private var flushPending = false
        private var waiter: CheckedContinuation<Void, Never>?

        func finish(at frame: Int) {
            let cont: CheckedContinuation<Void, Never>? = lock.withLock {
                endFrame = frame
                let c = waiter
                waiter = nil
                return c
            }
            cont?.resume()
        }

        func requestFlush() {
            let cont: CheckedContinuation<Void, Never>? = lock.withLock {
                flushPending = true
                let c = waiter
                waiter = nil
                return c
            }
            cont?.resume()
        }

        func cancelWait() {
            let cont: CheckedContinuation<Void, Never>? = lock.withLock {
                let c = waiter
                waiter = nil
                return c
            }
            cont?.resume()
        }

        func state() -> (end: Int?, flush: Bool) {
            lock.withLock {
                let f = flushPending
                flushPending = false
                return (endFrame, f)
            }
        }

        func sleep(milliseconds: Int) async throws {
            let alreadySignaled: Bool = lock.withLock { endFrame != nil || flushPending }
            if alreadySignaled { return }
            let timer = Task.detached(priority: .utility) { [weak self] in
                try? await Task.sleep(for: .milliseconds(milliseconds))
                self?.cancelWait()
            }
            await withTaskCancellationHandler {
                await withCheckedContinuation { (cont: CheckedContinuation<Void, Never>) in
                    let resumeNow: Bool = lock.withLock {
                        if endFrame != nil || flushPending || Task.isCancelled { return true }
                        waiter = cont
                        return false
                    }
                    if resumeNow { cont.resume() }
                }
            } onCancel: { [weak self] in
                self?.cancelWait()
            }
            timer.cancel()
            try Task.checkCancellation()
        }
    }
    private struct Request: Encodable, Sendable {
        let value: String
        let was: String
        let index: Int
        let model: String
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
    private var control = Control()
    private var job: Task<Void, Never>?
    private var generation: UInt64 = 0

    init(_ route: LocalRoute) {
        self.route = route
    }

    func open(_ audio: URL, from frame: Int) -> AsyncThrowingStream<LiveUpdate, Error> {
        cancel()
        let control = Control()
        self.control = control
        generation += 1
        let token = String(generation)
        let directory = audio.deletingLastPathComponent().path
        let (stream, output) = AsyncThrowingStream<LiveUpdate, Error>.makeStream(bufferingPolicy: .bufferingOldest(80))
        job = Task.detached(priority: .utility) {
            var stopped = false
            defer {
                if !stopped {
                    Task.detached(priority: .utility) {
                        // Only closes Go's session if it still matches this token.
                        let _: Reply? = try? await Library.shared.call("tinyPreview", Request(value: directory, was: token, index: 0, model: "", enabled: true))
                    }
                }
            }
            func emit(_ reply: Reply) throws {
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
            }
            do {
                await OfflineHost.unload()
                var position = frame
                while true {
                    try Task.checkCancellation()
                    let current = control.state()
                    let reply: Reply = try await Library.shared.call("tinyPreview", Request(value: directory, was: token, index: frame, model: current.flush ? "flush" : "", enabled: false))
                    try Task.checkCancellation()
                    try emit(reply)
                    position = max(position, reply.frames)
                    if let final = current.end {
                        if position >= final {
                            let tail: Reply = try await Library.shared.call("tinyPreview", Request(value: directory, was: token, index: frame, model: "", enabled: true))
                            stopped = true
                            try Task.checkCancellation()
                            try emit(tail)
                            _ = output.yield(.complete(final))
                            output.finish()
                            return
                        }
                        try await control.sleep(milliseconds: 50)
                        continue
                    }
                    try await control.sleep(milliseconds: 350)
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

    func pause() { control.requestFlush() }

    func finish(at frame: Int) { control.finish(at: frame) }

    func cancel() {
        control.cancelWait()
        job?.cancel()
        job = nil
    }
}
