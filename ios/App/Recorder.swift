import Observation
import UIKit

struct RecordingGap: Codable, Sendable {
    let frame: Int
    let interrupted: Double
    var resumed: Double?
}

/// Expiration and normal completion can race. Release the assertion exactly
/// once and cancel the Go call so its live journal is available next launch.
@MainActor final class FinishLease {
    private var id = UIBackgroundTaskIdentifier.invalid
    private var work: Task<String, Error>?
    private var expired = false

    init() {
        id = UIApplication.shared.beginBackgroundTask(withName: "FinishLive") { [weak self] in
            MainActor.assumeIsolated { self?.expire() }
        }
    }

    var active: Bool { id != .invalid }

    func finish(_ capture: CompletedCapture) async throws -> String {
        if expired { throw CancellationError() }
        let task = Task<String, Error> {
            try Task.checkCancellation()
            return try await Library.shared.call("finish", capture)
        }
        work = task
        return try await task.value
    }

    func expire() {
        expired = true
        work?.cancel()
        end()
    }

    func end() {
        if id != .invalid { UIApplication.shared.endBackgroundTask(id); id = .invalid }
        work = nil
    }
}

@MainActor @Observable
final class Recorder {
    enum State { case idle, starting, recording, paused, interrupted, saving }
    private(set) var state = State.idle
    private(set) var frames = 0
    private(set) var level: Double = 0
    private(set) var saved: String?
    private(set) var preview: LiveTranscript?
    var transcriber: (any LiveTranscriber)?
    private(set) var denied = false
    var failure: String?
    var active: Bool { state != .idle && state != .starting }
    var seconds: Double { Double(frames) / 16000 }
    private let input: AudioInput
    private let feedback: RecordingFeedback
    private let capacity: () throws -> Int64
    private let create: (String) throws -> PCMTrack
    private let lease: () -> FinishLease
    private var directory = ""
    private var track: PCMTrack?
    private var monitor: Task<Void, Never>?
    private var restart: Task<Void, Never>?
    private var gaps: [RecordingGap] = []
    private var resuming = false
    private var retryWhenActive = false
    private var systemBusy = false
    private var sessionActive = false
    private var generation = 0
    private static let reserve: Int64 = 64 * 1024 * 1024

    init(input: AudioInput = Microphone(), feedback: RecordingFeedback = SystemRecordingFeedback(),
         transcriber: (any LiveTranscriber)? = nil,
         capacity: @escaping () throws -> Int64 = {
             let info = try FileManager.default.attributesOfFileSystem(forPath: NSHomeDirectory())
             return (info[.systemFreeSize] as? NSNumber)?.int64Value ?? 0
         }, create: @escaping (String) throws -> PCMTrack = PCMTrack.create,
         lease: @escaping () -> FinishLease = { FinishLease() }) {
        self.input = input
        self.feedback = feedback
        self.capacity = capacity
        self.transcriber = transcriber
        self.create = create
        self.lease = lease
    }

    func start() async {
        guard state == .idle, !AudioSession.shared.capturing else { return }
        state = .starting
        denied = false
        failure = nil
        frames = 0
        saved = nil
        level = 0
        gaps = []
        systemBusy = false
        AudioSession.shared.reserve(self)
        do {
            guard try capacity() > Self.reserve else { throw Library.Failure(message: tr("存储空间不足")) }
            guard await input.authorize() else {
                denied = true
                throw Library.Failure(message: tr("未获得麦克风权限"))
            }
            directory = try await Library.shared.call("start", ["mic": true])
            let file = try create(URL(filePath: directory).appending(path: "mic.pcm").path)
            track = file
            try await activate(file)
            state = .recording
            frames = file.status.frames
            if let transcriber { preview = LiveTranscript(transcriber, directory: directory) }
            let session = UUID().uuidString
            RecordingIntent.handle = { [weak self] id, command in
                guard let self, session == id else { return }
                switch command {
                case "pause": self.pause()
                case "resume": await self.resume()
                case "stop": await self.stop()
                default: break
                }
            }
            feedback.begin(session, .init(.recording, frames: frames))
            monitor = Task { [weak self] in
                while !Task.isCancelled {
                    do { try await Task.sleep(for: .milliseconds(250)) } catch { break }
                    guard let self, let file = self.track else { break }
                    let status = file.status
                    if self.state == .recording { self.level = max(file.takeLevel(), self.level * 0.8) }
                    let tick = status.frames / 16000 != self.frames / 16000
                    self.frames = status.frames
                    if tick && self.state == .recording { self.feedback.update(.init(.recording, frames: status.frames)) }
                    if let error = status.error { await self.stop(reason: error); break }
                    if (try? self.capacity()) ?? 0 <= Self.reserve + Int64(status.frames) * 3 {
                        await self.stop(reason: tr("存储空间不足，录音已停止"))
                        break
                    }
                }
            }
        } catch {
            if !directory.isEmpty { await stop(reason: error.localizedDescription) }
            else { state = .idle; AudioSession.shared.release(self); failure = error.localizedDescription }
        }
    }

    private func activate(_ file: PCMTrack) async throws {
        let token = generation
        if !sessionActive {
            try await AudioSession.shared.activate(input.driver)
            guard generation == token, track === file else { throw CancellationError() }
            sessionActive = true
        }
        try input.start(file)
    }

    private func drain(release: Bool) {
        level = 0
        generation += 1
        restart?.cancel()
        input.stop()
        frames = track?.status.frames ?? frames
        if release && (sessionActive || resuming) { AudioSession.shared.deactivate(input.driver) }
        sessionActive = false
        resuming = false
        retryWhenActive = false
    }

    func pause() {
        guard state == .recording || state == .interrupted else { return }
        state = .paused
        drain(release: true)
        preview?.pause()
        feedback.update(.init(.paused, frames: frames))
    }

    private func saveGaps() {
        let url = URL(filePath: directory).appending(path: "interruptions.json")
        do { try JSONEncoder().encode(gaps).write(to: url, options: .atomic) }
        catch { failure = error.localizedDescription }
    }

    private func markInterrupted() {
        state = .interrupted
        preview?.interrupted()
        if gaps.isEmpty || gaps.last?.resumed != nil {
            gaps.append(RecordingGap(frame: frames, interrupted: Date().timeIntervalSince1970))
            saveGaps()
        }
        feedback.update(.init(.interrupted, frames: frames))
    }

    func resume() async {
        guard !resuming, state == .paused || state == .interrupted, let file = track else { return }
        resuming = true
        let token = generation
        do {
            try await activate(file)
            systemBusy = false
            failure = nil
            if !gaps.isEmpty, gaps.last?.resumed == nil {
                gaps[gaps.count - 1].resumed = Date().timeIntervalSince1970
                saveGaps()
            }
            state = .recording
            feedback.update(.init(.recording, frames: frames))
        } catch {
            guard generation == token else { return }
            input.stop()
            markInterrupted()
            failure = tr("无法继续录音：{0}", error.localizedDescription)
        }
        resuming = false
        if retryWhenActive {
            retryWhenActive = false
            if !systemBusy && state == .interrupted { await resume() }
        }
    }

    func interrupted() {
        guard state == .recording || state == .interrupted || resuming else { return }
        systemBusy = true
        // iOS has already deactivated this session.
        drain(release: false)
        markInterrupted()
    }

    func interruptionEnded(resume allowed: Bool) async {
        systemBusy = false
        guard state == .interrupted else { return }
        if allowed { await foreground() }
        else { failure = tr("录音已中断，请手动继续") }
    }

    func foreground() async {
        guard state == .interrupted else { return }
        systemBusy = false
        // A foreground event can arrive while a background activation is
        // still waiting on the audio server. Preserve that retry opportunity.
        if resuming { retryWhenActive = true; return }
        await resume()
    }

    func reset() async {
        guard state == .recording || state == .interrupted else { return }
        drain(release: false)
        markInterrupted()
        if !systemBusy { await resume() }
    }

    func configurationChanged(_ id: ObjectIdentifier) {
        if input.engineID == id { routeChanged() }
    }

    func routeChanged() {
        // Activation emits its own route notifications. Ignore them while it
        // is pending and coalesce a physical device's route + engine events.
        guard !resuming, !systemBusy, state == .recording || state == .interrupted else { return }
        restart?.cancel()
        restart = Task {
            do { try await Task.sleep(for: .milliseconds(150)) } catch { return }
            guard !systemBusy, !resuming else { return }
            if state == .interrupted { await resume(); return }
            guard state == .recording, input.needsRebuild, let track else { return }
            input.stop()
            frames = track.status.frames
            do { try input.start(track) }
            catch {
                input.stop()
                markInterrupted()
                failure = tr("无法继续录音：{0}", error.localizedDescription)
            }
        }
    }

    @discardableResult func stop(reason: String? = nil) async -> String? {
        guard !directory.isEmpty, state != .saving else { return nil }
        let background = lease()
        defer { background.end() }
        state = .saving
        drain(release: true)
        RecordingIntent.handle = nil
        feedback.end()
        let file = track
        track = nil
        await Task.detached { file?.close() }.value
        frames = file?.status.frames ?? 0
        failure = reason ?? file?.status.error
        defer {
            directory = ""
            preview = nil
            state = .idle
            AudioSession.shared.release(self)
            monitor?.cancel()
            monitor = nil
        }
        do {
            let capture = await preview?.complete(frames, clean: gaps.isEmpty && failure == nil) ?? CompletedCapture(value: directory)
            saved = try await background.finish(capture)
            return saved
        }
        catch {
            if frames > 0 || failure == nil { failure = error.localizedDescription }
            return nil
        }
    }
}
