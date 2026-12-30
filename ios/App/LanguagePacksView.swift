import Network
import SwiftUI

struct TinyPack: Decodable, Identifiable, Sendable {
    let file, label: String
    let size: Int64
    let present, recommended: Bool
    var id: String { file }
    enum CodingKeys: String, CodingKey {
        case file = "File", label = "Label", size = "Size", present = "Present", recommended = "Recommended"
    }
}

@MainActor @Observable final class NetworkMonitor {
    private(set) var isExpensive = false
    private(set) var isConnected = true
    private var monitor: NWPathMonitor?

    init() {
        #if DEBUG
        if CommandLine.arguments.contains("-cellular") {
            isExpensive = true
            isConnected = true
            return
        }
        if CommandLine.arguments.contains("-offline-network") {
            isExpensive = false
            isConnected = false
            return
        }
        #endif
        let pathMonitor = NWPathMonitor()
        pathMonitor.pathUpdateHandler = { [weak self] path in
            let expensive = path.isExpensive
            let connected = path.status == .satisfied
            Task { @MainActor in
                self?.isExpensive = expensive
                self?.isConnected = connected
            }
        }
        pathMonitor.start(queue: DispatchQueue(label: "moe.kiwi.actaviva.network"))
        monitor = pathMonitor
    }

    func stop() {
        monitor?.cancel()
        monitor = nil
    }
}

/// App-level manager for TinyASR language pack transfers. Leaving
/// LanguagePacksView never cancels an active download; only explicit user
/// cancellation or app exit stops it. At most one pack transfers at a time.
@MainActor @Observable final class TinyPackManager {
    private(set) var packs: [TinyPack] = []
    private(set) var activeFile: String?
    private(set) var progress: Double = 0
    var failure: String?
    let network = NetworkMonitor()

    private var transfer: Task<Void, Never>?
    private var pausedInBackground = false
    private var interruptedFile: String?
    private var backgroundTask = UIBackgroundTaskIdentifier.invalid

    private var locale: String {
        Bundle.main.preferredLocalizations.first ?? Locale.current.identifier
    }

    func refresh() async {
        do {
            let list: [TinyPack] = try await Library.shared.call("tinyPacks", ["locale": locale])
            packs = list.sorted { a, b in
                if a.recommended != b.recommended { return a.recommended }
                return false
            }
        } catch {
            if !Task.isCancelled { failure = error.localizedDescription }
        }
    }

    func startDownload(_ pack: TinyPack, store: LibraryStore) {
        guard activeFile == nil else { return }
        failure = nil
        pausedInBackground = false
        interruptedFile = nil
        activeFile = pack.file
        progress = 0
        let file = pack.file
        transfer = Task { [weak self] in
            guard let self else { return }
            defer {
                self.endBackgroundTask()
                self.activeFile = nil
                self.transfer = nil
                Task { @MainActor in
                    await self.refresh()
                    if let config: Configuration = try? await Library.shared.call("config", [String: String]()) {
                        store.updateConfig(config)
                    }
                    store.changed(.init(name: "library", id: ""))
                }
            }
            do {
                try? store.excludeModelsFromBackup()
                let _: Bool = try await Library.shared.call("tinyDownload", ["value": file]) { [weak self] fraction in
                    Task { @MainActor in
                        if self?.activeFile == file { self?.progress = fraction }
                    }
                }
                try? store.excludeModelsFromBackup()
            } catch is CancellationError {
                if self.pausedInBackground {
                    self.interruptedFile = file
                    self.failure = tr("下载已暂停，请重试")
                }
            } catch {
                if self.pausedInBackground || UIApplication.shared.applicationState != .active {
                    self.interruptedFile = file
                    self.failure = tr("下载已暂停，请重试")
                } else if !Task.isCancelled {
                    self.failure = error.localizedDescription
                }
            }
        }
    }

    func startDelete(_ pack: TinyPack, store: LibraryStore) {
        guard activeFile == nil else { return }
        failure = nil
        activeFile = pack.file
        let file = pack.file
        transfer = Task { [weak self] in
            guard let self else { return }
            defer {
                self.activeFile = nil
                self.transfer = nil
                Task { @MainActor in
                    await self.refresh()
                    if let config: Configuration = try? await Library.shared.call("config", [String: String]()) {
                        store.updateConfig(config)
                    }
                    store.changed(.init(name: "library", id: ""))
                }
            }
            do {
                let _: Bool = try await Library.shared.call("tinyDelete", ["value": file])
            } catch {
                if !Task.isCancelled { self.failure = error.localizedDescription }
            }
        }
    }

    func cancel() {
        pausedInBackground = false
        interruptedFile = nil
        transfer?.cancel()
        endBackgroundTask()
    }

    func enterBackground() {
        guard activeFile != nil, backgroundTask == .invalid else { return }
        backgroundTask = UIApplication.shared.beginBackgroundTask(withName: "DownloadLanguagePack") { [weak self] in
            Task { @MainActor in
                guard let self else { return }
                self.pausedInBackground = true
                self.interruptedFile = self.activeFile
                self.transfer?.cancel()
                self.endBackgroundTask()
            }
        }
    }

    func enterForeground(store: LibraryStore) {
        endBackgroundTask()
        guard activeFile == nil, let file = interruptedFile else { return }
        interruptedFile = nil
        pausedInBackground = false
        // Resume automatically on Wi-Fi; keep the retryable notice if offline
        // or on cellular so we never consume mobile data without consent.
        if network.isConnected && !network.isExpensive, let pack = packs.first(where: { $0.file == file && !$0.present }) {
            startDownload(pack, store: store)
        } else {
            failure = tr("下载已暂停，请重试")
        }
    }

    private func endBackgroundTask() {
        if backgroundTask != .invalid {
            UIApplication.shared.endBackgroundTask(backgroundTask)
            backgroundTask = .invalid
        }
    }
}

struct LanguagePacksView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(Recorder.self) private var recorder
    @State private var confirmCellular: TinyPack?
    @State private var confirmDelete: TinyPack?

    private var manager: TinyPackManager { store.tinyPacks }

    private func formatSize(_ bytes: Int64) -> String {
        ByteCountFormatter.string(fromByteCount: bytes, countStyle: .file)
    }

    var body: some View {
        Form {
            if let config = store.shelf?.config {
                Section {
                    Picker(tr("下载源"), selection: Binding(
                        get: { config.hub ?? "" },
                        set: { value in
                            Task {
                                do { try await store.configure("modelHub", ["value": value]); manager.failure = nil }
                                catch { manager.failure = error.localizedDescription }
                            }
                        }
                    )) {
                        Text(tr("自动")).tag("")
                        Text(verbatim: "Hugging Face").tag("huggingface")
                        Text(verbatim: "hf-mirror.com").tag("mirror")
                    }
                    .disabled(manager.activeFile != nil)
                    .accessibilityIdentifier("pack-hub")
                } footer: {
                    Text(tr("下载的语言包保存在本机，不进入 iCloud 备份。"))
                }
            }
            if let failure = manager.failure {
                Section {
                    Text(failure).foregroundStyle(.red).accessibilityIdentifier("pack-error")
                }
            }
            Section(tr("语言包")) {
                if manager.packs.isEmpty {
                    ProgressView()
                } else {
                    ForEach(manager.packs) { pack in
                        VStack(alignment: .leading, spacing: 8) {
                            HStack(alignment: .center, spacing: 12) {
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(pack.recommended ? tr("{0}（推荐）", pack.label) : pack.label).font(.name)
                                    Text(formatSize(pack.size)).font(.label).foregroundStyle(Color.dim)
                                }
                                Spacer(minLength: 0)
                                if manager.activeFile == pack.file {
                                    Button(tr("取消")) { manager.cancel() }
                                        .buttonStyle(.borderless)
                                        .accessibilityIdentifier("pack-cancel")
                                } else if pack.present {
                                    Button(tr("删除"), role: .destructive) { confirmDelete = pack }
                                        .buttonStyle(.borderless)
                                        .disabled(manager.activeFile != nil || recorder.active || store.shelf?.records.contains(where: \.busy) == true)
                                        .accessibilityIdentifier("pack-action-" + pack.file)
                                } else {
                                    Button(tr("下载")) { requestDownload(pack) }
                                        .buttonStyle(.borderless)
                                        .disabled(manager.activeFile != nil)
                                        .accessibilityIdentifier("pack-action-" + pack.file)
                                }
                            }
                            if manager.activeFile == pack.file {
                                ProgressView(value: manager.progress)
                            }
                        }
                        .padding(.vertical, 2)
                        .accessibilityIdentifier("pack-" + pack.file)
                    }
                }
            }
        }
        .navigationTitle(tr("语言包"))
        .task { await manager.refresh() }
        .alert(tr("使用流量下载？"), isPresented: shown($confirmCellular), presenting: confirmCellular) { pack in
            Button(tr("下载")) { manager.startDownload(pack, store: store) }
            Button(tr("取消"), role: .cancel) {}
        } message: { pack in
            Text(formatSize(pack.size))
        }
        .confirmationDialog(tr("删除「{0}」语言包？", confirmDelete?.label ?? ""), isPresented: shown($confirmDelete),
                            titleVisibility: .visible, presenting: confirmDelete) { pack in
            Button(tr("删除"), role: .destructive) { manager.startDelete(pack, store: store) }
            Button(tr("取消"), role: .cancel) {}
        }
    }

    private func requestDownload(_ pack: TinyPack) {
        guard manager.activeFile == nil else { return }
        manager.failure = nil
        if !manager.network.isConnected {
            manager.failure = tr("无法连接")
            return
        }
        if manager.network.isExpensive {
            confirmCellular = pack
            return
        }
        manager.startDownload(pack, store: store)
    }
}
