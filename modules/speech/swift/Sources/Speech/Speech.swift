// The macOS implementation of package speech (speech.go): speech-swift
// (github.com/soniqo/speech-swift, Apache-2.0) in the app's process, called
// as the speech CLI's commands call it (Sources/AudioCLILib):
//
//   - Diarize as DiarizeCommand.swift with --engine community1 --json: the
//     Community-1 pipeline on the Neural Engine, its result as the JSON the
//     command prints (with the speaker_embeddings of this Mac's build);
//   - Embed as EmbedSpeakerCommand.swift with --engine coreml, redimnet2 or
//     camplusplus (CAM++ is copied in CamPlusPlus.swift, out of the library's
//     text-to-speech part);
//   - Transcribe as StreamingASR.swift, which TranscribeCommand.swift uses
//     with --stream and the library's docs advise for audio over 15 s: Silero
//     voice activity cuts the audio at pauses into pieces of at most 10 s,
//     which Qwen3-ASR transcribes one by one. Unlike StreamingASR it reports
//     progress, stops when canceled, starts each run with fresh voice
//     activity state, transcribes a piece from a quarter second before the
//     voice activity says it starts, keeps a piece's time where a 10-second
//     cut put it, and keeps speech still pending at the end.
//
// Audio is read as the CLI reads it, AudioFileLoader at 16 kHz.

import AudioCommon
import CoreML
import Foundation
import MLX
import Qwen3ASR
import SpeechVAD

func makeEngine() throws -> any Engine {
    _ = Shaders.found
    return SpeechEngine()
}

/// MLX's Metal shaders, mlx-swift_Cmlx.bundle. MLX looks for them beside
/// its library and in the folders of the bundles loaded, which in the app
/// is its Contents/Resources. Under go test and go run MyGo keeps them in a
/// Resources folder beside the library's instead, where MLX would stop the
/// process failing to find them: that folder is made a bundle, so it looks
/// there too.
enum Shaders {
    static let name = "mlx-swift_Cmlx.bundle"
    nonisolated(unsafe) private static var kept: Bundle?

    static let found: Bool = {
        let fm = FileManager.default
        if let main = Bundle.main.resourceURL, fm.fileExists(atPath: main.appendingPathComponent(name).path) {
            return true
        }
        var info = Dl_info()
        guard dladdr(#dsohandle, &info) != 0, let file = info.dli_fname else { return false }
        let library = URL(fileURLWithPath: String(cString: file)).resolvingSymlinksInPath()
        let dir = library.deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Resources", isDirectory: true)
        guard fm.fileExists(atPath: dir.appendingPathComponent(name).path) else {
            note("no \(name) beside \(library.path): MLX may not find its shaders")
            return false
        }
        kept = Bundle(path: dir.path)
        return kept != nil
    }()
}

final class SpeechEngine: Engine, @unchecked Sendable {
    private let downloads = Downloads()
    private let diarizer = Lane<LocalCommunity1DiarizationPipeline>()
    private let weSpeaker = Lane<WeSpeakerModel>()
    private let reDimNet2 = Lane<ReDimNet2SpeakerModel>()
    private let camPlusPlus = Lane<CamPlusPlusSpeaker>()
    private let recognizer = Lane<Recognizer>()

    /// How long the transcription model stays loaded, unused.
    static let idleSeconds: TimeInterval = 120
    static let rate = 16000

    // MARK: Diarize

    func diarize(path: String, speakers: Int, progress: @escaping @Sendable (Progress) throws -> Void) async throws -> Data {
        let reporter = Reporter(progress)
        let audio = try read(path)
        let k = Catalog.community1
        try await downloads.ensure(k, progress: reporter)
        // Signal that any model download is complete (or unnecessary when
        // cached locally) before acquiring the model lane or compiling Core ML.
        try reporter.report(Progress(stage: .loading, model: k.id, fraction: 0, seconds: 0), force: true)
        let result = try await diarizer.with(k.id, load: { try await self.loadCommunity1(reporter) }) { pipeline -> DiarizationResult in
            let bounds = LocalCommunity1SpeakerBounds(exact: speakers > 0 ? speakers : nil, minimum: 1, maximum: nil)
            var stopped: Error?
            let started = Date()
            var embedStarted: Date?
            var clusterStarted: Date?
            let result = try pipeline.diarize(audio: audio, sampleRate: Self.rate, speakerBounds: bounds) { fraction, stage in
                if embedStarted == nil, stage.hasPrefix("Community-1 embeddings") {
                    embedStarted = Date()
                } else if clusterStarted == nil, stage.hasPrefix("Community-1 VBx") {
                    clusterStarted = Date()
                }
                if Task.isCancelled { return false }
                do {
                    try reporter.report(Progress(stage: .running, model: "", fraction: Double(fraction), seconds: 0))
                } catch {
                    stopped = error
                    return false
                }
                return true
            }
            if let stopped { throw stopped }
            try Task.checkCancellation()
            let ended = Date()
            let total = ended.timeIntervalSince(started)
            let segSec = (embedStarted ?? clusterStarted ?? ended).timeIntervalSince(started)
            let embedSec = embedStarted.map { (clusterStarted ?? ended).timeIntervalSince($0) } ?? 0
            let clusterSec = clusterStarted.map { ended.timeIntervalSince($0) } ?? 0
            note(String(format: "diarized %.1f s of audio in %.2f s (seg %.2f s, embed %.2f s, cluster %.2f s): %d speakers",
                        Double(audio.count) / Double(Self.rate), total, segSec, embedSec, clusterSec, result.numSpeakers))
            return result
        }
        try reporter.report(Progress(stage: .running, model: "", fraction: 1, seconds: 0), force: true)
        return try Self.json(result)
    }

    /// The JSON of DiarizeCommand.printDiarizeJSON, keys sorted.
    static func json(_ result: DiarizationResult) throws -> Data {
        var items = [[String: Any]]()
        for seg in result.segments {
            items.append([
                "start": Double(String(format: "%.3f", seg.startTime))!,
                "end": Double(String(format: "%.3f", seg.endTime))!,
                "duration": Double(String(format: "%.3f", seg.duration))!,
                "speaker": seg.speakerId,
            ])
        }
        var output: [String: Any] = [
            "segments": items,
            "num_speakers": result.numSpeakers,
        ]
        if !result.speakerEmbeddings.isEmpty {
            output["speaker_embeddings"] = result.speakerEmbeddings.map { $0.map { Double($0) } }
        }
        var data = try JSONSerialization.data(withJSONObject: output, options: [.prettyPrinted, .sortedKeys])
        data.append(0x0A)
        return data
    }

    // MARK: Embed

    func embed(path: String, embedder: Embedder) async throws -> [Float] {
        let audio = try read(path)
        let k = Catalog.embedder(embedder)
        let least = embedder == .reDimNet2 ? ReDimNet2SpeakerModel.minimumSampleCount : CamPlusPlusSpeaker.minimumSamples
        guard audio.count >= least else { throw SpeechError.tooShort }
        try await downloads.ensure(k, progress: nil)
        let started = Date()
        let v: [Float]
        switch embedder {
        case .weSpeaker:
            v = try await weSpeaker.with(k.id, load: loadWeSpeaker) { $0.embed(audio: audio, sampleRate: Self.rate) }
        case .reDimNet2:
            v = try await reDimNet2.with(k.id, load: loadReDimNet2) { try $0.embed(audio: audio, sampleRate: Self.rate) }
        case .camPlusPlus:
            v = try await camPlusPlus.with(k.id, load: loadCamPlusPlus) { try $0.embed(audio: audio, sampleRate: Self.rate) }
        }
        // WeSpeaker gives zeros where its model fails.
        guard !v.isEmpty, v.allSatisfy(\.isFinite), v.contains(where: { $0 != 0 }) else {
            note("\(k.id) gave no embedding")
            throw SpeechError.model
        }
        note(String(format: "embedded %.1f s with %@ in %.3f s", Double(audio.count) / Double(Self.rate),
                    embedder.rawValue, Date().timeIntervalSince(started)))
        return v
    }

    // MARK: Transcribe

    func transcribe(path: String, opts: Options, progress: @escaping @Sendable (Progress) throws -> Void) async throws -> Transcript {
        let reporter = Reporter(progress)
        guard let id = Catalog.recognizer(opts.model) else { throw SpeechError.unknownModel }
        let language = Self.language(opts.language)
        let context = opts.context.trimmingCharacters(in: .whitespacesAndNewlines)
        let audio = try read(path)
        let k = Catalog.known(id)
        try await downloads.ensure(Catalog.silero, progress: reporter)
        try await downloads.ensure(k, progress: reporter)
        let segments = try await recognizer.with(id, load: { try await self.loadRecognizer(k, reporter) },
                                                 unload: { $0.unload() }) { r in
            let started = Date()
            // MLX's errors are thrown here rather than ending the process,
            // after the piece they happened in.
            let segments = try MLX.withError { errors in
                try r.transcribe(audio, language: language, context: context.isEmpty ? nil : context,
                                 reporter: reporter, errors: errors)
            }
            note(String(format: "transcribed %.1f s of audio in %.2f s with %@: %d segments",
                        Double(audio.count) / Double(Self.rate), Date().timeIntervalSince(started), id, segments.count))
            return segments
        }
        idleUnload()
        return Transcript(segments: segments, language: language ?? "", model: id,
                          seconds: Double(audio.count) / Double(Self.rate))
    }

    // A live session owns its Silero state. Only decoding uses the shared
    // Qwen model's lane, so pauses never block imports or a finished recording.
    func openPreview(opts: Options) async throws -> any Preview {
        guard let id = Catalog.recognizer(opts.model) else { throw SpeechError.unknownModel }
        let k = Catalog.known(id)
        guard Catalog.present(k), Catalog.present(Catalog.silero) else { throw SpeechError.download }
        let vad = try await MLX.withError {
            try await SileroVADModel.fromPretrained(modelId: SileroVADModel.defaultModelId, offlineMode: true)
        }
        return LiveRecognizer(vad: vad) { [self] audio in
            try await recognizer.with(id, load: { try await self.loadRecognizer(k, nil) },
                                      unload: { $0.unload() }) { r in
                try Task.checkCancellation()
                let options = Qwen3DecodingOptions(
                    maxTokens: Recognizer.maxTokens(Double(audio.count) / Double(Self.rate)),
                    language: Self.language(opts.language), context: opts.context.isEmpty ? nil : opts.context)
                return try MLX.withError { errors in
                    let text = try r.asr.transcribeCheckingCancellation(audio: audio, sampleRate: Self.rate, options: options)
                    try errors.check()
                    return text.trimmingCharacters(in: .whitespacesAndNewlines)
                }
            }
        } onClose: { [self] in idleUnload() }
    }

    /// Unloads the transcription model once it was idle for idleSeconds.
    private func idleUnload() {
        Task.detached { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(Self.idleSeconds * 1_000_000_000))
            guard let self else { return }
            if await self.recognizer.dropIfIdle(Self.idleSeconds, { $0.unload() }) {
                note("unloaded the transcription model, unused for \(Int(Self.idleSeconds)) s")
            }
        }
    }

    /// The language as Qwen3-ASR names it in its prompt ("language
    /// Chinese"), nil to have it tell.
    static func language(_ s: String) -> String? {
        let t = s.trimmingCharacters(in: .whitespaces)
        let lower = t.lowercased()
        if t.isEmpty || lower == "auto" { return nil }
        if let name = languageNames.first(where: { $0.lowercased() == lower }) { return name }
        let code = String(lower.split(whereSeparator: { $0 == "-" || $0 == "_" }).first ?? Substring(lower))
        return languageCodes[code] ?? t
    }

    /// Qwen3-ASR's languages (its config.json's support_languages).
    static let languageNames = [
        "Chinese", "English", "Cantonese", "Arabic", "German", "French", "Spanish", "Portuguese", "Indonesian",
        "Italian", "Korean", "Russian", "Thai", "Vietnamese", "Japanese", "Turkish", "Hindi", "Malay", "Dutch",
        "Swedish", "Danish", "Finnish", "Polish", "Czech", "Filipino", "Persian", "Greek", "Romanian", "Hungarian",
        "Macedonian",
    ]
    static let languageCodes = [
        "zh": "Chinese", "cmn": "Chinese", "en": "English", "yue": "Cantonese", "ar": "Arabic", "de": "German",
        "fr": "French", "es": "Spanish", "pt": "Portuguese", "id": "Indonesian", "it": "Italian", "ko": "Korean",
        "ru": "Russian", "th": "Thai", "vi": "Vietnamese", "ja": "Japanese", "tr": "Turkish", "hi": "Hindi",
        "ms": "Malay", "nl": "Dutch", "sv": "Swedish", "da": "Danish", "fi": "Finnish", "pl": "Polish", "cs": "Czech",
        "fil": "Filipino", "tl": "Filipino", "fa": "Persian", "el": "Greek", "ro": "Romanian", "hu": "Hungarian",
        "mk": "Macedonian",
    ]

    // MARK: Models

    func models() -> [Model] { Catalog.all.map(Catalog.model) }

    func download(model: String) async throws {
        guard let k = Catalog.named(model) else { throw SpeechError.unknownModel }
        if k.use == .recognition { try await downloads.ensure(Catalog.silero, progress: nil) }
        try await downloads.ensure(k, progress: nil)
    }

    func load(model: String) async throws {
        guard let k = Catalog.named(model) else { throw SpeechError.unknownModel }
        if k.use == .recognition { try await downloads.ensure(Catalog.silero, progress: nil) }
        try await downloads.ensure(k, progress: nil)
        switch k.use {
        case .diarization:
            try await diarizer.with(k.id, load: { try await self.loadCommunity1(nil) }) { _ in }
        case .embedding:
            switch Embedder(rawValue: k.name) {
            case .weSpeaker?: try await weSpeaker.with(k.id, load: loadWeSpeaker) { _ in }
            case .reDimNet2?: try await reDimNet2.with(k.id, load: loadReDimNet2) { _ in }
            case .camPlusPlus?: try await camPlusPlus.with(k.id, load: loadCamPlusPlus) { _ in }
            case nil: throw SpeechError.unknownModel
            }
        case .activity:
            break  // it loads with a transcription model
        case .recognition:
            try await recognizer.with(k.id, load: { try await self.loadRecognizer(k, nil) }, unload: { $0.unload() }) { _ in }
            idleUnload()
        }
    }

    func setHub(hub: Hub) { downloads.use(hub: hub) }

    func onDownload(f: @escaping @Sendable (Downloading) -> Void) -> any Closer { downloads.subscribe(f) }

    func onLog(f: @escaping @Sendable (String) -> Void) -> any Closer { Log.shared.subscribe(f) }

    // MARK: Loading, as the CLI loads them, from disk

    private func loadCommunity1(_ reporter: Reporter?) async throws -> LocalCommunity1DiarizationPipeline {
        try await loading(Catalog.community1, reporter) {
            try await LocalCommunity1DiarizationPipeline.fromPretrained(offlineMode: true, computeUnits: .cpuAndNeuralEngine)
        }
    }

    private func loadWeSpeaker() async throws -> WeSpeakerModel {
        try await loading(Catalog.weSpeaker, nil) { try await WeSpeakerModel.fromPretrained(engine: .coreml, offlineMode: true) }
    }

    private func loadReDimNet2() async throws -> ReDimNet2SpeakerModel {
        try await loading(Catalog.reDimNet2, nil) { try await ReDimNet2SpeakerModel.fromPretrained(offlineMode: true) }
    }

    private func loadCamPlusPlus() async throws -> CamPlusPlusSpeaker {
        try await loading(Catalog.camPlusPlus, nil) { try await CamPlusPlusSpeaker.fromPretrained(offlineMode: true) }
    }

    /// StreamingASR.fromPretrained: the model, then Silero's MLX one.
    private func loadRecognizer(_ k: Known, _ reporter: Reporter?) async throws -> Recognizer {
        try await loading(k, reporter) {
            // MLX's errors are thrown here rather than ending the process.
            try await MLX.withError {
                let asr = try await Qwen3ASRModel.fromPretrained(modelId: k.id, offlineMode: true)
                let vad = try await SileroVADModel.fromPretrained(modelId: SileroVADModel.defaultModelId, offlineMode: true)
                return Recognizer(asr: asr, vad: vad)
            }
        }
    }

    /// The samples of an audio file, mono at 16 kHz, as the CLI loads them.
    private func read(_ path: String) throws -> [Float] {
        do {
            return try AudioFileLoader.load(url: URL(fileURLWithPath: path), targetSampleRate: Self.rate)
        } catch {
            note("can't read \(URL(fileURLWithPath: path).lastPathComponent): \(error.localizedDescription)")
            throw SpeechError.unreadable
        }
    }

    /// Loads a model that is on disk, telling progress and the log.
    private func loading<M>(_ k: Known, _ reporter: Reporter?, _ body: () async throws -> M) async throws -> M {
        try reporter?.report(Progress(stage: .loading, model: k.id, fraction: 0, seconds: 0), force: true)
        let started = Date()
        let m: M
        do {
            m = try await body()
        } catch {
            if error is CancellationError || Task.isCancelled { throw CancellationError() }
            note("loading \(k.id) failed: \((error as? LocalizedError)?.errorDescription ?? "\(error)")")
            throw SpeechError.model
        }
        note(String(format: "loaded %@ in %.2f s", k.id, Date().timeIntervalSince(started)))
        try reporter?.report(Progress(stage: .loading, model: k.id, fraction: 1, seconds: 0), force: true)
        return m
    }
}

// MARK: - Transcription

/// Qwen3-ASR with the voice activity model that cuts its audio.
final class Recognizer {
    let asr: Qwen3ASRModel
    let vad: SileroVADModel

    /// StreamingASRConfig's default: a piece of speech is cut at 10 s.
    static let maxSegmentSeconds: Float = 10
    /// Silero tells speech has started a little after it has: each piece is
    /// transcribed from up to a quarter second before (never into the piece
    /// before it), so that its first syllable isn't cut. On the test's
    /// meeting this took the characters misheard from 7.0% to 4.4% (0.6B
    /// 4-bit) and from 6.1% to 3.1% (0.6B 8-bit).
    static let preRollSeconds = 0.25

    init(asr: Qwen3ASRModel, vad: SileroVADModel) {
        self.asr = asr
        self.vad = vad
    }

    func unload() {
        asr.unload()
        MLX.Memory.clearCache()
    }

    /// At most as many tokens as a piece can need, so that a model looping
    /// on noise stops soon: as the app's earlier transcriber bounded them,
    /// and never more than the library's 448.
    static func maxTokens(_ seconds: Double) -> Int {
        max(160, min(448, Int(seconds * 7.5) + 60))
    }

    /// StreamingASR.transcribeStream's loop, without partial results.
    func transcribe(_ samples: [Float], language: String?, context: String?, reporter: Reporter,
                    errors: ErrorBox) throws -> [Segment] {
        let rate = SpeechEngine.rate
        let total = samples.count
        let processor = StreamingVADProcessor(model: vad, config: .sileroDefault)
        processor.reset()
        var out: [Segment] = []
        var start: Int?
        let preRoll = Int(Self.preRollSeconds * Double(rate))
        var lastEnd = 0

        // A piece of speech, transcribed from a little before it starts.
        func piece(_ a: Int, _ b: Int) throws {
            guard a < b else { return }
            let lo = max(lastEnd, a - preRoll, 0)
            lastEnd = b
            let options = Qwen3DecodingOptions(
                maxTokens: Self.maxTokens(Double(b - lo) / Double(rate)), language: language, context: context)
            let text = try asr.transcribeCheckingCancellation(
                audio: Array(samples[lo..<b]), sampleRate: rate, options: options)
            try errors.check()
            let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty {
                out.append(Segment(start: Double(a) / Double(rate), end: Double(b) / Double(rate), text: trimmed))
            }
        }

        func sample(_ seconds: Float) -> Int { min(Int(seconds * Float(rate)), total) }

        let chunk = SileroVADModel.chunkSize
        var offset = 0
        while offset < total {
            try Task.checkCancellation()
            let end = min(offset + chunk, total)
            for event in processor.process(samples: Array(samples[offset..<end])) {
                switch event {
                case .speechStarted(let time):
                    start = sample(time)
                case .speechEnded(let segment):
                    if let s = start {
                        try piece(s, sample(segment.endTime))
                        start = nil
                    }
                }
            }
            // Cut speech that goes on past the longest piece.
            if let s = start, processor.currentTime - Float(s) / Float(rate) >= Self.maxSegmentSeconds {
                let e = sample(processor.currentTime)
                try piece(s, e)
                start = e
            }
            offset = end
            try reporter.report(Progress(stage: .running, model: "", fraction: Double(offset) / Double(total),
                                         seconds: Double(offset) / Double(rate)))
        }
        for event in processor.flush() {
            switch event {
            case .speechStarted(let time):
                if start == nil { start = sample(time) }
            case .speechEnded(let segment):
                if let s = start {
                    try piece(s, sample(segment.endTime))
                    start = nil
                }
            }
        }
        try reporter.report(Progress(stage: .running, model: "", fraction: 1, seconds: Double(total) / Double(rate)),
                            force: true)
        return out
    }
}
