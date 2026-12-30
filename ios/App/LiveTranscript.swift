import Foundation
import Observation

struct LiveTurn: Codable, Identifiable, Sendable {
    var index: Int
    let start, end: Double
    let text: String
    var speaker: Int = -1
    var name = ""
    var id: Int { index }
    var displayName: String { !name.isEmpty ? name : speaker < 0 ? tr("未识别") : tr("说话人{0}", String(speaker + 1)) }
}

struct MapBranch: Codable, Sendable {
    struct Point: Codable, Sendable {
        let index: Int
        let start: Double
        let text: String
        let kind, label: String?
        let through: Int?
    }
    let title: String
    let points: [Point]
}

/// Sources read only committed PCM and run inference off the audio thread.
/// Finishing must confirm the last draft and acknowledge the final sample.
@MainActor protocol LiveTranscriber: AnyObject {
    var requiresFilePass: Bool { get }
    var usesSystemLanguage: Bool { get }
    func open(_ audio: URL, from frame: Int) -> AsyncThrowingStream<LiveUpdate, Error>
    func finish(at frame: Int)
    func cancel()
}

extension LiveTranscriber {
    var requiresFilePass: Bool { false }
    var usesSystemLanguage: Bool { false }
}

enum LiveUpdate: Sendable {
    case draft(String)
    case confirmed(LiveTurn)
    case notice(String)
    case complete(Int)
}

struct CompletedCapture: Encodable, Sendable {
    let value: String
    var turns: [LiveTurn] = []
    var enabled = false
}

@MainActor @Observable final class LiveTranscript {
    private struct Voice: Codable { let vector: [Double]?; let name: String; let count: Int }
    private struct Request: Encodable { let value: String; let turns: [LiveTurn]; let voices: [Voice] }
    private struct Reply: Decodable { let speaker: Int; let name: String; let voices: [Voice]?; let topics: [MapBranch] }
    private let source: any LiveTranscriber
    var usesSystemLanguage: Bool { source.usesSystemLanguage }
    private let directory: String
    private var voices: [Voice] = []
    private var reading: Task<Void, Never>?
    private var incomplete = false
    private var finalFrame: Int?
    private var finishing = false
    private(set) var turns: [LiveTurn] = []
    private(set) var topics: [MapBranch] = []
    private(set) var draft = ""
    private(set) var notice: String?
    private(set) var failed = false

    init(_ source: any LiveTranscriber, directory: String) {
        self.source = source
        self.directory = directory
        start(from: 0)
    }

    func start(from frame: Int) {
        guard !finishing, reading == nil || failed else { return }
        failed = false
        notice = nil
        let stream = source.open(URL(filePath: directory).appending(path: "mic.pcm"), from: frame)
        reading = Task { [weak self] in
            do {
                for try await update in stream {
                    guard let self, !Task.isCancelled else { return }
                    if finalFrame != nil { incomplete = true; break }
                    switch update {
                    case .draft(let text): draft = text
                    case .notice(let text):
                        if !text.isEmpty { notice = text }
                    case .confirmed(var line):
                        guard !line.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                              line.start >= (turns.last?.start ?? 0), line.end >= line.start else { incomplete = true; continue }
                        line.index = turns.count
                        draft = ""
                        turns.append(line)
                        let request = Request(value: directory, turns: turns, voices: voices)
                        let reply: Reply = try await Library.shared.call("liveTurn", request)
                        try Task.checkCancellation()
                        if line.speaker < 0 { line.speaker = reply.speaker; line.name = reply.name }
                        turns[line.index] = line
                        voices = reply.voices ?? []
                        topics = reply.topics
                    case .complete(let frame):
                        if finishing, draft.isEmpty { finalFrame = frame }
                        else { incomplete = true }
                    }
                }
            } catch {
                self?.incomplete = true
                if let failure = error as? Library.Failure, !failure.message.isEmpty {
                    self?.notice = failure.message
                }
            }
            guard let self, !Task.isCancelled else { return }
            if finalFrame == nil || incomplete { incomplete = true; failed = true; draft = ""; source.cancel() }
        }
    }

    func interrupted() { incomplete = true }

    func complete(_ frame: Int, clean: Bool) async -> CompletedCapture {
        finishing = true
        if !failed, let reading {
            source.finish(at: frame)
            // Do not let a stalled recognizer block saving the audio.
            let timer = Task {
                do { try await Task.sleep(for: .seconds(1)) } catch { return }
                reading.cancel()
            }
            await reading.value
            if reading.isCancelled { incomplete = true }
            timer.cancel()
        }
        source.cancel()
        reading = nil
        return CompletedCapture(value: directory, turns: turns, enabled: !source.requiresFilePass && clean && !incomplete && finalFrame == frame)
    }
}
