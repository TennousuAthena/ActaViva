import SwiftUI

@Observable @MainActor final class SpeechModels {
    private(set) var route: LocalRoute?
    private(set) var systemReady = false
    private(set) var downloaded = Set<ModelPack>()
    private(set) var received = [ModelPack: Int64]()
    private(set) var running: ModelPack?
    private(set) var generation = 0
    private var download: Task<Void, Never>?
    var failure: String?
    private let storage = ModelStorage.local
    var systemAvailable: @Sendable (String) async -> Bool = OfflineHost.installed

    func load(_ config: Configuration, select: (LocalRoute?) -> Void = { _ in }) async {
        let locale = config.systemLocale ?? ""
        downloaded = Set(ModelPack.allCases.filter(storage.ready))
        let installed = downloaded.contains(.recognition)
        let tinySelected = config.tinySelected == true && config.asr.url.isEmpty
        let tinyReady = tinySelected && config.tinyReady == true
        for pack in ModelPack.allCases where pack != running { received[pack] = storage.received(pack) }
        // Never load two offline ASR engines at once: release Core ML before
        // activating TinyASR, and close idle TinyASR preview before Core ML.
        if tinyReady {
            await OfflineHost.unload()
            guard !Task.isCancelled else { return }
            route = LocalRoute.choose(locale: locale, language: config.language, system: false, downloaded: false,
                                      tinySelected: true, tinyReady: true)
            select(route)
            let available = await systemAvailable(locale)
            guard !Task.isCancelled else { return }
            systemReady = available
            return
        }
        // Never wait for a system speech inventory before starting an
        // installed automatic recognizer. We still show both in Settings.
        let automatic = !tinySelected && LocalRoute.automatic(config.language) && installed
        if automatic {
            route = LocalRoute.choose(locale: locale, language: config.language, system: false, downloaded: true)
            select(route)
        } else if route?.language != config.language
                    || (route?.source == .recognition && (!installed || tinySelected))
                    || (route?.source == .tiny && !tinyReady) {
            route = nil
            select(nil)
        }
        let available = await systemAvailable(locale)
        guard !Task.isCancelled else { return }
        systemReady = available
        if !automatic {
            route = LocalRoute.choose(locale: locale, language: config.language, system: available, downloaded: installed,
                                      tinySelected: tinySelected, tinyReady: tinyReady)
            select(route)
        }
    }

    func stop() { download?.cancel() }
    func install(_ pack: ModelPack, cellular: Bool) {
        guard running == nil else { return }
        running = pack
        failure = nil
        download = Task {
            defer { refresh(pack) }
            do {
                try await storage.install(pack, cellular: cellular) { [weak self] count in
                    Task { @MainActor in
                        guard let self, self.running == pack else { return }
                        self.received[pack] = count
                    }
                }
            } catch { if !Task.isCancelled { failure = tr("模型下载失败") } }
        }
    }
    func remove(_ pack: ModelPack) {
        guard running == nil else { return }
        running = pack
        Task {
            defer { refresh(pack) }
            await OfflineHost.unload()
            do { try storage.remove(pack) }
            catch { failure = error.localizedDescription }
        }
    }
    private func refresh(_ pack: ModelPack) {
        received[pack] = storage.received(pack)
        running = nil
        download = nil
        generation += 1
    }
}

struct DownloadsView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(Recorder.self) private var recorder
    @AppStorage("wifiOnly") private var wifiOnly = true
    @State private var removing: ModelPack?
    @State private var tierError: String?
    let models: SpeechModels
    private struct EmptyReply: Decodable {}
    private func title(_ pack: ModelPack) -> String {
        switch pack {
        case .recognition: "Qwen3-ASR 0.6B"
        case .separation: tr("区分说话人")
        case .voice: tr("声纹")
        }
    }
    private var config: Configuration? { store.shelf?.config }
    private var tinySelected: Bool { config?.tinySelected == true && config?.asr.url.isEmpty == true }
    var body: some View {
        @Bindable var models = models
        Form {
            Section {
                LabeledContent(tr("系统转写"), value: models.systemReady ? tr("可用") : tr("不可用"))
                Toggle(tr("仅通过 Wi-Fi 下载"), isOn: $wifiOnly).disabled(models.running != nil)
            } footer: {
                if models.route?.usesSystemLanguage == true { Text(systemLanguageNotice) }
                else if tinySelected && config?.tinyReady != true {
                    if models.systemReady {
                        Text(tr("未下载语言包时，系统转写可离线备用。"))
                    } else {
                        Text(tr("系统转写不可用，请下载语言包。"))
                    }
                } else if LocalRoute.automatic(config?.language ?? "") {
                    if !models.downloaded.contains(.recognition) && config?.tinyReady != true {
                        Text(tr("自动检测语言需要下载转写模型。"))
                    }
                } else {
                    Text(tr("优先使用已安装的系统离线语音包。系统转写不可用时，使用已下载的转写模型。"))
                }
            }
            if let tierError {
                Section { Text(tierError).foregroundStyle(.red) }
            }
            if config?.tinyAvailable == true {
                Section {
                    LabeledContent(tr("轻量 · TinyASR"), value: tr("约 37–46 MB"))
                    if tinySelected {
                        LabeledContent(tr("状态"), value: tr("已启用"))
                    } else {
                        Button(tr("使用轻量转写")) { selectTiny() }
                            .disabled(models.running != nil || recorder.active)
                            .accessibilityIdentifier("select-tiny")
                    }
                    NavigationLink { LanguagePacksView() } label: {
                        LabeledContent(tr("语言包"), value: config?.tinyReady == true ? tr("已下载") : tr("未下载"))
                    }.accessibilityIdentifier("tiny-packs")
                } header: {
                    Text(tr("轻量 · 推荐"))
                } footer: {
                    Text(tr("按语言下载，内存占用低，支持离线字幕与转写。"))
                }
            }
            #if DEBUG && canImport(ActaVivaSpeech)
            if CommandLine.arguments.contains("-SpeechTest"), let config = store.shelf?.config {
                NavigationLink(tr("语音测试")) { SpeechTest(config: config) }
                    .disabled(recorder.active || models.running != nil)
            }
            #endif
            ForEach(ModelPack.allCases) { pack in
                Section {
                    let ready = models.downloaded.contains(pack)
                    let count = models.received[pack] ?? 0
                    let busy = models.running == pack
                    LabeledContent(title(pack), value: ByteCountFormatter.string(fromByteCount: pack.bytes, countStyle: .file))
                    if pack == .recognition && ready && config?.asr.url.isEmpty == true {
                        if !tinySelected {
                            LabeledContent(tr("状态"), value: tr("已启用"))
                        } else {
                            Button(tr("使用此模型")) { selectStandard() }
                                .disabled(models.running != nil || recorder.active)
                                .accessibilityIdentifier("select-qwen")
                        }
                    }
                    if busy || !ready && count > 0 {
                        ProgressView(value: Double(min(count, pack.bytes)), total: Double(pack.bytes))
                    }
                    if busy {
                        Button(tr("停止下载")) { models.stop() }
                    } else {
                        if !ready {
                            Button(count > 0 ? tr("继续下载") : tr("下载")) { models.install(pack, cellular: !wifiOnly) }
                                .disabled(models.running != nil).accessibilityIdentifier("download-" + pack.id)
                        }
                        if ready || count > 0 {
                            Button(tr("删除"), role: .destructive) { removing = pack }
                                .disabled(models.running != nil || recorder.active || store.shelf?.records.contains(where: \.busy) == true)
                        }
                    }
                } footer: {
                    if pack == .recognition { Text(tr("Core ML · 离线多语言转写，支持自动检测。")) }
                    if pack == .separation { Text(verbatim: "Pyannote Community-1 · Core ML") }
                    if pack == .voice { Text(verbatim: "WeSpeaker ResNet34 · Core ML") }
                }
            }
        }
        .navigationTitle(tr("本机转写"))
        .alert(models.failure ?? "", isPresented: shown($models.failure)) { Button(tr("确定")) {} }
        .confirmationDialog(tr("删除模型？"), isPresented: shown($removing), titleVisibility: .visible, presenting: removing) { pack in
            Button(tr("删除"), role: .destructive) { models.remove(pack) }
            Button(tr("取消"), role: .cancel) {}
        }
    }
    private func selectTiny() {
        Task {
            do {
                await OfflineHost.unload()
                try await store.configure("tinySelect", [String: String]())
                tierError = nil
            } catch { tierError = error.localizedDescription }
        }
    }
    private func selectStandard() {
        struct StopPreview: Encodable { let value = ""; let enabled = true }
        Task {
            do {
                let _: EmptyReply? = try? await Library.shared.call("tinyPreview", StopPreview())
                try await store.configure("asrSave", ["asr": Service(provider: "custom")])
                tierError = nil
            } catch { tierError = error.localizedDescription }
        }
    }
}
