// The models the engine uses, where the speech CLI keeps them, and their
// downloads.

import AudioCommon
import Foundation
import SpeechVAD

/// A model of the catalog: what speech-swift's `fromPretrained` of it
/// downloads, and what has to be on disk for it to load offline.
struct Known: Sendable {
    let id: String
    let name: String
    let use: Use
    /// About the bytes of the downloaded model.
    let size: Int64
    /// The files `fromPretrained` asks `downloadWeights` for besides the
    /// weights it finds itself, as it asks.
    let files: [String]
    /// What a complete download has, relative to its directory.
    let required: [String]
    /// It has safetensors weights, complete when every shard is there.
    let weights: Bool
}

enum Catalog {
    static let community1 = Known(
        id: Community1DiarizationPipeline.defaultModelId, name: "community1", use: .diarization,
        size: 33_699_183,
        files: ["segmentation.mlmodelc/**", "embedding.mlmodelc/**", "plda.safetensors", "config.json"],
        required: ["config.json", "plda.safetensors"] + compiled("segmentation") + compiled("embedding"),
        weights: false)
    static let weSpeaker = Known(
        id: WeSpeakerModel.defaultCoreMLModelId, name: Embedder.weSpeaker.rawValue, use: .embedding,
        size: 13_339_594,
        files: ["wespeaker.mlmodelc/**", "config.json"],
        required: ["config.json"] + compiled("wespeaker"),
        weights: false)
    static let reDimNet2 = Known(
        id: ReDimNet2SpeakerModel.defaultModelId, name: Embedder.reDimNet2.rawValue, use: .embedding,
        size: 30_031_014,
        files: ["ReDimNet2B6.mlmodelc/**", "config.json"],
        required: [],  // ReDimNet2SpeakerModel.isCached says
        weights: false)
    static let camPlusPlus = Known(
        id: CamPlusPlusSpeaker.defaultModelId, name: Embedder.camPlusPlus.rawValue, use: .embedding,
        size: 14_691_101,
        files: ["CamPlusPlus.mlmodelc/**"],
        required: compiled("CamPlusPlus"),
        weights: false)
    static let silero = Known(
        id: SileroVADModel.defaultModelId, name: "silero", use: .activity,
        size: 1_238_036,
        files: [],
        required: ["config.json"],
        weights: true)

    // The 0.6B ones as downloaded, the 1.7B ones as speech-swift's
    // docs/models/asr-model.md has them (in GiB).
    static let small = asr("aufklarer/Qwen3-ASR-0.6B-MLX-4bit", "0.6B", 712_777_119)
    static let small8 = asr("aufklarer/Qwen3-ASR-0.6B-MLX-8bit", "0.6B-8bit", 1_010_769_601)
    static let large = asr("aufklarer/Qwen3-ASR-1.7B-MLX-8bit", "1.7B", 2_459_000_000)
    static let large4 = asr("aufklarer/Qwen3-ASR-1.7B-MLX-4bit", "1.7B-4bit", 2_223_000_000)

    static let all = [community1, weSpeaker, reDimNet2, camPlusPlus, silero, small, small8, large, large4]

    /// A Qwen3-ASR model, as `Qwen3ASRModel.fromPretrained` downloads it.
    /// Its tokenizer reads merges.txt beside vocab.json to write the prompt
    /// (the language, the context), so that is needed too where the
    /// repository has one, as speech-swift's do.
    static func asr(_ id: String, _ name: String, _ size: Int64, merges: Bool = true) -> Known {
        Known(id: id, name: name, use: .recognition, size: size,
              files: ["vocab.json", "merges.txt", "tokenizer_config.json"],
              required: ["config.json", "vocab.json", "tokenizer_config.json"] + (merges ? ["merges.txt"] : []),
              weights: true)
    }

    /// The files of a compiled Core ML model.
    static func compiled(_ name: String) -> [String] {
        ["model.mil", "coremldata.bin", "weights/weight.bin"].map { "\(name).mlmodelc/\($0)" }
    }

    static func embedder(_ e: Embedder) -> Known {
        switch e {
        case .weSpeaker: return weSpeaker
        case .reDimNet2: return reDimNet2
        case .camPlusPlus: return camPlusPlus
        }
    }

    /// The Qwen3-ASR repository of an alias, as the CLI's --model, or of a
    /// repository; nil for neither.
    static func recognizer(_ model: String) -> String? {
        let m = model.trimmingCharacters(in: .whitespaces)
        switch m.lowercased() {
        case "", "0.6b", "small": return small.id
        case "0.6b-8bit", "small-8bit": return small8.id
        case "1.7b", "large": return large.id
        case "1.7b-4bit", "large-4bit": return large4.id
        default:
            let parts = m.split(separator: "/", omittingEmptySubsequences: false)
            guard parts.count == 2, parts.allSatisfy({ !$0.isEmpty && !$0.hasPrefix(".") }) else { return nil }
            return m
        }
    }

    /// The model Download and Load name: by its ID or name, or a
    /// transcription alias.
    static func named(_ model: String) -> Known? {
        let m = model.trimmingCharacters(in: .whitespaces)
        guard !m.isEmpty else { return nil }
        if let k = all.first(where: { $0.id == m || $0.name.lowercased() == m.lowercased() }) { return k }
        if !m.contains("/"), let id = recognizer(m), let k = all.first(where: { $0.id == id }) { return k }
        return nil
    }

    /// A model of the catalog, or another Qwen3-ASR repository.
    static func known(_ id: String) -> Known {
        all.first { $0.id == id } ?? asr(id, "", 0, merges: false)
    }

    // MARK: Where

    /// The root of the cache, as HuggingFaceDownloader resolves it.
    static var base: URL {
        let env = ProcessInfo.processInfo.environment
        for key in ["QWEN3_CACHE_DIR", "QWEN3_ASR_CACHE_DIR"] {
            if let v = env[key], !v.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                return URL(fileURLWithPath: v, isDirectory: true).appendingPathComponent("qwen3-speech", isDirectory: true)
            }
        }
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first!
        return caches.appendingPathComponent("qwen3-speech", isDirectory: true)
    }

    /// A model's directory, as HuggingFaceDownloader.getCacheDirectory has
    /// it (the flat one of older caches when that has weights), without
    /// making it.
    static func dir(_ id: String) -> URL {
        let legacy = base.appendingPathComponent(HuggingFaceDownloader.sanitizedCacheKey(for: id), isDirectory: true)
        if HuggingFaceDownloader.weightsExist(in: legacy) { return legacy }
        var url = base.appendingPathComponent("models", isDirectory: true)
        for part in id.split(separator: "/") { url.appendPathComponent(String(part), isDirectory: true) }
        return url
    }

    /// Where the files of a model go: ReDimNet2's default export has a
    /// folder of its revision.
    static func filesDir(_ k: Known, root: URL) -> URL {
        k.id == reDimNet2.id ? ReDimNet2SpeakerModel.modelCacheDirectory(in: root, modelId: k.id) : root
    }

    // MARK: What is there

    static func present(_ k: Known) -> Bool {
        let root = dir(k.id)
        if k.id == reDimNet2.id { return ReDimNet2SpeakerModel.isCached(at: root, modelId: k.id) }
        let fm = FileManager.default
        for file in k.required where !fm.fileExists(atPath: root.appendingPathComponent(file).path) {
            return false
        }
        if k.weights && !HuggingFaceDownloader.weightsExist(in: root) { return false }
        return true
    }

    static func bytes(_ url: URL) -> Int64 {
        guard let e = FileManager.default.enumerator(
            at: url, includingPropertiesForKeys: [.isRegularFileKey, .totalFileAllocatedSizeKey, .fileSizeKey]) else { return 0 }
        var total: Int64 = 0
        for case let f as URL in e {
            guard let v = try? f.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey]), v.isRegularFile == true else { continue }
            total += Int64(v.fileSize ?? 0)
        }
        return total
    }

    static func model(_ k: Known) -> Model {
        let root = dir(k.id)
        return Model(id: k.id, name: k.name, use: k.use, present: present(k), bytes: bytes(root), size: k.size, dir: root.path)
    }
}

// MARK: - Downloads

/// Fetches models, telling those subscribed how it goes.
final class Downloads: @unchecked Sendable {
    private let lock = NSLock()
    private var subscribers: [UInt64: @Sendable (Downloading) -> Void] = [:]
    private var next: UInt64 = 0
    /// One download of a model at a time.
    private var gates: [String: Gate] = [:]
    private var hub = Hub.hubAuto

    func subscribe(_ f: @escaping @Sendable (Downloading) -> Void) -> any Closer {
        let id: UInt64 = lock.withLock {
            next += 1
            subscribers[next] = f
            return next
        }
        return NativeCloser { [weak self] in self?.lock.withLock { _ = self?.subscribers.removeValue(forKey: id) } }
    }

    private func send(_ d: Downloading) {
        let fs = lock.withLock { Array(subscribers.values) }
        for f in fs { f(d) }
    }

    private func gate(_ id: String) -> Gate {
        lock.withLock {
            if let g = gates[id] { return g }
            let g = Gate()
            gates[id] = g
            return g
        }
    }

    // MARK: Where from

    func use(hub: Hub) { lock.withLock { self.hub = hub } }

    /// Where to download from, in the order to try. speech-swift takes the
    /// address from HF_ENDPOINT, for the whole process; one the user set is
    /// Hugging Face's here.
    private func sources(_ k: Known) async -> [String] {
        _ = Self.origin // read before a download sets HF_ENDPOINT
        switch lock.withLock({ hub }) {
        case .hubHuggingFace: return [Self.origin]
        case .hubMirror: return [Self.mirror]
        case .hubAuto:
            if await Self.answers(Self.origin, k) { return [Self.origin, Self.mirror] }
            note("\(Self.origin) can't be reached: downloading from \(Self.mirror)")
            return [Self.mirror, Self.origin]
        }
    }

    static let mirror = "https://hf-mirror.com"
    static let origin: String = HuggingFaceDownloader.resolvedEndpoint() ?? "https://huggingface.co"

    /// Points speech-swift's downloader, set by the environment, at a hub.
    private static func set(_ hub: String) {
        setenv("HF_ENDPOINT", hub, 1)
        // The user's Hugging Face token, if there is one, is not the
        // mirror's to have; the models are public.
        if hub == mirror {
            unsetenv("HF_TOKEN")
            unsetenv("HUGGING_FACE_HUB_TOKEN")
        }
        // It tells of progress as a piece of a file is in, 16 coming at
        // once. By default they are 8 MB, which on a slow line are in
        // together, minutes apart.
        setenv("HF_DOWNLOAD_RANGE_CHUNK", "\(1 << 20)", 0)
    }

    /// Whether a hub answers for a model, within a few seconds.
    private static func answers(_ hub: String, _ k: Known) async -> Bool {
        guard let url = URL(string: "\(hub)/\(k.id)/resolve/main/config.json") else { return false }
        var r = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 6)
        r.httpMethod = "HEAD"
        guard let (_, response) = try? await URLSession.shared.data(for: r) else { return false }
        return ((response as? HTTPURLResponse)?.statusCode ?? 0) < 500
    }

    /// Makes sure a model is complete on disk, downloading what it lacks
    /// the way its `fromPretrained` does. Returns whether it downloaded.
    @discardableResult
    func ensure(_ k: Known, progress: Reporter?) async throws -> Bool {
        if Catalog.present(k) { return false }
        let g = gate(k.id)
        try await g.enter()
        defer { g.leave() }
        if Catalog.present(k) { return false }

        note("downloading \(k.id)")
        let started = Date()
        send(Downloading(model: k.id, fraction: 0, done: false, error: ""))
        try progress?.report(Progress(stage: .fetching, model: k.id, fraction: 0, seconds: 0), force: true)
        let stop = StopBox()
        do {
            let root = try HuggingFaceDownloader.getCacheDirectory(for: k.id)
            let dir = Catalog.filesDir(k, root: root)
            let shown = Throttle()
            let sources = await sources(k)
            let work = Task { [weak self] in
                for (i, source) in sources.enumerated() {
                    Self.set(source)
                    do {
                        try await HuggingFaceDownloader.downloadWeights(
                            modelId: k.id, to: dir, additionalFiles: k.files,
                            progressHandler: { fraction in
                                // Ranges of a file download at once, each telling.
                                guard shown.next(fraction) else { return }
                                self?.send(Downloading(model: k.id, fraction: fraction, done: false, error: ""))
                                do {
                                    try progress?.report(Progress(stage: .fetching, model: k.id, fraction: fraction, seconds: 0))
                                } catch {
                                    stop.fail(error)
                                }
                            })
                        return
                    } catch {
                        // The last one's failure is the download's; a stop is no failure.
                        if i == sources.count - 1 || Task.isCancelled || error is CancellationError || stop.error != nil { throw error }
                        note("downloading \(k.id) from \(source) failed (\(error)): trying \(sources[i + 1])")
                    }
                }
            }
            stop.attach(work)
            try await withTaskCancellationHandler { try await work.value } onCancel: { work.cancel() }
            if let e = stop.error { throw e }
        } catch {
            if let e = stop.error {
                send(Downloading(model: k.id, fraction: 0, done: false, error: "stopped"))
                throw e
            }
            if error is CancellationError || Task.isCancelled {
                send(Downloading(model: k.id, fraction: 0, done: false, error: "canceled"))
                throw CancellationError()
            }
            let message = (error as? LocalizedError)?.errorDescription ?? "\(error)"
            send(Downloading(model: k.id, fraction: 0, done: false, error: message))
            note("downloading \(k.id) failed: \(message)")
            throw SpeechError.download
        }
        guard Catalog.present(k) else {
            let message = "the download of \(k.id) is incomplete"
            send(Downloading(model: k.id, fraction: 0, done: false, error: message))
            note(message)
            throw SpeechError.download
        }
        send(Downloading(model: k.id, fraction: 1, done: true, error: ""))
        try progress?.report(Progress(stage: .fetching, model: k.id, fraction: 1, seconds: 0), force: true)
        note(String(format: "downloaded %@ (%.0f MB) in %.1f s", k.id,
                    Double(Catalog.bytes(Catalog.dir(k.id))) / 1e6, Date().timeIntervalSince(started)))
        return true
    }
}

/// Lets a fraction through once it moved on by half a percent, or is done.
final class Throttle: @unchecked Sendable {
    private let lock = NSLock()
    private var last = -1.0

    func next(_ fraction: Double) -> Bool {
        lock.withLock {
            guard fraction - last >= 0.005 || (fraction >= 1 && last < 1) else { return false }
            last = fraction
            return true
        }
    }
}

/// What stopped a download from its progress function, and the download.
final class StopBox: @unchecked Sendable {
    private let lock = NSLock()
    private var stopped: Error?
    private var task: Task<Void, Error>?

    var error: Error? { lock.withLock { stopped } }

    func attach(_ t: Task<Void, Error>) {
        let cancel: Bool = lock.withLock {
            task = t
            return stopped != nil
        }
        if cancel { t.cancel() }
    }

    func fail(_ e: Error) {
        let t: Task<Void, Error>? = lock.withLock {
            if stopped == nil { stopped = e }
            return task
        }
        t?.cancel()
    }
}

// MARK: - Progress

/// A progress function of Go's: nil there, it is never called again;
/// failing, it stops the call with its error.
final class Reporter: @unchecked Sendable {
    private let f: @Sendable (Progress) throws -> Void
    private let lock = NSLock()
    private var absent = false
    private var last = Date.distantPast
    private var lastStage: Stage?

    init(_ f: @escaping @Sendable (Progress) throws -> Void) { self.f = f }

    /// Reports p, at most a few times a second unless forced or the stage
    /// changed.
    func report(_ p: Progress, force: Bool = false) throws {
        let go: Bool = lock.withLock {
            if absent { return false }
            let now = Date()
            if !force && p.stage == lastStage && now.timeIntervalSince(last) < 0.2 { return false }
            last = now
            lastStage = p.stage
            return true
        }
        guard go else { return }
        do {
            try f(p)
        } catch NativeError.closed {
            lock.withLock { absent = true }
        }
    }
}

// MARK: - Serial use

/// An async mutex: those entering wait in turn, and leave canceled when
/// their task is.
final class Gate: @unchecked Sendable {
    private let lock = NSLock()
    private var held = false
    private var waiting: [(id: UInt64, c: CheckedContinuation<Void, Error>)] = []
    private var next: UInt64 = 0

    func enter() async throws {
        let id: UInt64 = lock.withLock {
            next += 1
            return next
        }
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
                let now: Bool? = lock.withLock {
                    if Task.isCancelled { return nil }
                    if !held {
                        held = true
                        return true
                    }
                    waiting.append((id, c))
                    return false
                }
                switch now {
                case nil: c.resume(throwing: CancellationError())
                case true?: c.resume()
                case false?: break
                }
            }
        } onCancel: {
            let c: CheckedContinuation<Void, Error>? = lock.withLock {
                guard let i = waiting.firstIndex(where: { $0.id == id }) else { return nil }
                return waiting.remove(at: i).c
            }
            c?.resume(throwing: CancellationError())
        }
    }

    func leave() {
        let c: CheckedContinuation<Void, Error>? = lock.withLock {
            if waiting.isEmpty {
                held = false
                return nil
            }
            return waiting.removeFirst().c
        }
        c?.resume()
    }
}

/// A model loaded on first use and kept, which one call uses at a time.
final class Lane<M>: @unchecked Sendable {
    private let gate = Gate()
    private var model: M?
    private var key = ""
    private var lastUse = Date.distantPast

    /// Runs body with the model of key, loading that first when it isn't
    /// the one loaded (and unloading the one that is).
    func with<R>(_ key: String, load: () async throws -> M, unload: ((M) -> Void)? = nil,
                 _ body: (M) throws -> R) async throws -> R {
        try await gate.enter()
        defer {
            lastUse = Date()
            gate.leave()
        }
        if let m = model, self.key != key {
            unload?(m)
            model = nil
        }
        if model == nil {
            model = try await load()
            self.key = key
        }
        return try body(model!)
    }

    /// Unloads the model when nothing used it for seconds.
    func dropIfIdle(_ seconds: TimeInterval, _ unload: (M) -> Void) async -> Bool {
        guard (try? await gate.enter()) != nil else { return false }
        defer { gate.leave() }
        guard let m = model, Date().timeIntervalSince(lastUse) >= seconds else { return false }
        unload(m)
        model = nil
        key = ""
        return true
    }
}

// MARK: - Log

final class Log: @unchecked Sendable {
    static let shared = Log()
    private let lock = NSLock()
    private var sinks: [UInt64: @Sendable (String) -> Void] = [:]
    private var next: UInt64 = 0

    func subscribe(_ f: @escaping @Sendable (String) -> Void) -> any Closer {
        let id: UInt64 = lock.withLock {
            next += 1
            sinks[next] = f
            return next
        }
        return NativeCloser { [weak self] in self?.lock.withLock { _ = self?.sinks.removeValue(forKey: id) } }
    }

    func write(_ line: String) {
        let fs = lock.withLock { Array(sinks.values) }
        for f in fs { f(line) }
    }
}

func note(_ line: String) { Log.shared.write("speech: " + line) }
