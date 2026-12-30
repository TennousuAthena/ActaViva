import AVFoundation
import Security
import SwiftUI

private func check(_ value: Bool, _ what: String) throws {
    guard value else { throw Library.Failure(message: what) }
}
private func pass(_ message: String) { print("Audio PASS " + message); fflush(stdout) }
private let home = URL.applicationSupportDirectory.appending(path: "AudioTests")
private let library = Library.shared

private final class FakeSession: @unchecked Sendable {
    private let lock = NSLock()
    private var events: [String] = []
    private var failures = 0
    private var gate: DispatchSemaphore?
    var history: [String] { lock.withLock { events } }
    func failNext(_ count: Int) { lock.withLock { failures = count } }
    func holdActivation(_ semaphore: DispatchSemaphore) { lock.withLock { gate = semaphore } }
    var driver: SessionDriver {
        SessionDriver(activate: { [self] in
            precondition(!Thread.isMainThread)
            let pause = lock.withLock {
                events.append("on")
                defer { gate = nil }
                return gate
            }
            if let pause { precondition(pause.wait(timeout: .now() + 5) == .success) }
            try lock.withLock {
                if failures > 0 {
                    failures -= 1
                    throw Library.Failure(message: "cannotStartRecording")
                }
            }
        }, deactivate: { [self] in
            precondition(!Thread.isMainThread)
            lock.withLock { events.append("off") }
        })
    }
}

@MainActor private final class Alerts: RecordingAlerts {
    var prompts = 0, warnings = 0, clears = 0
    func authorize() { prompts += 1 } // simulate denial
    func interrupt() { warnings += 1 }
    func clear() { clears += 1 }
}

@MainActor private final class Feedback: RecordingFeedback {
    var session = ""
    var status: CaptureStatus?
    func begin(_ id: String, _ status: CaptureStatus) { session = id; update(status) }
    func update(_ status: CaptureStatus) { self.status = status }
    func end() { status = nil }
}

@MainActor private final class Synthetic: AudioInput {
    let session = FakeSession()
    var driver: SessionDriver { session.driver }
    var needsRebuild = false
    var engineID: ObjectIdentifier? { ObjectIdentifier(self) }
    var allowed = true, broken = false
    var track: PCMTrack?
    var starts = 0
    var available: Int64 = 5_000_000_000
    func authorize() async -> Bool { allowed }
    func start(_ track: PCMTrack) throws {
        if broken { throw Library.Failure(message: "disconnected") }
        self.track = track
        needsRebuild = false
        starts += 1
    }
    func stop() { track = nil }
    func send(_ seconds: Int) {
        let tone = (0..<16000).map { Int16(7000 * sin(Double($0) * 0.16)) }
        for _ in 0..<seconds { if let track { tone.withUnsafeBufferPointer(track.append) } }
    }
}

private func memory() -> Int {
    var info = mach_task_basic_info()
    var count = mach_msg_type_number_t(MemoryLayout.size(ofValue: info) / MemoryLayout<integer_t>.size)
    let result = withUnsafeMutablePointer(to: &info) { ptr in
        ptr.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
            task_info(mach_task_self_, task_flavor_t(MACH_TASK_BASIC_INFO), $0, &count)
        }
    }
    precondition(result == KERN_SUCCESS)
    return Int(info.resident_size) / 1024
}

private func twoHours(track: PCMTrack, path: URL) async throws {
    // Embed a unique marker in every second. Read back and compare every sample.
    let tone = (0..<16000).map { Int16(5000 * sin(Double($0) * 0.11)) }
    var block = tone
    var sizes: [Int] = []
    for i in 0..<7200 {
        block[0] = Int16(i)
        block.withUnsafeBufferPointer(track.append)
        if i % 600 == 599 { sizes.append(memory()) }
    }
    try check(track.status.frames == 7200 * 16000, "incorrect count")
    try check(sizes.max()! - sizes.min()! < 24 * 1024, "capture memory grew: \(sizes)")
    let file = try FileHandle(forReadingFrom: path)
    defer { try? file.close() }
    for i in 0..<7200 {
        block[0] = Int16(i)
        let expected = block.withUnsafeBytes { Data($0) }
        try check(try file.read(upToCount: 32000) == expected, "missing/duplicated samples at \(i)")
    }
    try check(try file.read(upToCount: 1) == nil, "extra data")
    pass("7200s, 115200000 samples identical, resident KiB every 10 min \(sizes)")
}

private func ready(_ id: String, seconds: Double) async throws -> Detail {
    let end = Date().addingTimeInterval(300)
    struct Meta: Decodable { let item: Recording; let audio: String }
    repeat {
        let m: Meta = try await library.call("detail", ["id": id])
        try check(m.item.status != "failed", m.item.error)
        if m.item.status == "ready" {
            let path = URL(filePath: m.audio)
            let source = path.deletingLastPathComponent().appending(path: "source.wav")
            if !FileManager.default.fileExists(atPath: source.path) {
                let asset = AVURLAsset(url: path)
                let length = try await asset.load(.duration).seconds
                try check(try await asset.load(.isPlayable), "not playable")
                try check(m.item.audioOnly == true && path.lastPathComponent == "audio.m4a", "expected audio only")
                try check(abs(seconds - length) < 1 && abs(m.item.duration - length) < 0.1, "duration \(length), expected \(seconds)")
                pass("AAC \(length)s playable, mix removed, transcription skipped")
                return try await library.call("detail", ["id": id])
            }
        }
        try await Task.sleep(for: .milliseconds(150))
    } while Date() < end
    throw Library.Failure(message: "timed out processing \(id)")
}

private func media() async throws {
    let folder = URL.documentsDirectory
    func path(_ name: String) -> String { folder.appending(path: name).path }
    func invoke(_ name: String, _ args: [String: Any]) async throws -> any Encodable & Sendable {
        let raw = try JSONSerialization.data(withJSONObject: ["args": args])
        return try await MediaHost.handle("media." + name, raw) { _ in }
    }
    let desktop = try JSONDecoder().decode([Double].self, from: Data(contentsOf: folder.appending(path: "desktop.json")))
    let src = path("tone.wav")
    let probe = try await invoke("probe", ["path": src]) as! Info
    try check(probe.audio && probe.seconds == desktop[0] && probe.created == desktop[1], "probe mismatch")
    let wave: [String: Any] = ["source": src, "target": path("ios.wav"), "rate": 16000, "from": 0.25, "seconds": 1.5]
    _ = try await invoke("wav", wave)
    try check(FileManager.default.contentsEqual(atPath: path("desktop.wav"), andPath: path("ios.wav")), "WAV difference")
    let aac: [String: Any] = ["sources": [src], "target": path("ios.m4a"), "kbps": 64]
    _ = try await invoke("m4a", aac)
    let info = try await invoke("probe", ["path": path("ios.m4a")]) as! Info
    try check(info.audio && abs(info.seconds - desktop[2]) < 0.01, "AAC mismatch")
    for (method, args) in [("wav", wave), ("m4a", aac)] {
        var bad = args
        bad["target"] = path("absent/bad." + method)
        do { _ = try await invoke(method, bad); throw Library.Failure(message: "no write error") }
        catch let e as Library.Failure { try check(e.message == "write", e.message) }
    }
    let cancelled = Task {
        withUnsafeCurrentTask { $0?.cancel() }
        _ = try await MediaHost.handle("media.wav", Data()) { _ in }
    }
    do { try await cancelled.value; throw Library.Failure(message: "ignored cancel") } catch is CancellationError {}
    pass("desktop probe, WAV bytes, AAC duration \(info.seconds), cancellation, write failures")
}

private func cancelDuringWrite(_ src: String) async throws {
    for method in ["wav", "m4a"] {
        let path = URL.temporaryDirectory.appending(path: "cancelled." + method).path
        let args: [String: Any] = method == "wav"
            ? ["source": src, "target": path, "rate": 16000, "from": 0, "seconds": 0]
            : ["sources": [src], "target": path, "kbps": 64]
        let data = try JSONSerialization.data(withJSONObject: ["args": args])
        let job = Task { _ = try await MediaHost.handle("media." + method, data) { _ in } }
        let deadline = Date().addingTimeInterval(10)
        while !FileManager.default.fileExists(atPath: path) && Date() < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        let writing = FileManager.default.fileExists(atPath: path)
        job.cancel()
        do { try await job.value; throw Library.Failure(message: "ignored cancellation: " + method) }
        catch is CancellationError {}
        try check(writing && !FileManager.default.fileExists(atPath: path), "cancelled output: " + method)
    }
    pass("cancelled WAV and AAC mid-write, no partial files")
}

private func convert() throws {
    let path = URL.temporaryDirectory.appending(path: "converter.pcm").path
    let track = try PCMTrack.create(path)
    let format = AVAudioFormat(standardFormatWithSampleRate: 48000, channels: 2)!
    let converter = try PCMConverter(format: format, track: track)
    let input = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 1920)!
    input.frameLength = 1920
    for j in 0..<1920 {
        for channel in 0..<2 { input.floatChannelData![channel][j] = Float(sin(Double(j) * 0.05)) * 0.5 }
    }
    for _ in 0..<250 { converter.consume(input) }
    converter.consume(nil)
    track.close()
    try check(abs(track.status.frames - 160000) < 32 && track.status.error == nil, "resampling count \(track.status.frames)")
    pass("48k stereo -> PCM16 mono \(track.status.frames) frames")
}

@MainActor private func killWhileRecording() async throws {
    struct Service: Encodable {
        var provider = "custom", url = "https://one.invalid/v1", model = "demo"
        var key: String, consent: String?
    }
    struct Args: Encodable { var value = "llm"; var llm: Service }
    struct Notice: Decodable { let scope: String }
    struct Saved: Decodable { struct Service: Decodable { let saved: Bool }; let llm: Service }
    var args = Args(llm: Service(key: "synthetic-test-" + UUID().uuidString, consent: nil))
    let notice: Notice = try await library.call("modelNotice", args)
    args.llm.consent = notice.scope
    let saved: Saved = try await library.call("llmSave", args)
    let stored = try await Keychain.load()
    try check(saved.llm.saved && stored.values.contains(args.llm.key), "not saved")
    let input = Synthetic(), recorder = Recorder(input: input, feedback: Feedback())
    await recorder.start()
    input.send(8)
    try check(input.track?.status.frames == 128000, "did not start")
    pass("Keychain saved, SIGKILL at 128000 frames")
    kill(getpid(), SIGKILL)
}

@MainActor private func controls(_ player: Playback) async throws {
    let session = AudioSession.shared, shared = AVAudioSession.sharedInstance()
    await player.play()
    try check(player.playing && session.playbackActive && shared.category == .playback && shared.mode == .spokenAudio, "playback session")
    let center = NotificationCenter.default
    center.post(name: AVAudioSession.routeChangeNotification, object: shared,
                userInfo: [AVAudioSessionRouteChangeReasonKey: AVAudioSession.RouteChangeReason.oldDeviceUnavailable.rawValue])
    try await Task.sleep(for: .milliseconds(150))
    try check(!player.playing && !session.playbackActive, "unplug did not release")
    await player.play()
    center.post(name: AVAudioSession.interruptionNotification, object: shared,
                userInfo: [AVAudioSessionInterruptionTypeKey: AVAudioSession.InterruptionType.began.rawValue])
    try await Task.sleep(for: .milliseconds(150))
    try check(!player.playing && !session.playbackActive, "interruption did not release")
    let input = Synthetic(), alerts = Alerts()
    let feedback = SystemRecordingFeedback(alerts: alerts, activitiesEnabled: { false })
    let recorder = Recorder(input: input, feedback: feedback, capacity: { input.available })
    input.allowed = false
    await recorder.start()
    try check(recorder.denied && recorder.failure != nil && !session.capturing, "denial")
    input.allowed = true
    input.available = 0
    await recorder.start()
    try check(!recorder.denied && recorder.failure != nil && !session.capturing, "low space before start")
    try check(alerts.prompts == 0, "asked for notifications before first successful recording")
    input.available = 500_000_000
    await player.play()
    await recorder.start()
    try check(recorder.active && !player.playing && !session.playbackActive, "still playing")
    try check(alerts.prompts == 1, "did not ask for notifications")
    input.send(2)
    recorder.pause()
    await player.play()
    input.send(1)
    try check(!player.playing && recorder.seconds == 2, "manual pause")
    recorder.interrupted()
    await recorder.interruptionEnded(resume: true)
    await recorder.foreground()
    recorder.routeChanged()
    try await Task.sleep(for: .milliseconds(300))
    try check(recorder.state == .paused && input.starts == 1 && alerts.warnings == 0, "manual pause resumed")
    await recorder.resume()
    input.send(1)
    let expected = ["on", "off", "on"]
    try check(input.session.history == expected, "out-of-order session")
    for _ in 0..<12 { recorder.routeChanged() }
    try await Task.sleep(for: .milliseconds(300))
    try check(input.starts == 2, "activation restarted a healthy engine")
    input.needsRebuild = true
    for _ in 0..<12 {
        recorder.routeChanged()
        recorder.configurationChanged(ObjectIdentifier(input))
    }
    try await Task.sleep(for: .milliseconds(300))
    try check(input.starts == 3 && input.session.history == expected, "route deactivated session or restarted repeatedly")
    recorder.interrupted()
    input.send(1)
    input.needsRebuild = true
    recorder.routeChanged()
    recorder.configurationChanged(ObjectIdentifier(input))
    try await Task.sleep(for: .milliseconds(300))
    try check(input.starts == 3 && recorder.state == .interrupted && alerts.warnings == 1, "route during interruption")
    input.session.failNext(2)
    await recorder.interruptionEnded(resume: true)
    try check(recorder.state == .interrupted && recorder.failure != nil, "first rejection")
    recorder.routeChanged()
    try await Task.sleep(for: .milliseconds(300))
    try check(input.session.history == expected + ["on", "on"] && recorder.state == .interrupted && alerts.warnings == 1, "second rejection")
    center.post(name: UIApplication.didBecomeActiveNotification, object: UIApplication.shared)
    try await Task.sleep(for: .milliseconds(300))
    try check(recorder.seconds == 3 && input.starts == 4 && recorder.failure == nil && recorder.state == .recording, "foreground recovery")
    center.post(name: AVAudioSession.mediaServicesWereResetNotification, object: shared)
    try await Task.sleep(for: .milliseconds(350))
    try check(input.starts == 5 && input.session.history == expected + ["on", "on", "on", "on"], "reset")
    input.broken = true
    input.needsRebuild = true
    recorder.routeChanged()
    try await Task.sleep(for: .milliseconds(300))
    try check(recorder.state == .interrupted && recorder.failure != nil, "failed engine restart")
    input.broken = false
    await recorder.resume()
    try check(alerts.warnings == 3 && alerts.clears >= 3 && input.starts == 6 && input.session.history.count == 7, "resume without session churn")
    input.send(1)
    input.available = 0
    try await Task.sleep(for: .seconds(1))
    try check(recorder.state == .idle && recorder.failure == tr("存储空间不足，录音已停止") && recorder.seconds == 4, "automatic stop")
    let before: Shelf = try await library.call("open", [String: String]())
    guard let saved = before.records.first(where: { abs($0.duration - 4) < 0.2 }) else { throw Library.Failure(message: "missing low-space recording") }
    let detail = try await ready(saved.id, seconds: 4)
    let gaps = detail.interruptions ?? []
    try check(gaps.count == 3 && gaps.allSatisfy { $0.frame == 48000 && ($0.resumed ?? 0) >= $0.interrupted }, "saved interruption log")
    pass("manual pause, 12 route + engine notifications, two rejections then foreground recovery, alerts and three persisted gaps")
    let bad = Recorder(input: input, feedback: Feedback(), create: { path in
        FileManager.default.createFile(atPath: path, contents: nil)
        return PCMTrack(file: try FileHandle(forReadingFrom: URL(filePath: path)))
    })
    await bad.start()
    input.send(1)
    try await Task.sleep(for: .seconds(1))
    try check(bad.state == .idle && bad.failure == tr("无法写入音频，请检查磁盘空间"), "write error")
    pass("playback category, activation/release, mutual exclusion, denial, capture and alerts with activities disabled, pause, interruption, route, reset, failed resume, storage, write error")
}

@MainActor private func stopInterrupted() async throws {
    let input = Synthetic(), feedback = Feedback()
    let recorder = Recorder(input: input, feedback: feedback)
    await recorder.start()
    let session = feedback.session
    input.send(1)
    _ = try await RecordingIntent("expired", "stop").perform()
    try check(recorder.state == .recording, "accepted an expired activity")
    _ = try await RecordingIntent(session, "pause").perform()
    try check(recorder.state == .paused && feedback.status?.time == "00:01", "pause intent")
    _ = try await RecordingIntent(session, "resume").perform()
    input.send(2)
    recorder.interrupted()
    await recorder.interruptionEnded(resume: false)
    try check(feedback.status?.phase == .interrupted && feedback.status?.time == "00:03", "interrupted snapshot")
    let gate = DispatchSemaphore(value: 0)
    input.session.holdActivation(gate)
    let resume = Task { await recorder.foreground() }
    for _ in 0..<100 where input.session.history.count < 4 { try await Task.sleep(for: .milliseconds(10)) }
    try check(input.session.history.count == 4, "activation didn't start")
    _ = try await RecordingIntent(session, "stop").perform()
    recorder.interrupted() // late notification while the old activation is still queued
    gate.signal()
    await resume.value
    await recorder.foreground()
    try await Task.sleep(for: .milliseconds(150))
    try check(recorder.state == .idle && feedback.status == nil && input.starts == 2 && input.session.history == ["on", "off", "on", "on", "off"], "stop raced activation")
    let shelf: Shelf = try await library.call("open", [String: String]())
    guard let saved = shelf.records.first(where: { abs($0.duration - 3) < 0.2 }) else { throw Library.Failure(message: "missing interrupted recording") }
    let detail = try await ready(saved.id, seconds: 3)
    try check(detail.interruptions?.count == 1 && detail.interruptions?.first?.resumed == nil, "missing open gap")
    pass("activity intents, stale session rejected, stop while reactivating, no restart, open gap")
}

@MainActor private func expiredFinish() async throws {
    let input = Synthetic()
    let recorder = Recorder(input: input, feedback: Feedback(), lease: {
        let lease = FinishLease()
        precondition(lease.active)
        lease.expire()
        precondition(!lease.active)
        return lease
    })
    await recorder.start()
    input.send(5)
    recorder.interrupted()
    let gate = DispatchSemaphore(value: 0)
    input.session.failNext(1)
    input.session.holdActivation(gate)
    let first = Task { await recorder.interruptionEnded(resume: true) }
    for _ in 0..<100 where input.session.history.count < 2 { try await Task.sleep(for: .milliseconds(10)) }
    try check(input.session.history.count == 2, "missing slow activation")
    await recorder.foreground()
    gate.signal()
    await first.value
    try check(recorder.state == .recording && input.starts == 2 && input.session.history.count == 3, "lost foreground during pending activation")
    recorder.interrupted()
    let done = await recorder.stop()
    try check(done == nil && recorder.failure != nil && recorder.state == .idle, "expiry ignored")
    let shelf: Shelf = try await library.call("open", [String: String]())
    try check(shelf.pending.count == 1, "expiry lost live directory")
    let id: String = try await library.call("finish", ["value": shelf.pending[0]])
    let detail = try await ready(id, seconds: 5)
    try check(detail.interruptions?.first?.frame == 80000, "expiry lost final gap")
    pass("foreground during pending rejection, background assertion expired, live directory and gap recovered")
}

@MainActor private func testUnreadableKeychain(_ keys: [String: String]) async throws {
    let query: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: Bundle.main.bundleIdentifier!,
                                  kSecAttrAccount: "library", kSecAttrSynchronizable: false]
    var match = query
    match[kSecReturnAttributes] = true
    var result: CFTypeRef?
    let status = SecItemCopyMatching(match as CFDictionary, &result)
    let attrs = result as? [CFString: Any]
    try check(status == errSecSuccess && attrs?[kSecAttrAccessible] as? String == kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly as String,
              "keychain accessibility")
    let invalid = [kSecValueData: Data([0xff])] as CFDictionary
    try check(SecItemUpdate(query as CFDictionary, invalid) == errSecSuccess, "cannot set damaged fixture")
    let unopened = LibraryStore()
    await unopened.open(home)
    try check(!unopened.opened && unopened.failure != nil, "opened with unreadable keychain")
    try Keychain.save(keys)
    let restored = try await Keychain.load()
    try check(restored == keys, "update failed")
    pass("device-only accessibility, unreadable keychain blocks open, update succeeds")
}

@MainActor private func activityClock() throws {
    let now = Date(timeIntervalSince1970: 1000)
    var current = CaptureStatus(.recording, frames: 8000, now: now)
    let origin = now.addingTimeInterval(-0.5)
    try check(current.start == origin, "fractional frame time")
    var updates = 1
    for second in 1...7200 {
        let tick = CaptureStatus(.recording, frames: 8000 + second * 16000, now: now.addingTimeInterval(Double(second)))
        if let next = tick.following(current) {
            updates += 1
            current = next
        }
    }
    try check(updates == 121 && current.start == origin, "two-hour activity refresh budget")
    let later = now.addingTimeInterval(7260)
    let small = CaptureStatus(.recording, frames: 7259 * 16000 + 8000, now: later)
    try check(small.following(current)?.start == origin, "one-second jitter")
    let drift = CaptureStatus(.recording, frames: 7258 * 16000 + 8000, now: later)
    try check(drift.following(current)?.start == origin.addingTimeInterval(2), "drift correction")
    try check(!current.needsCheck(stale: false, now: current.sampledAt.addingTimeInterval(599)) &&
              current.needsCheck(stale: false, now: current.sampledAt.addingTimeInterval(600)), "stale deadline")
    try check(current.needsCheck(stale: true, now: current.sampledAt) && current.phase != .interrupted, "stale is unknown")
    for phase in [CaptureStatus.Phase.paused, .interrupted] {
        let frozen = CaptureStatus(phase, frames: 7200 * 16000, now: later)
        try check(frozen.following(current) == frozen && frozen.start == nil && frozen.time == "2:00:00", "timer did not freeze")
        try check(!frozen.needsCheck(stale: true) && frozen.following(frozen) == nil, "frozen activity updated")
        try check(drift.following(frozen)?.start == drift.start, "resume used an old anchor")
    }
    pass("two-hour Live Activity: 121 deliveries, drift, stale, frozen pause/interruption, resume")
}

@MainActor private final class IncompleteTranscript: LiveTranscriber {
    enum Behavior: CaseIterable { case stalled, mismatched, draft, failedAfterComplete, lateDraft }
    private let behavior: Behavior
    private var writer: AsyncThrowingStream<LiveUpdate, Error>.Continuation?
    init(_ behavior: Behavior) { self.behavior = behavior }
    func open(_ audio: URL, from frame: Int) -> AsyncThrowingStream<LiveUpdate, Error> {
        let (stream, writer) = AsyncThrowingStream<LiveUpdate, Error>.makeStream()
        self.writer = writer
        writer.yield(.confirmed(LiveTurn(index: 0, start: 0, end: 1, text: "Opening", speaker: 0, name: "嘉慧")))
        if behavior == .draft { writer.yield(.draft("not confirmed")) }
        return stream
    }
    func finish(at frame: Int) {
        if behavior == .stalled { return }
        writer?.yield(.complete(behavior == .mismatched ? frame - 1 : frame))
        if behavior == .failedAfterComplete { writer?.finish(throwing: CancellationError()); return }
        if behavior == .lateDraft { writer?.yield(.draft("stale")) }
        writer?.finish()
    }
    func cancel() { writer?.finish(); writer = nil }
}

@MainActor private func incompletePreview() async throws {
    for behavior in IncompleteTranscript.Behavior.allCases {
        let input = Synthetic()
        let recorder = Recorder(input: input, feedback: Feedback(), transcriber: IncompleteTranscript(behavior))
        await recorder.start()
        input.send(2)
        try await Task.sleep(for: .milliseconds(450))
        try check(recorder.level > 0 && recorder.level <= 1, "input level")
        let started = Date()
        guard let id = await recorder.stop() else { throw Library.Failure(message: recorder.failure ?? "save failed") }
        try check(Date().timeIntervalSince(started) < 4, "speech blocked audio save")
        let detail = try await ready(id, seconds: 2)
        try check(detail.lines.isEmpty && detail.preview?.count == 1 && detail.preview?.first?.text == "Opening", "bad preview promoted or lost")
        try check(detail.topics?.isEmpty == false, "missing local outline")
    }
    pass("unresponsive speech, wrong final frame, leftover draft, errors and updates after completion: audio and confirmed excerpts only")
}

@MainActor private func answerFormatting() throws {
    let first = Answer.Reference(rec_id: "one", title: "Sample", recorded_at: nil, text: nil, t: 12)
    let next = Answer.Reference(rec_id: "one", title: "Sample", recorded_at: nil, text: nil, t: 29)
    let answer = Answer(answer: "## Title\n- **Bold** `code` [[cite:a,b]] done\n1) [link](https://example.invalid) ![image](file:///tmp/ignored)", refs: ["a": first, "b": next])
    let blocks = AnswerText(answer, recording: nil) { _ in }.blocks
    try check(blocks.count == 3 && blocks[0].heading && String(blocks[0].body.characters) == "Title", "headings")
    try check(blocks[1].marker == "•" && blocks[2].marker == "1.", "lists")
    let text = String(blocks[1].body.characters)
    try check(!text.contains("*") && !text.contains("`") && text.hasSuffix("done"), "inline markup")
    try check(blocks[1].body.runs.filter { $0.font != nil && $0.link == nil }.count == 2, "bold and monospace")
    try check(blocks[1].links.count == 2 && text.components(separatedBy: "Sample").count == 2 && text.contains("00:12 00:29"), "consecutive references")
    try check(blocks[2].body.runs.allSatisfy { $0.link == nil } && blocks[2].links.isEmpty, "unexpected external link")
    let local = AnswerText(answer, recording: "selected") { _ in }.blocks[1]
    try check(local.links.values.allSatisfy { $0.id == "selected" }, "cross-recording link")
    let notes = Service(destinations: "notes.test · backup.test")
    let batch = ModelsView.Batch(values: ["one", "two"], value: "consent", host: "speech.test", notes: notes, plain: true)
    try check(["2", "speech.test", "notes.test", "backup.test", tr("连接未加密")].allSatisfy { batch.message.contains($0) }, "processing notice recipients")
    pass("markdown, internal evidence, inert remote links and images, audio and text recipients")
}

@MainActor private func offlineRecognition() async throws {
    let route = LocalRoute(source: .recognition, locale: "en-US", language: "English")
    let decode: OfflineHost.Decode = { samples, language in
        try check(language == "English" && samples.count <= 12 * 16000, "bad speech window")
        return "The library opens at nine."
    }
    let source = URL.documentsDirectory.appending(path: "sentence.wav")
    let file = try OfflineHost.file(source)
    let sentence = try OfflineHost.read(file, limit: Int(file.length))
    let samples = Array(repeating: sentence, count: 7).flatMap { $0 }
    let clip = URL.temporaryDirectory.appending(path: "speech.wav")
    do {
        let output = try AVAudioFile(forWriting: clip, settings: file.fileFormat.settings, commonFormat: .pcmFormatFloat32, interleaved: false)
        let buffer = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: AVAudioFrameCount(samples.count))!
        buffer.frameLength = buffer.frameCapacity
        samples.withUnsafeBufferPointer { buffer.floatChannelData![0].update(from: $0.baseAddress!, count: samples.count) }
        try output.write(from: buffer)
    }
    let result = try await OfflineHost.transcribe(url: clip, language: route.language, progress: { _ in }, decode: decode)
    try check(result.segments.count >= 2 && result.seconds == Double(samples.count) / 16000, "short offline result")
    var through = 0.0
    for phrase in result.segments {
        try check(through == phrase.start && phrase.end > phrase.start, "gap between windows")
        through = phrase.end
    }
    try check(through == result.seconds, "lost end of recording")
    let input = Synthetic(), reader = LiveReader(route, decode: decode)
    let recorder = Recorder(input: input, feedback: Feedback(), transcriber: reader)
    await recorder.start()
    let pcm = samples.map { Int16(clamping: Int($0 * 32768)) }
    if let track = input.track { pcm.withUnsafeBufferPointer(track.append) }
    else { throw Library.Failure(message: "no track") }
    try await Task.sleep(for: .milliseconds(600))
    guard let id = await recorder.stop() else { throw Library.Failure(message: "offline save") }
    let detail = try await ready(id, seconds: result.seconds)
    try check(detail.lines.isEmpty && detail.preview?.first?.start == 0 && detail.preview?.last?.end == result.seconds, "live segments or full pass")
    for pack in ModelPack.allCases {
        guard OfflineHost.storage.ready(pack) else { print("Audio SKIP uncached " + pack.id); continue }
        let request = try JSONSerialization.data(withJSONObject: ["args": ["path": clip.path, "engine": "coreml", "language": "English"]])
        let method = pack == .voice ? "speech.embed" : pack == .separation ? "speech.diarize" : "speech.transcribe"
        let result = try await OfflineHost.handle(method, request) { _ in }
        switch pack {
        case .voice:
            let vector = result as? [Double]
            try check(vector?.count == 256 && vector?.contains(where: { $0 != 0 }) == true, "empty Core ML vector")
        case .separation:
            struct Speakers: Decodable { let num_speakers: Int; let segments: [Span] }
            struct Span: Decodable { let start, end: Double }
            let turns = try JSONDecoder().decode(Speakers.self, from: JSONEncoder().encode(result))
            try check(turns.num_speakers > 0 && turns.segments.contains { $0.end > $0.start }, "no speaker timeline")
        case .recognition:
            let words = (result as? OfflineHost.Transcript)?.segments.map(\.text).joined(separator: " ") ?? ""
            try check(words.lowercased().contains("library"), "no library in result")
        }
        pass("Core ML " + pack.id + " on synthetic speech")
    }
    let real = try await makeDictation().status(locale: route.locale, prepare: false)
    if real == "ready" {
        let phrases = try await makeDictation().recognize(path: source.path, locale: route.locale) { _ in }
        try check(phrases.contains { $0.text.lowercased().contains("library") }, "system recognition returned no library")
        pass("installed system recognizer, synthetic sentence")
    } else { print("Audio SKIP Apple speech not installed: " + real) }
    let failed = Synthetic()
    let stalled = LiveReader(route) { _, _ in try await Task.sleep(for: .seconds(20)); return "late" }
    let finishing = Recorder(input: failed, feedback: Feedback(), transcriber: stalled)
    await finishing.start()
    failed.send(10)
    let start = Date()
    guard let saved = await finishing.stop() else { throw Library.Failure(message: "speech blocked saving") }
    try check(Date().timeIntervalSince(start) < 4, "slow model blocked recording")
    _ = try await ready(saved, seconds: 10)
    pass("synthetic speech, bounded windows, contiguous preview, full pass required, slow decoder never blocks save")
}

// Keep the ordinary recovery and timing tests independent of installed models.
// Reopen a fresh library with production routing only for the integration pass.
@MainActor private func offlineQueue() async throws {
    let fallback = LocalRoute.choose(locale: "", language: "auto", system: true, downloaded: false)
    try check(fallback?.usesSystemLanguage == true && LiveReader(fallback!).usesSystemLanguage, "system language notice")
    try check(LocalRoute.choose(locale: "", language: "auto", system: true, downloaded: true)?.source == .recognition, "automatic route")
    try check(LocalRoute.choose(locale: "ja-JP", language: "Japanese", system: true, downloaded: true)?.source == .system, "pinned route")
    try check(LocalRoute.choose(locale: "ja-JP", language: "Japanese", system: false, downloaded: true)?.source == .recognition, "missing locale")
    try check(LocalRoute.choose(locale: "", language: "auto", system: false, downloaded: false) == nil, "no local engine")
    try check(LocalRoute.choose(locale: "zh-CN", language: "auto", system: true, downloaded: true, tinySelected: true, tinyReady: true)?.source == .tiny, "tiny priority")
    try check(LocalRoute.choose(locale: "zh-CN", language: "auto", system: true, downloaded: true, tinySelected: true, tinyReady: false)?.source == .system, "tiny fallback to system without coreml")
    try check(LocalRoute.choose(locale: "zh-CN", language: "auto", system: false, downloaded: true, tinySelected: true, tinyReady: false) == nil, "tiny never silently loads coreml")
    pass("automatic detection, system-language fallback, explicit locale, tiny priority and missing engines")
    guard OfflineHost.storage.ready(.recognition) else {
        print("Audio SKIP uncached live and file recognition")
        return
    }
    let store = LibraryStore(offline: true)
    await store.open(URL.applicationSupportDirectory.appending(path: "Offline"))
    try check(store.opened, store.failure ?? "open offline library")
    try check(Locale.current.language.languageCode?.identifier == "zh", "expected Chinese system locale")
    try check(store.shelf?.config.tinyAvailable == true && store.shelf?.config.tinySelected == true && store.shelf?.config.tinyReady == false, "fresh library default tiny")
    // Switch explicitly to Core ML Qwen3-ASR 0.6B to verify standard offline route.
    try await store.configure("asrSave", ["asr": Service(provider: "custom")])
    try await store.configure("recordingLanguage", ["value": "auto"])
    guard let config = store.shelf?.config, let models = store.models else { throw Library.Failure(message: "offline config") }
    await models.load(config)
    guard let route = models.route, route.source == .recognition, route.language == "auto" else { throw Library.Failure(message: "no automatic route") }
    for name in ["Japanese", "English", "Chinese"] {
        try await automaticRecording(name, route: route)
    }
    await library.close()
}

@MainActor private func tinyASRIntegration(homeName: String = "TinyOffline", standaloneRSS: Bool = false) async throws {
    let packSource = URL.documentsDirectory.appending(path: "tiny-packs")
    let required = ["silero_vad.onnx.gz", "tinylid.bin.gz", "zh.tzf.gz", "en-ru-uk.tzf.gz", "ja.tzf.gz"]
    let fm = FileManager.default
    guard required.allSatisfy({ fm.fileExists(atPath: packSource.appending(path: $0).path) }) else {
        print("Audio SKIP uncached TinyASR packs")
        return
    }
    let tinyHome = URL.applicationSupportDirectory.appending(path: homeName)
    try? fm.removeItem(at: tinyHome)
    let store = LibraryStore(offline: true)
    await store.open(tinyHome)
    try check(store.opened, store.failure ?? "open tiny library")
    try check(store.shelf?.config.tinySelected == true && store.shelf?.config.tinyReady == false, "tiny fresh default")
    let modelsDir = tinyHome.appending(path: "models")
    try store.backup(true)
    try check(try modelsDir.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup == true, "tiny models not excluded from iCloud backup")
    try store.backup(false)

    let packDest = modelsDir.appending(path: "TinyASR/0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239")
    try fm.createDirectory(at: packDest, withIntermediateDirectories: true)
    func stagePack(_ name: String) throws {
        let dst = packDest.appending(path: name)
        if !fm.fileExists(atPath: dst.path) { try fm.copyItem(at: packSource.appending(path: name), to: dst) }
    }
    func fullMatch(_ name: String, _ text: String) -> Bool {
        let lower = text.lowercased()
        switch name {
        case "Japanese": return text.contains("図書館") && text.contains("開きます") && text.contains("本を読みます")
        case "Chinese": return (text.contains("图书馆") || text.contains("圖書館")) && (text.contains("开门") || text.contains("開門")) && (text.contains("看书") || text.contains("看書"))
        default: return lower.contains("open") && lower.contains("library") && lower.contains("opens")
        }
    }
    // 1. Install only zh pack -> Japanese clip must report missing Japanese pack, then retry succeeds after adding ja pack.
    for f in ["silero_vad.onnx.gz", "tinylid.bin.gz", "zh.tzf.gz"] { try stagePack(f) }
    let jaURL = URL.documentsDirectory.appending(path: "Japanese.wav")
    if !standaloneRSS && fm.fileExists(atPath: jaURL.path) {
        let id: String = try await library.call("addMedia", ["value": jaURL.path])
        let deadline = Date().addingTimeInterval(120)
        var failedDetail: Detail?
        repeat {
            let d: Detail = try await library.call("detail", ["id": id])
            if d.item.status == "failed" { failedDetail = d; break }
            if d.item.status == "ready" { throw Library.Failure(message: "Japanese succeeded without ja pack") }
            try await Task.sleep(for: .milliseconds(200))
        } while Date() < deadline
        guard let failed = failedDetail, failed.item.error.contains("日语") || failed.item.error.contains("Japanese") else {
            throw Library.Failure(message: "missing Japanese pack notice: \(failedDetail?.item.error ?? "timeout")")
        }
        try stagePack("ja.tzf.gz")
        let _: Bool = try await library.call("requeue", ["id": id, "value": "transcribe"])
        let retryEnd = Date().addingTimeInterval(180)
        repeat {
            let d: Detail = try await library.call("detail", ["id": id])
            try check(d.item.status != "failed", "ja retry failed: " + d.item.error)
            if d.item.status == "ready" {
                let text = d.lines.map(\.text).joined(separator: " ")
                try check(fullMatch("Japanese", text), "ja retry text: " + text)
                pass("TinyASR missing-pack error then retry succeeded: " + text)
                break
            }
            try await Task.sleep(for: .milliseconds(200))
        } while Date() < retryEnd
    }
    try stagePack("en-ru-uk.tzf.gz")
    try stagePack("ja.tzf.gz")
    try await store.configure("recordingLanguage", ["value": "auto"])
    guard let config = store.shelf?.config, let models = store.models else { throw Library.Failure(message: "tiny config") }
    await models.load(config)
    guard let route = models.route, route.source == .tiny else { throw Library.Failure(message: "no tiny route") }
    let memBefore = memory()
    var memPeak = memBefore
    for name in ["Chinese", "English", "Japanese"] {
        let wavName = name == "English" ? "sentence.wav" : name + ".wav"
        let wavURL = URL.documentsDirectory.appending(path: wavName)
        guard fm.fileExists(atPath: wavURL.path) else { continue }
        let file = try OfflineHost.file(wavURL)
        let pcm = try OfflineHost.read(file, limit: Int(file.length)).map { Int16(clamping: Int($0 * 32768)) }
        let silence = [Int16](repeating: 0, count: 16000)
        let input = Synthetic()
        let recorder = Recorder(input: input, feedback: Feedback(), transcriber: TinyLiveReader(route))
        await recorder.start()
        guard let track = input.track else { throw Library.Failure(message: "no synthetic input") }
        pcm.withUnsafeBufferPointer(track.append)
        silence.withUnsafeBufferPointer(track.append)
        let liveEnd = Date().addingTimeInterval(90)
        while recorder.preview?.turns.isEmpty == true, recorder.preview?.failed == false, Date() < liveEnd {
            memPeak = max(memPeak, memory())
            try await Task.sleep(for: .milliseconds(200))
        }
        guard let id = await recorder.stop() else { throw Library.Failure(message: "tiny save " + name) }
        let deadline = Date().addingTimeInterval(180)
        repeat {
            memPeak = max(memPeak, memory())
            let d: Detail = try await library.call("detail", ["id": id])
            try check(d.item.status != "failed", d.item.error)
            if d.item.status == "ready" {
                let liveText = d.preview?.map(\.text).joined(separator: " ") ?? ""
                let fileText = d.lines.map(\.text).joined(separator: " ")
                try check(fullMatch(name, liveText), "tiny live incomplete " + name + ": " + liveText)
                try check(fullMatch(name, fileText), "tiny file mismatch " + name + ": " + fileText)
                pass("TinyASR " + name + " live=[" + liveText + "] file=[" + fileText + "]")
                break
            }
            try await Task.sleep(for: .milliseconds(200))
        } while Date() < deadline
    }
    if !standaloneRSS {
        // 2. Stopping without trailing 450 ms silence must flush the remaining voiced clause.
        if fm.fileExists(atPath: jaURL.path) {
            let file = try OfflineHost.file(jaURL)
            let pcm = try OfflineHost.read(file, limit: Int(file.length)).map { Int16(clamping: Int($0 * 32768)) }
            let input = Synthetic()
            let recorder = Recorder(input: input, feedback: Feedback(), transcriber: TinyLiveReader(route))
            await recorder.start()
            guard let track = input.track else { throw Library.Failure(message: "no flush input") }
            pcm.withUnsafeBufferPointer(track.append)
            guard let id = await recorder.stop() else { throw Library.Failure(message: "tiny flush save") }
            let d: Detail = try await library.call("detail", ["id": id])
            let flushed = d.preview?.map(\.text).joined(separator: " ") ?? ""
            try check(fullMatch("Japanese", flushed), "tiny stop flush incomplete: " + flushed)
            pass("TinyASR stop-flush without trailing silence: [" + flushed + "]")
        }
        // 2b. Pausing without trailing silence flushes the buffered clause before stop.
        if fm.fileExists(atPath: jaURL.path) {
            let file = try OfflineHost.file(jaURL)
            let pcm = try OfflineHost.read(file, limit: Int(file.length)).map { Int16(clamping: Int($0 * 32768)) }
            let input = Synthetic()
            let recorder = Recorder(input: input, feedback: Feedback(), transcriber: TinyLiveReader(route))
            await recorder.start()
            guard let track = input.track else { throw Library.Failure(message: "no pause-flush input") }
            pcm.withUnsafeBufferPointer(track.append)
            recorder.pause()
            let pauseDeadline = Date().addingTimeInterval(30)
            var pausedText = ""
            while Date() < pauseDeadline {
                pausedText = recorder.preview?.turns.map(\.text).joined(separator: " ") ?? ""
                if fullMatch("Japanese", pausedText) { break }
                try check(recorder.preview?.failed == false, "tiny pause flush failed")
                try await Task.sleep(for: .milliseconds(100))
            }
            try check(fullMatch("Japanese", pausedText), "tiny pause flush incomplete: " + pausedText)
            _ = await recorder.stop()
            pass("TinyASR pause-flush without trailing silence: [" + pausedText + "]")
        }
        // 3. Interrupted multi-window transcription writes pending-tiny.json and resumes after reopen.
        let zhURL = URL.documentsDirectory.appending(path: "Chinese.wav")
        let enURL = URL.documentsDirectory.appending(path: "sentence.wav")
        if fm.fileExists(atPath: zhURL.path), fm.fileExists(atPath: enURL.path), fm.fileExists(atPath: jaURL.path) {
            let zh = try OfflineHost.read(try OfflineHost.file(zhURL), limit: 16000 * 30)
            let en = try OfflineHost.read(try OfflineHost.file(enURL), limit: 16000 * 30)
            let ja = try OfflineHost.read(try OfflineHost.file(jaURL), limit: 16000 * 30)
            let gap = [Float](repeating: 0, count: 16000)
            var multi: [Float] = []
            for _ in 0..<5 { multi += zh + gap } // ~30s -> window 1
            multi += en + gap + ja + gap         // ~11s -> window 2
            let longURL = URL.temporaryDirectory.appending(path: "tiny-multi-window.wav")
            try? fm.removeItem(at: longURL)
            do {
                let fmt = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 16000, channels: 1, interleaved: false)!
                let out = try AVAudioFile(forWriting: longURL, settings: [
                    AVFormatIDKey: kAudioFormatLinearPCM, AVSampleRateKey: 16000,
                    AVNumberOfChannelsKey: 1, AVLinearPCMBitDepthKey: 16,
                    AVLinearPCMIsFloatKey: false, AVLinearPCMIsBigEndianKey: false,
                ], commonFormat: .pcmFormatFloat32, interleaved: false)
                let buf = AVAudioPCMBuffer(pcmFormat: fmt, frameCapacity: AVAudioFrameCount(multi.count))!
                buf.frameLength = buf.frameCapacity
                multi.withUnsafeBufferPointer { buf.floatChannelData![0].update(from: $0.baseAddress!, count: multi.count) }
                try out.write(from: buf)
            }
            let longID: String = try await library.call("addMedia", ["value": longURL.path])
            let ckpt = tinyHome.appending(path: "recordings").appending(path: longID).appending(path: "pending-tiny.json")
            let waitCkpt = Date().addingTimeInterval(90)
            var sawCkpt = false
            while Date() < waitCkpt {
                if fm.fileExists(atPath: ckpt.path) {
                    sawCkpt = true
                    let _: Bool = try await library.call("memoryWarning", [String: String]())
                    break
                }
                let d: Detail = try await library.call("detail", ["id": longID])
                if d.item.status == "ready" || d.item.status == "failed" { break }
                try await Task.sleep(for: .milliseconds(50))
            }
            try check(sawCkpt, "pending-tiny.json was not written after window 1")
            await library.close()
            try check(fm.fileExists(atPath: ckpt.path), "pending-tiny.json missing before reopen")
            let reopened = LibraryStore(offline: true)
            await reopened.open(tinyHome)
            try check(reopened.opened, reopened.failure ?? "reopen tiny library")
            let _: Bool = try await library.call("kickQueue", [String: String]())
            let resumeDeadline = Date().addingTimeInterval(180)
            var resumedText = ""
            while Date() < resumeDeadline {
                let d: Detail = try await library.call("detail", ["id": longID])
                try check(d.item.status != "failed", "resumed transcribe failed: " + d.item.error)
                if d.item.status == "ready" {
                    resumedText = d.lines.map(\.text).joined(separator: " ")
                    break
                }
                try await Task.sleep(for: .milliseconds(200))
            }
            try check(!fm.fileExists(atPath: ckpt.path), "pending-tiny.json left behind after completion")
            try check(resumedText.contains("图书馆") && resumedText.lowercased().contains("library") && resumedText.contains("図書館"),
                      "resumed transcript incomplete: " + resumedText)
            pass("TinyASR interrupted multi-window checkpoint resumed after reopen")
        }
    }
    let _: Bool = try await library.call("memoryWarning", [String: String]())
    let memAfter = memory()
    let label = standaloneRSS ? "TinyASR standalone simulator RSS" : "TinyASR simulator RSS"
    pass("\(label) KiB before=\(memBefore) peak=\(memPeak) afterWarning=\(memAfter) (simulator only, not physical device)")
    await library.close()
}

@MainActor private func automaticRecording(_ name: String, route: LocalRoute) async throws {
    let file = try OfflineHost.file(URL.documentsDirectory.appending(path: name == "English" ? "sentence.wav" : name + ".wav"))
    func matches(_ text: String) -> Bool {
        switch name {
        case "Japanese": text.contains("図書館") && text.contains(where: { (0x3040...0x30ff).contains($0.unicodeScalars.first!.value) })
        case "Chinese": text.contains("图书馆") || text.contains("圖書館")
        default: text.lowercased().contains("library")
        }
    }
    let pcm = try OfflineHost.read(file, limit: Int(file.length)).map { Int16(clamping: Int($0 * 32768)) }
    let input = Synthetic()
    let recorder = Recorder(input: input, feedback: Feedback(), transcriber: LiveReader(route))
    await recorder.start()
    guard let track = input.track else { throw Library.Failure(message: "no synthetic input") }
    let repetitions = max(1, (16000 * 6 + pcm.count - 1) / pcm.count)
    for _ in 0..<repetitions { pcm.withUnsafeBufferPointer(track.append) }
    let timeout = Date().addingTimeInterval(180)
    while recorder.preview?.turns.isEmpty == true, recorder.preview?.failed == false, Date() < timeout {
        try await Task.sleep(for: .milliseconds(250))
    }
    let heard = recorder.preview?.turns.first?.text.lowercased() ?? ""
    guard let id = await recorder.stop() else { throw Library.Failure(message: "save local recording") }
    try check(matches(heard), "incorrect automatic live language: " + name)
    let deadline = Date().addingTimeInterval(300)
    repeat {
        let detail: Detail = try await library.call("detail", ["id": id])
        try check(detail.item.status != "failed", detail.item.error)
        if detail.item.status == "ready" {
            try check(matches(detail.lines.map(\.text).joined()), "incorrect automatic file language: " + name)
            try check(abs(detail.item.duration - Double(pcm.count * repetitions) / 16000) < 1, "truncated speech")
            try check(FileManager.default.fileExists(atPath: detail.audio), "missing saved audio")
            let fullText = detail.lines.map(\.text).joined(separator: " ")
            pass("Chinese system locale, live + queued automatic recognition: " + name + " live=[" + heard + "] file=[" + fullText + "]")
            return
        }
        try await Task.sleep(for: .milliseconds(250))
    } while Date() < deadline
    throw Library.Failure(message: "local queue timed out")
}

private func compatibility() async throws {
    let files = FileManager.default
    for rev in ["e231d2e", "0cc040d"] {
        let folder = URL.documentsDirectory.appending(path: "compat-" + rev)
        guard files.fileExists(atPath: folder.path) else { continue }
        try await library.open(.init(home: folder.path, temp: URL.temporaryDirectory.path, locale: "en"))
        let record: Detail = try await library.call("detail", ["id": "prior"])
        try check(record.item.title == "Legacy " + rev && record.lines.first?.text == "Blue paper boat", "old database")
        await library.close()
        pass("opened database from " + rev)
    }
    struct Preferences: Decodable { let language: String; let appearance: Int }
    let folder = URL.applicationSupportDirectory.appending(path: "Import")
    let options = Library.Options(home: folder.path, temp: URL.temporaryDirectory.path, locale: "zh-Hans")
    try await library.open(options)
    try files.copyItem(at: URL.documentsDirectory.appending(path: "incoming.actaviva"), to: folder.appending(path: "incoming.actaviva"))
    let prefs: Preferences = try await library.call("restoreLibrary", ["enabled": true])
    try check(prefs.appearance == 1 && prefs.language == "zh-Hans", "archive preferences")
    await library.close()
    try await library.open(options)
    let record: Detail = try await library.call("detail", ["id": "synthetic"])
    let missing: Detail = try await library.call("detail", ["id": "missing"])
    try check(record.lines.first?.text == "蓝色纸船" && record.item.folder == "样例" && record.insights.count == 1 && files.fileExists(atPath: record.audio), "restored recording")
    try check(missing.lines.first?.text == "保留这段文字" && missing.audio.isEmpty, "missing audio")
    await library.close()
    pass("restored and reopened frozen 0.9.0 archive with and without audio")
}

@MainActor private func run() async throws {
    if CommandLine.arguments.contains("-tiny-rss") {
        try await tinyASRIntegration(homeName: "TinyRSS", standaloneRSS: true)
        pass("TINY_RSS_DONE")
        return
    }
    let store = LibraryStore()
    await store.open(home)
    try check(store.opened, store.failure ?? "open failed")
    func excluded() throws -> Bool? { try URL(filePath: home.path).resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup }
    if CommandLine.arguments.contains("-kill") {
        try check(try excluded() == true && !store.cloudBackup, "backup not disabled by default")
        try store.backup(true)
        try check(try excluded() == false, "backup attribute unchanged")
        try await killWhileRecording(); return
    }
    try check(try excluded() == false && store.cloudBackup, "backup preference not restored")
    try store.backup(false)
    try check(try excluded() == true, "backup exclusion not restored")
    pass("iCloud Backup: default off, opt in, reopen, opt out")
    let keys = try await Keychain.load()
    try check(keys.values.contains { $0.hasPrefix("synthetic-test-") }, "key missing on reopen")
    let fixture: Shelf = try await library.call("open", [String: String]())
    try check(fixture.pending.isEmpty && fixture.records.count == 1, "recovery")
    let recovered = try await ready(fixture.records[0].id, seconds: 8)
    pass("Keychain reopened and pending capture recovered once")
    try convert()
    try await media()
    let url = URL.documentsDirectory.appending(path: "tone.wav")
    let first = try await MediaPicker.save(url, in: "", config: fixture.config)
    let duplicate = try await MediaPicker.save(url, in: "", config: fixture.config)
    try check(!first.known && duplicate.known && first.id == duplicate.id && FileManager.default.fileExists(atPath: url.path), "duplicate picker import")
    pass("picked WAV, duplicate skipped, original preserved")
    let player = Playback(volume: 0)
    await player.load(recovered.audio)
    try await controls(player)
    try activityClock()
    try answerFormatting()
    try await incompletePreview()
    try await offlineRecognition()
    try await stopInterrupted()
    try await expiredFinish()
    try await Task.sleep(for: .seconds(1))
    let revision = store.revision
    for i in 0..<2000 { store.changed(.init(name: "progress", id: "long", stage: "transcribe", value: Double(i) / 2000)) }
    try await Task.sleep(for: .milliseconds(500))
    try check(store.revision == revision && store.revisions["long"] == nil, "progress reload")
    for _ in 0..<100 { store.changed(.init(name: "recording", id: "other")) }
    try await Task.sleep(for: .milliseconds(500))
    try check(store.revision == revision + 1 && store.revisions["other"] == 1 && store.revisions["long"] == nil, "batch")
    pass("2000 progress events, 0 reloads, 100 other changes batched once")
    let input = Synthetic(), recorder = Recorder(input: input, feedback: Feedback())
    await recorder.start()
    let shelf: Shelf = try await library.call("open", [String: String]())
    guard let track = input.track, let path = shelf.pending.first else { throw Library.Failure(message: "capture failed") }
    try await twoHours(track: track, path: URL(filePath: path).appending(path: "mic.pcm"))
    guard let id = await recorder.stop() else { throw Library.Failure(message: recorder.failure ?? "finish") }
    try check(recorder.seconds == 7200, "sample clock")
    let long = try await ready(id, seconds: 7200)
    try await cancelDuringWrite(long.audio)
    await library.close()
    try await testUnreadableKeychain(keys)
    try await compatibility()
    try await offlineQueue()
    try await tinyASRIntegration()
    pass("DONE")
}

@main struct AudioApp: App {
    var body: some Scene {
        WindowGroup {
            Text("Audio").task {
                do { try await run() } catch { print("Audio FAIL \(error)"); fflush(stdout) }
                exit(0)
            }
        }
    }
}
