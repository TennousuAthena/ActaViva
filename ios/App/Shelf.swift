import Foundation
import Observation

// The subset of open and detail the two screens display. Lists in older notes can be null.
struct Shelf: Decodable, Sendable {
    struct Kind: Decodable, Identifiable { let id, name: String }
    struct Folder: Decodable { let path, parent, name: String }
    var todos: [Todo]
    let samples, audioOnly: [String]?
    let total: Int
    var mine: Int { todos.filter { $0.status == "open" && $0.assigned(config).contains(config.owner) }.count }
    let kinds: [Kind]
    let folders: [Folder]
    struct Portrait: Decodable { let name, avatar: String; let me: Bool }
    let people: [Portrait]
    var config: Configuration
    let records: [Recording]
    let pending: [String]

    func kind(_ id: String) -> String { kinds.first { $0.id == id }?.name ?? tr("未分类") }
}

struct Recording: Decodable, Identifiable, Sendable {
    let id, title, date, kind, summary, folder, status, stage, error: String
    let audio: Bool?
    var busy: Bool { status == "processing" || status == "queued" }
    let progress, duration: Double
    let audioOnly, silent_sample: Bool?
    let hit: Match?

    var recorded: Date? { try? Date(date, strategy: .iso8601) }

    // Match the desktop's overall progress (src/ui.ts), not just the current step.
    func processing(_ change: Library.Change?) -> (String, Double)? {
        let progress = change?.stage == stage ? change?.value ?? self.progress : self.progress
        guard status == "processing" || status == "queued" else { return nil }
        let step: (String, Double, Double)
        switch stage {
        case "prepare": step = (tr("准备音频"), 0, 0.04)
        case "transcribe": step = (tr("转写"), 0.04, 0.46)
        case "diarize": step = (tr("区分说话人"), 0.50, 0.20)
        case "identify": step = (tr("识别说话人"), 0.70, 0.03)
        case "merge": step = (tr("整理原文"), 0.73, 0.03)
        case "notes": step = (tr("生成纪要"), 0.76, 0.22)
        case "index": step = (tr("建立索引"), 0.98, 0.02)
        default: step = (tr("处理中"), 0, 0)
        }
        return (status == "queued" ? tr("排队") : step.0, step.1 + step.2 * min(1, max(0, progress)))
    }
}

struct Detail: Decodable, Sendable {
    struct Line: Decodable, Identifiable {
        let idx, speaker: Int
        let start, end: Double
        let text: String
        var id: Int { idx }
    }
    struct Point: Decodable {
        let text: String
        let t: Double?
        let owner, due: String?
    }
    struct Topic: Decodable {
        let title, summary: String
        let start: Double
        let points: [Point]?
    }
    struct Notes: Decodable {
        let summary: String
        let topics: [Topic]?
        let conclusions, todos, questions: [Point]?
    }
    let item: Recording
    let audio: String
    let interruptions: [RecordingGap]?
    let gapNotice: String?
    let preview: [LiveTurn]?
    let topics: [MapBranch]?
    let lines: [Line]
    let speakers: [String: String]?
    let notes: Notes?
    let undo: Bool
    let insights: [Insight]
    var speakersInOrder: [Int] { lines.reduce(into: []) { if !$0.contains($1.speaker) { $0.append($1.speaker) } } }

    func name(_ speaker: Int, owner: String) -> String {
        let label = speakers?[String(speaker)] ?? ""
        if label == "用户" { return owner } // i18n:off legacy data
        if !label.isEmpty && label != "未知" { return label } // i18n:off legacy data
        return speaker < 0 ? tr("未识别") : tr("说话人{0}", String(speaker + 1))
    }
}

@MainActor @Observable
final class LibraryStore {
    let models: SpeechModels?
    let tinyPacks = TinyPackManager()
    init(offline: Bool = false) { models = offline ? SpeechModels() : nil }
    var canTranscribe: Bool {
        shelf?.config.asr.consent != nil
            || (shelf?.config.asr.url.isEmpty == true && (shelf?.config.tinyReady == true || models?.route != nil))
    }
    var embed: (@Sendable (Data) async throws -> [Double])?
    private(set) var shelf: Shelf?
    private(set) var revision = 0
    private(set) var revisions: [String: Int] = [:]
    private(set) var progress: [String: Library.Change] = [:]
    @ObservationIgnored private var changedIDs = Set<String>()
    @ObservationIgnored private var refresh: Task<Void, Never>?
    private(set) var opened = false
    private(set) var directory: URL?
    private(set) var cloudBackup = false

    func excludeModelsFromBackup() throws {
        guard let folder = directory else { return }
        var modelsDir = folder.appending(path: "models")
        try FileManager.default.createDirectory(at: modelsDir, withIntermediateDirectories: true)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try modelsDir.setResourceValues(values)
    }

    func backup(_ enabled: Bool) throws {
        guard var folder = directory else { throw CocoaError(.fileNoSuchFile) }
        var values = URLResourceValues()
        values.isExcludedFromBackup = !enabled
        try folder.setResourceValues(values)
        let actual = try URL(filePath: folder.path).resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup
        guard actual == !enabled else { throw CocoaError(.fileWriteUnknown) }
        try excludeModelsFromBackup()
        UserDefaults.standard.set(enabled, forKey: "cloudBackup")
        cloudBackup = enabled
    }

    func updateConfig(_ next: Configuration) {
        shelf?.config = next
    }

    func configure(_ method: String, _ args: some Encodable & Sendable) async throws {
        let next: Configuration = try await Library.shared.call(method, args)
        shelf?.config = next
        changed(.init(name: "library", id: ""))
    }

    func setTodo(_ todo: Todo, status: String) async -> Bool {
        struct Change: Encodable { let index: Int; let value: String }
        do {
            let _: Bool = try await Library.shared.call("todo", Change(index: todo.id, value: status))
            if let i = shelf?.todos.firstIndex(where: { $0.id == todo.id }) {
                if status == "dismissed" { shelf?.todos.remove(at: i) }
                else { shelf?.todos[i].status = status }
            }
            changed(.init(name: "recording", id: todo.rec_id))
            return true
        } catch { failure = error.localizedDescription; return false }
    }
    var guide: Guide?
    var pendingGuide: Guide?
    func presentPendingGuide() {
        guard let next = pendingGuide else { return }
        pendingGuide = nil
        guide = next
    }
    var failure: String?
    var query = ""
    @ObservationIgnored private var loaded = (query: "", revision: 0)

    func changed(_ event: Library.Change) {
        if event.name == "progress" {
            progress[event.id] = event
            return
        }
        if !event.id.isEmpty {
            changedIDs.insert(event.id)
            progress[event.id] = nil
        }
        guard refresh == nil else { return }
        refresh = Task {
            try? await Task.sleep(for: .milliseconds(400))
            for id in changedIDs { revisions[id, default: 0] += 1 }
            changedIDs.removeAll()
            refresh = nil
            revision += 1
        }
    }

    func open(_ home: URL) async {
        guard !opened else { return }
        do {
            try FileManager.default.createDirectory(at: home, withIntermediateDirectories: true)
            directory = home
            try backup(UserDefaults.standard.bool(forKey: "cloudBackup"))
            let language = Bundle.main.preferredLocalizations.first ?? "en"
            let keys = try await Keychain.load()
            let source = embed, offline = models != nil
            var offers = ["media", "secrets", "progress"]
            if offline { offers.append("offline") } else if source != nil { offers.append("speech") }
            #if DEBUG
            if CommandLine.arguments.contains("-loopback-packs") { offers.append("loopbackOnly") }
            #endif
            try await Library.shared.open(.init(home: home.path, temp: URL.temporaryDirectory.path, locale: language,
                                                offers: offers, secrets: keys), host: { method, data, progress in
                if offline && (method.hasPrefix("speech.") || method.hasPrefix("system.")) {
                    return try await OfflineHost.handle(method, data, progress)
                }
                if method == "speech.embed", let source { return try await source(data) }
                return try await MediaHost.handle(method, data, progress)
            }, changed: { [weak self] change in
                Task { @MainActor in self?.changed(change) }
            })
            // Take this snapshot before offering Start. A normal refresh also
            // includes the active live directory and must never finish it.
            do {
                let onboarding: Guide = try await Library.shared.call("guide", [String: String]())
                let initial: Shelf = try await Library.shared.call("open", [String: String]())
                shelf = initial
                for path in initial.pending {
                    do { let _: String = try await Library.shared.call("finish", ["value": path]) }
                    catch { failure = error.localizedDescription }
                }
                guide = onboarding.show && initial.pending.isEmpty ? onboarding : nil
                opened = true
            } catch {
                await Library.shared.close()
                throw error
            }
        } catch { failure = error.localizedDescription }
    }

    func load() async {
        do {
            let text = query, version = revision
            if loaded == (text, version) && shelf != nil { return }
            if !text.isEmpty { try await Task.sleep(for: .milliseconds(180)) }
            let result: Shelf = try await Library.shared.call("open", ["value": text])
            try Task.checkCancellation()
            if query == text { shelf = result; loaded = (text, version) }
        } catch {
            if !Task.isCancelled { failure = error.localizedDescription }
        }
    }

    func change(_ method: String, _ item: Recording, value: String = "") async -> Bool {
        do {
            var args = ["id": item.id]
            args[method == "move" ? "folder" : "value"] = value
            let _: Bool = try await Library.shared.call(method, args)
            return true
        } catch { failure = error.localizedDescription; return false }
    }
}
