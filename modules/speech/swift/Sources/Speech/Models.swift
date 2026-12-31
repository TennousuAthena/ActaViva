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
    /// A real LFS weight file in the repository, probed in auto mode so a
    /// fast config.json cannot hide a stalled weight CDN.
    let probe: String
}

enum Catalog {
    static let community1 = Known(
        id: LocalCommunity1DiarizationPipeline.defaultModelId, name: "community1", use: .diarization,
        size: 33_699_183,
        files: ["segmentation.mlmodelc/**", "embedding.mlmodelc/**", "plda.safetensors", "config.json"],
        required: ["config.json", "plda.safetensors"] + compiled("segmentation") + compiled("embedding"),
        weights: false,
        probe: "embedding.mlmodelc/weights/weight.bin")
    static let weSpeaker = Known(
        id: WeSpeakerModel.defaultCoreMLModelId, name: Embedder.weSpeaker.rawValue, use: .embedding,
        size: 13_339_594,
        files: ["wespeaker.mlmodelc/**", "config.json"],
        required: ["config.json"] + compiled("wespeaker"),
        weights: false,
        probe: "wespeaker.mlmodelc/weights/weight.bin")
    static let reDimNet2 = Known(
        id: ReDimNet2SpeakerModel.defaultModelId, name: Embedder.reDimNet2.rawValue, use: .embedding,
        size: 30_031_014,
        files: ["ReDimNet2B6.mlmodelc/**", "config.json"],
        required: [],  // ReDimNet2SpeakerModel.isCached says
        weights: false,
        probe: "ReDimNet2B6.mlmodelc/weights/weight.bin")
    static let camPlusPlus = Known(
        id: CamPlusPlusSpeaker.defaultModelId, name: Embedder.camPlusPlus.rawValue, use: .embedding,
        size: 14_691_101,
        files: ["CamPlusPlus.mlmodelc/**"],
        required: compiled("CamPlusPlus"),
        weights: false,
        probe: "CamPlusPlus.mlmodelc/weights/weight.bin")
    static let silero = Known(
        id: SileroVADModel.defaultModelId, name: "silero", use: .activity,
        size: 1_238_036,
        files: [],
        required: ["config.json"],
        weights: true,
        probe: "model.safetensors")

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
              weights: true,
              probe: "model.safetensors")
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
    private func sources(_ k: Known) async throws -> [String] {
        _ = Self.origin // read before a download sets HF_ENDPOINT
        _ = Self.initialHFToken
        _ = Self.initialHubToken
        let selected = lock.withLock { hub }
        return try await Self.selectSources(hub: selected, model: k, policy: .standard) { try await Downloads.answers($0, $1, policy: $2) }
    }

    static let mirror = "https://hf-mirror.com"
    static let origin: String = HuggingFaceDownloader.resolvedEndpoint() ?? "https://huggingface.co"
    private static let initialHFToken: String? = ProcessInfo.processInfo.environment["HF_TOKEN"]
    private static let initialHubToken: String? = ProcessInfo.processInfo.environment["HUGGING_FACE_HUB_TOKEN"]

    static func isMirrorHost(_ hub: String, mirror: String = Downloads.mirror) -> Bool {
        let trimmed = hub.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        let mirrorTrimmed = mirror.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        if trimmed.caseInsensitiveCompare(mirrorTrimmed) == .orderedSame { return true }
        guard let host = URL(string: hub)?.host?.lowercased() else { return false }
        return host == "hf-mirror.com" || host.hasSuffix(".hf-mirror.com")
    }

    /// Points speech-swift's downloader, set by the environment, at a hub.
    static func set(_ hub: String, mirror: String = Downloads.mirror) {
        applyHubEnv(hub, mirror: mirror, hfToken: initialHFToken, hubToken: initialHubToken)
    }

    static func applyHubEnv(_ hub: String, mirror: String = Downloads.mirror, hfToken: String?, hubToken: String?) {
        setenv("HF_ENDPOINT", hub, 1)
        // The user's Hugging Face token, if there is one, is not the
        // mirror's to have; the models are public.
        if isMirrorHost(hub, mirror: mirror) {
            unsetenv("HF_TOKEN")
            unsetenv("HUGGING_FACE_HUB_TOKEN")
        } else {
            if let token = hfToken { setenv("HF_TOKEN", token, 1) } else { unsetenv("HF_TOKEN") }
            if let token = hubToken { setenv("HUGGING_FACE_HUB_TOKEN", token, 1) } else { unsetenv("HUGGING_FACE_HUB_TOKEN") }
        }
        // It tells of progress as a piece of a file is in. By default it opens
        // 16 concurrent 8 MB ranges, which on a slow line finish together
        // minutes apart and can trip hf-mirror's rate limit.
        setenv("HF_DOWNLOAD_RANGE_CHUNK", "\(1 << 20)", 0)
        setenv("HF_DOWNLOAD_RANGE_CONCURRENCY", "4", 0)
    }

    static func selectSources(
        hub: Hub,
        model k: Known,
        policy: HubPolicy = .standard,
        probe: @Sendable (String, Known, HubPolicy) async throws -> Bool = { try await Downloads.answers($0, $1, policy: $2) }
    ) async throws -> [String] {
        try Task.checkCancellation()
        switch hub {
        case .hubHuggingFace:
            return [policy.origin]
        case .hubMirror:
            return [policy.mirror]
        case .hubAuto:
            let a = policy.origin.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
            let b = policy.mirror.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
            if a.caseInsensitiveCompare(b) == .orderedSame {
                return [policy.origin]
            }
            let started = Date()
            if try await probe(policy.origin, k, policy) {
                note(String(format: "auto probe ok for %@ at %@ (%@) in %.2f s",
                            k.id, policy.origin, k.probe, Date().timeIntervalSince(started)))
                return [policy.origin, policy.mirror]
            }
            try Task.checkCancellation()
            note(String(format: "%@ weight probe failed for %@ (%@) after %.2f s: downloading from %@",
                        policy.origin, k.id, k.probe, Date().timeIntervalSince(started), policy.mirror))
            return [policy.mirror, policy.origin]
        }
    }

    /// Probes a real LFS weight file on `hub` with a ranged GET (following
    /// redirects, without credentials) and requires enough bytes within the
    /// total deadline.
    static func answers(_ hub: String, _ k: Known, policy: HubPolicy = .standard) async throws -> Bool {
        try Task.checkCancellation()
        let deadline = Date().addingTimeInterval(policy.probeTimeout)
        guard let url = resolveFileURL(hub: hub, modelId: k.id, path: k.probe) else { return false }
        let outcome = try await WeightProbe.fetch(url: url, minBytes: policy.probeBytes, deadline: deadline)
        switch outcome {
        case .ok:
            return true
        case .notFound:
            // A custom sharded ASR repo may not have a single model.safetensors:
            // fall back to discovering its first LFS file within the same budget.
            guard let fallbackPath = try await firstLFSPath(hub: hub, modelId: k.id, deadline: deadline),
                  fallbackPath != k.probe,
                  let fallbackURL = resolveFileURL(hub: hub, modelId: k.id, path: fallbackPath)
            else { return false }
            if case .ok = try await WeightProbe.fetch(url: fallbackURL, minBytes: policy.probeBytes, deadline: deadline) {
                return true
            }
            return false
        case .failed, .timedOut:
            return false
        }
    }

    static func resolveFileURL(hub: String, modelId: String, path: String) -> URL? {
        let base = hub.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        let encodedPath = path.split(separator: "/").map {
            String($0).addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? String($0)
        }.joined(separator: "/")
        return URL(string: "\(base)/\(modelId)/resolve/main/\(encodedPath)")
    }

    private static func firstLFSPath(hub: String, modelId: String, deadline: Date) async throws -> String? {
        let remaining = deadline.timeIntervalSinceNow
        guard remaining > 0.25 else { return nil }
        let base = hub.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard let url = URL(string: "\(base)/api/models/\(modelId)/tree/main?recursive=true") else { return nil }
        guard let data = try await WeightProbe.fetchJSON(url: url, deadline: deadline),
              let items = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]]
        else { return nil }
        let lfsPaths = items.compactMap { item -> String? in
            guard (item["type"] as? String) == "file",
                  item["lfs"] != nil,
                  let path = item["path"] as? String, !path.isEmpty
            else { return nil }
            return path
        }
        return lfsPaths.first(where: { $0.hasSuffix(".safetensors") || $0.hasSuffix(".bin") }) ?? lfsPaths.first
    }

    enum AttemptStop: Error {
        case primaryStalled
    }

    static func fetchAcrossSources(
        model k: Known,
        sources: [String],
        policy: HubPolicy = .standard,
        stop: StopBox,
        setHub: @Sendable (String) -> Void = { Downloads.set($0) },
        probe: @escaping @Sendable (String, Known, HubPolicy) async throws -> Bool = { try await Downloads.answers($0, $1, policy: $2) },
        onSwitch: @Sendable () -> Void = {},
        download: @escaping @Sendable (_ source: String, _ retryDelays: [Int]?, _ onProgress: @escaping @Sendable (Double) -> Void) async throws -> Void,
        onProgress: @escaping @Sendable (Double) -> Void
    ) async throws {
        for (i, source) in sources.enumerated() {
            try Task.checkCancellation()
            if let e = stop.error { throw e }
            if i > 0 { onSwitch() }
            setHub(source)
            let hasFallback = i < sources.count - 1
            let retryDelays: [Int]? = hasFallback ? policy.primaryRetryDelays : nil
            let attemptStart = Date()

            do {
                if !hasFallback || policy.stallTimeout <= 0 {
                    try await download(source, retryDelays, onProgress)
                    return
                }

                let nextSource = sources[i + 1]
                let tracker = ProgressTracker()
                let attemptTask = Task {
                    try await download(source, retryDelays) { fraction in
                        tracker.advance(fraction)
                        onProgress(fraction)
                    }
                }
                let watchdog = Task {
                    while !Task.isCancelled {
                        let wait = tracker.remaining(timeout: policy.stallTimeout)
                        if wait > 0 {
                            try? await Task.sleep(nanoseconds: UInt64(max(wait, 0.01) * 1_000_000_000))
                            continue
                        }
                        if Task.isCancelled || stop.error != nil { return }
                        let snapshot = tracker.generation
                        let fallbackOK = (try? await probe(nextSource, k, policy)) ?? false
                        if Task.isCancelled || stop.error != nil { return }
                        if tracker.generation != snapshot {
                            continue
                        }
                        if fallbackOK {
                            tracker.markSwitched()
                            attemptTask.cancel()
                            return
                        }
                        note("downloading \(k.id) from \(source) stalled, and \(nextSource) also failed probe: staying on \(source)")
                        return
                    }
                }
                defer {
                    watchdog.cancel()
                    attemptTask.cancel()
                }
                try await withTaskCancellationHandler {
                    do {
                        try await attemptTask.value
                    } catch {
                        if tracker.switched && !Task.isCancelled && stop.error == nil {
                            throw AttemptStop.primaryStalled
                        }
                        throw error
                    }
                } onCancel: {
                    watchdog.cancel()
                    attemptTask.cancel()
                }
                return
            } catch AttemptStop.primaryStalled {
                let elapsed = Date().timeIntervalSince(attemptStart)
                note(String(format: "downloading %@ from %@ stalled after %.1f s: switching to %@",
                            k.id, source, elapsed, sources[i + 1]))
                continue
            } catch {
                // The last one's failure is the download's; a stop is no failure.
                if !hasFallback || Task.isCancelled || error is CancellationError || stop.error != nil { throw error }
                note("downloading \(k.id) from \(source) failed (\(error)): trying \(sources[i + 1])")
            }
        }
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
            let work = Task { [weak self] in
                guard let self else { throw CancellationError() }
                let sources = try await self.sources(k)
                try await Self.fetchAcrossSources(
                    model: k,
                    sources: sources,
                    policy: .standard,
                    stop: stop,
                    onSwitch: {
                        do {
                            try progress?.report(Progress(stage: .fetching, model: k.id, fraction: max(0, shown.current), seconds: 0), force: true)
                        } catch {
                            stop.fail(error)
                        }
                    },
                    download: { _, retryDelays, onProgress in
                        try await HuggingFaceDownloader.downloadWeights(
                            modelId: k.id, to: dir, additionalFiles: k.files,
                            retryDelaysSeconds: retryDelays,
                            progressHandler: onProgress)
                    },
                    onProgress: { [weak self] fraction in
                        // Ranges of a file download at once, each telling.
                        guard shown.next(fraction) else { return }
                        self?.send(Downloading(model: k.id, fraction: fraction, done: false, error: ""))
                        do {
                            try progress?.report(Progress(stage: .fetching, model: k.id, fraction: fraction, seconds: 0))
                        } catch {
                            stop.fail(error)
                        }
                    })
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

/// Tuning knobs for auto-hub probing and mid-download stall failover.
struct HubPolicy: Sendable {
    /// Bytes to fetch from a real LFS weight file (256 KiB exceeds initial TCP
    /// bursts and filters out throttled CDNs < ~32 KB/s within the 8 s budget).
    var probeBytes: Int = 262_144
    /// Total deadline for the ranged GET probe, including redirects and body.
    var probeTimeout: TimeInterval = 8
    /// Seconds without forward byte progress before checking the fallback hub.
    var stallTimeout: TimeInterval = 30
    /// Short retry ladder on the primary hub before falling back (absorbs
    /// transient 429/5xx bursts on hf-mirror.com without waiting minutes).
    var primaryRetryDelays: [Int] = [2, 5]
    /// Primary hub (Hugging Face or custom HF_ENDPOINT).
    var origin: String = Downloads.origin
    /// Mirror hub (never receives HF_TOKEN).
    var mirror: String = Downloads.mirror

    static let standard = HubPolicy()
}

/// Tracks strictly forward raw download progress for stall detection.
final class ProgressTracker: @unchecked Sendable {
    private let lock = NSLock()
    private var best: Double = 0
    private var lastProgress = Date()
    private var _generation: UInt64 = 0
    private var _switched = false

    var generation: UInt64 { lock.withLock { _generation } }
    var switched: Bool { lock.withLock { _switched } }

    func advance(_ fraction: Double) {
        lock.withLock {
            if fraction > best {
                best = fraction
                lastProgress = Date()
                _generation &+= 1
            }
        }
    }

    func remaining(timeout: TimeInterval) -> TimeInterval {
        lock.withLock { timeout - Date().timeIntervalSince(lastProgress) }
    }

    func markSwitched() {
        lock.withLock { _switched = true }
    }
}

/// Streams a small ranged slice of a weight file under a hard total deadline,
/// following redirects without sending credentials and closing as soon as
/// enough bytes arrive.
enum WeightProbe {
    enum Outcome: Sendable, Equatable {
        case ok(Int)
        case notFound
        case failed(String)
        case timedOut
    }

    static func fetch(url: URL, minBytes: Int, deadline: Date) async throws -> Outcome {
        let remaining = deadline.timeIntervalSinceNow
        guard remaining > 0 else { return .timedOut }
        let runner = ProbeRunner(minBytes: max(1, minBytes))
        return try await runner.run(url: url, timeout: remaining)
    }

    static func fetchJSON(url: URL, deadline: Date) async throws -> Data? {
        let remaining = deadline.timeIntervalSinceNow
        guard remaining > 0 else { return nil }
        let runner = JSONProbeRunner()
        return try await runner.run(url: url, timeout: remaining)
    }

    static func parseContentRangeTotal(_ header: String?) -> Int? {
        guard let header, let slash = header.lastIndex(of: "/") else { return nil }
        let tail = header[header.index(after: slash)...].trimmingCharacters(in: .whitespaces)
        return Int(tail)
    }
}

private final class ProbeRunner: NSObject, URLSessionDataDelegate, @unchecked Sendable {
    private let lock = NSLock()
    private let minBytes: Int
    private var targetBytes: Int
    private var received = 0
    private var done = false
    private var continuation: CheckedContinuation<WeightProbe.Outcome, Error>?
    private var session: URLSession?
    private var timer: DispatchSourceTimer?

    init(minBytes: Int) {
        self.minBytes = minBytes
        self.targetBytes = minBytes
    }

    func run(url: URL, timeout: TimeInterval) async throws -> WeightProbe.Outcome {
        try Task.checkCancellation()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { cont in
                let config = URLSessionConfiguration.ephemeral
                config.httpShouldSetCookies = false
                config.httpCookieAcceptPolicy = .never
                config.urlCache = nil
                config.requestCachePolicy = .reloadIgnoringLocalCacheData
                config.timeoutIntervalForRequest = timeout
                config.timeoutIntervalForResource = timeout
                let sess = URLSession(configuration: config, delegate: self, delegateQueue: nil)

                var req = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: timeout)
                req.httpMethod = "GET"
                req.httpShouldHandleCookies = false
                req.setValue("bytes=0-\(minBytes - 1)", forHTTPHeaderField: "Range")
                req.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
                req.setValue(nil, forHTTPHeaderField: "Authorization")

                let tmr = DispatchSource.makeTimerSource(queue: DispatchQueue.global(qos: .utility))
                tmr.schedule(deadline: .now() + timeout)
                tmr.setEventHandler { [weak self] in
                    self?.finish(.success(.timedOut))
                }

                let cancelled: Bool = lock.withLock {
                    if done || Task.isCancelled {
                        done = true
                        return true
                    }
                    self.continuation = cont
                    self.session = sess
                    self.timer = tmr
                    return false
                }
                if cancelled {
                    tmr.cancel()
                    sess.invalidateAndCancel()
                    cont.resume(throwing: CancellationError())
                    return
                }
                tmr.resume()
                sess.dataTask(with: req).resume()
            }
        } onCancel: {
            self.finish(.failure(CancellationError()))
        }
    }

    private func finish(_ result: Result<WeightProbe.Outcome, Error>) {
        let (cont, sess, tmr): (CheckedContinuation<WeightProbe.Outcome, Error>?, URLSession?, DispatchSourceTimer?) = lock.withLock {
            guard !done else { return (nil, nil, nil) }
            done = true
            let c = continuation
            continuation = nil
            let s = session
            session = nil
            let t = timer
            timer = nil
            return (c, s, t)
        }
        tmr?.cancel()
        sess?.invalidateAndCancel()
        cont?.resume(with: result)
    }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        var clean = request
        clean.setValue(nil, forHTTPHeaderField: "Authorization")
        completionHandler(clean)
    }

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        guard let http = response as? HTTPURLResponse else {
            completionHandler(.cancel)
            finish(.success(.failed("non-HTTP response")))
            return
        }
        if http.statusCode == 404 {
            completionHandler(.cancel)
            finish(.success(.notFound))
            return
        }
        guard http.statusCode == 200 || http.statusCode == 206 else {
            completionHandler(.cancel)
            finish(.success(.failed("HTTP \(http.statusCode)")))
            return
        }
        var target = minBytes
        if http.statusCode == 206 {
            if let total = WeightProbe.parseContentRangeTotal(http.value(forHTTPHeaderField: "Content-Range")), total > 0 {
                target = min(minBytes, total)
            }
        } else if http.expectedContentLength > 0 {
            target = min(minBytes, Int(http.expectedContentLength))
        }
        lock.withLock { targetBytes = max(1, target) }
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        let reached: Int? = lock.withLock {
            guard !done else { return nil }
            received += data.count
            return received >= targetBytes ? received : nil
        }
        if let reached {
            dataTask.cancel()
            finish(.success(.ok(reached)))
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        let (got, want) = lock.withLock { (received, targetBytes) }
        if error == nil && got >= want && want > 0 {
            finish(.success(.ok(got)))
        } else if let error {
            finish(.success(.failed(error.localizedDescription)))
        } else {
            finish(.success(.failed("truncated \(got)/\(want)")))
        }
    }
}

private final class JSONProbeRunner: NSObject, URLSessionDataDelegate, @unchecked Sendable {
    private let lock = NSLock()
    private var buffer = Data()
    private var done = false
    private var continuation: CheckedContinuation<Data?, Error>?
    private var session: URLSession?
    private var timer: DispatchSourceTimer?

    func run(url: URL, timeout: TimeInterval) async throws -> Data? {
        try Task.checkCancellation()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { cont in
                let config = URLSessionConfiguration.ephemeral
                config.httpShouldSetCookies = false
                config.httpCookieAcceptPolicy = .never
                config.urlCache = nil
                config.requestCachePolicy = .reloadIgnoringLocalCacheData
                config.timeoutIntervalForRequest = timeout
                config.timeoutIntervalForResource = timeout
                let sess = URLSession(configuration: config, delegate: self, delegateQueue: nil)

                var req = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: timeout)
                req.httpMethod = "GET"
                req.httpShouldHandleCookies = false
                req.setValue(nil, forHTTPHeaderField: "Authorization")

                let tmr = DispatchSource.makeTimerSource(queue: DispatchQueue.global(qos: .utility))
                tmr.schedule(deadline: .now() + timeout)
                tmr.setEventHandler { [weak self] in
                    self?.finish(.success(nil))
                }

                let cancelled: Bool = lock.withLock {
                    if done || Task.isCancelled {
                        done = true
                        return true
                    }
                    self.continuation = cont
                    self.session = sess
                    self.timer = tmr
                    return false
                }
                if cancelled {
                    tmr.cancel()
                    sess.invalidateAndCancel()
                    cont.resume(throwing: CancellationError())
                    return
                }
                tmr.resume()
                sess.dataTask(with: req).resume()
            }
        } onCancel: {
            self.finish(.failure(CancellationError()))
        }
    }

    private func finish(_ result: Result<Data?, Error>) {
        let (cont, sess, tmr): (CheckedContinuation<Data?, Error>?, URLSession?, DispatchSourceTimer?) = lock.withLock {
            guard !done else { return (nil, nil, nil) }
            done = true
            let c = continuation
            continuation = nil
            let s = session
            session = nil
            let t = timer
            timer = nil
            return (c, s, t)
        }
        tmr?.cancel()
        sess?.invalidateAndCancel()
        cont?.resume(with: result)
    }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        var clean = request
        clean.setValue(nil, forHTTPHeaderField: "Authorization")
        completionHandler(clean)
    }

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            completionHandler(.cancel)
            finish(.success(nil))
            return
        }
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        let overLimit: Bool = lock.withLock {
            guard !done else { return true }
            buffer.append(data)
            return buffer.count > 4 * 1024 * 1024
        }
        if overLimit {
            dataTask.cancel()
            finish(.success(nil))
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        let data = lock.withLock { buffer }
        finish(.success(error == nil ? data : nil))
    }
}

/// Lets a fraction through once it moved on by half a percent, or is done.
final class Throttle: @unchecked Sendable {
    private let lock = NSLock()
    private var last = -1.0

    var current: Double { lock.withLock { last } }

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
