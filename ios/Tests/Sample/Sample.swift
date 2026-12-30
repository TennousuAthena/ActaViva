import ActivityKit
import SwiftUI

/// Simulator target only. The fixture is created by fixture_test.go, outside the bundle.
@main
struct SampleApp: App {
    @State private var recorder = Recorder(input: SampleInput(), feedback: SampleFeedback(),
                                            transcriber: CommandLine.arguments.contains("-preview") ? SampleTranscriber() : nil)
    @State private var store: LibraryStore = {
        let store = LibraryStore(offline: CommandLine.arguments.contains("-offline"))
        if CommandLine.arguments.contains("-system-language") { store.models?.systemAvailable = { _ in true } }
        if CommandLine.arguments.contains("-voice-engine") {
            store.embed = { _ in [1, 0, 0, 0, 0, 0, 0, 0] }
        }
        return store
    }()

    var body: some Scene {
        WindowGroup {
            let empty = CommandLine.arguments.contains("-empty")
            let actions = CommandLine.arguments.contains("-actions")
            let long = CommandLine.arguments.contains("-long")
            let chat = CommandLine.arguments.contains("-chat")
            let catalog = ["empty", "denied", "available", "relay"].first { CommandLine.arguments.contains("-catalog-" + $0) }
            let split = CommandLine.arguments.contains("-split")
            let recording = CommandLine.arguments.contains("-recording")
            let features = CommandLine.arguments.contains("-features")
            let voices = CommandLine.arguments.contains("-voices")
            let controls = CommandLine.arguments.contains("-controls")
            let folder = chat ? "Chat" : long ? "Long" : recording ? "Capture" : empty ? "Empty" : actions ? "Actions" : "Fixture"
            let fresh = CommandLine.arguments.contains("-guide") ? "Guide" : CommandLine.arguments.contains("-skip-guide") ? "Skip" : nil
            let separate = CommandLine.arguments.contains("-language-form") ? "LanguageForm" : catalog.map { "Catalog-" + $0 } ?? fresh
            let home = URL.applicationSupportDirectory.appending(path: separate ?? (features ? "Features" : voices ? "Voices" : controls ? "Controls" : folder))
            LibraryView(home: home, recorder: recorder, makePlayer: { Playback(volume: 0) }, store: store)
                .frame(width: split ? 430 : nil)
                .transformEnvironment(\.horizontalSizeClass) { if split { $0 = .compact } }
                .onChange(of: store.opened) {
                    guard store.opened else { return }
                    if empty || catalog != nil { store.guide = nil }
                    Task {
                        if (features || chat || catalog != nil) && store.shelf?.config.services.isEmpty == true {
                            do {
                                struct Notice: Decodable { let scope: String }
                                let text = try String(contentsOf: URL.documentsDirectory.appending(path: "port"), encoding: .utf8)
                                guard let port = UInt16(text) else { return }
                                var service = Service(provider: "custom", name: "Demo", url: "http://127.0.0.1:" + String(port) + "/v1", model: "test")
                                if let catalog {
                                    service.url = catalog == "relay" ? "http://127.0.0.1:3425/v1" : service.url + "/" + catalog
                                    service.key = "synthetic-test-catalog"
                                }
                                let notice: Notice = try await Library.shared.call("modelNotice", ["llm": service])
                                service.consent = notice.scope
                                try await store.configure("llmSave", ["llm": service])
                            } catch { store.failure = error.localizedDescription }
                        }
                        if recording {
                            await recorder.start()
                            if CommandLine.arguments.contains("-interrupted") { recorder.interrupted() }
                        }
                        if CommandLine.arguments.contains("-screenshot") {
                            // Allow the system's launch and tab accessory transitions to settle.
                            do {
                                try await Task.sleep(for: .seconds(1))
                                try Data().write(to: URL.temporaryDirectory.appending(path: "ready-" + String(getpid())))
                            } catch { print(error.localizedDescription) }
                        }
                    }
                }
                .task(id: store.opened) {
                    guard long, store.opened, let id = store.shelf?.records.first?.id else { return }
                    for tick in 1...100 {
                        do { try await Task.sleep(for: .milliseconds(300)) } catch { return }
                        store.changed(.init(name: "progress", id: id, stage: "transcribe", value: Double(tick) / 100))
                    }
                }
                .onAppear {
                    if UIAccessibility.isReduceTransparencyEnabled {
                        try? Data().write(to: URL.temporaryDirectory.appending(path: "reduced"))
                    }
                }
        }
    }
}

// A new activity with a staleDate already in the past never appears on
// iOS 27. Feed a real widget an eleven-minute-old sample and model the
// system's delayed stale signal. The production widget checks both.
@MainActor private final class SampleFeedback: RecordingFeedback {
    let system = SystemRecordingFeedback(alerts: nil)
    private var sampleID: String?

    func begin(_ session: String, _ status: CaptureStatus) {
        guard CommandLine.arguments.contains("-stale") else { return system.begin(session, status) }
        let old = CaptureStatus(.recording, frames: status.seconds * 16000, now: .now.addingTimeInterval(-660))
        sampleID = try? Activity.request(attributes: RecordingActivity(session: session),
                                       content: .init(state: old, staleDate: nil), pushType: nil).id
    }
    func update(_ status: CaptureStatus) { system.update(status) }
    func end() {
        system.end()
        if let sampleID {
            Task.detached {
                await Activity<RecordingActivity>.activities.first { $0.id == sampleID }?.end(nil, dismissalPolicy: .immediate)
            }
        }
        sampleID = nil
    }
}

@MainActor private final class SampleInput: AudioInput {
    let driver = SessionDriver(activate: {}, deactivate: {})
    func authorize() async -> Bool { true }
    private var feed: Task<Void, Never>?
    func start(_ track: PCMTrack) throws {
        let tone = (0..<16000).map { Int16(1200 * sin(Double($0) * 0.3)) }
        if track.status.frames == 0 { for _ in 0..<92 { tone.withUnsafeBufferPointer(track.append) } }
        feed = Task {
            while !Task.isCancelled {
                do { try await Task.sleep(for: .seconds(1)) } catch { return }
                tone.withUnsafeBufferPointer(track.append)
            }
        }
    }
    func stop() { feed?.cancel() }
}

// Only the sample target has a speech source. Its timestamps refer to the
// committed synthetic PCM, including after a failed first stream.
@MainActor private final class SampleTranscriber: LiveTranscriber {
    var usesSystemLanguage: Bool { CommandLine.arguments.contains("-system-language") }
    private var writer: AsyncThrowingStream<LiveUpdate, Error>.Continuation?
    private let draft = "我来整理反馈，明天发给大家。"
    private var start = 80.0
    func open(_ audio: URL, from frame: Int) -> AsyncThrowingStream<LiveUpdate, Error> {
        let (stream, writer) = AsyncThrowingStream<LiveUpdate, Error>.makeStream()
        self.writer = writer
        guard !CommandLine.arguments.contains("-silent-preview") else { return stream }
        let entries = [(0, "今天讨论一下官网上线。"), (1, "我们决定下周五发布新首页。"),
                       (1, "周四留一天，大家一起检查链接和文案。"), (0, "我来核对移动端的排版。"),
                       (1, "接下来说说用户反馈。"), (0, "哪些建议需要优先处理？")]
        if frame == 0 {
            for (i, entry) in entries.enumerated() {
                let time = Double(i * 13)
                writer.yield(.confirmed(LiveTurn(index: i, start: time, end: time + 9, text: entry.1,
                                                 speaker: entry.0, name: entry.0 == 0 ? "嘉慧" : "浩然")))
            }
            if CommandLine.arguments.contains("-speech-error") {
                writer.finish(throwing: Library.Failure(message: "synthetic interruption"))
                return stream
            }
        } else { start = Double(frame) / 16000 }
        writer.yield(.draft(draft))
        return stream
    }
    func finish(at frame: Int) {
        if !CommandLine.arguments.contains("-silent-preview") {
            writer?.yield(.confirmed(LiveTurn(index: 6, start: start, end: Double(frame) / 16000, text: draft, speaker: 1, name: "浩然")))
        }
        writer?.yield(.complete(frame))
        writer?.finish()
    }
    func cancel() { writer?.finish(); writer = nil }
}
