import SwiftUI

var systemLanguageNotice: String { tr("当前按系统语言转写。下载转写模型后可自动检测语言。") }

struct Configuration: Decodable {
    let owner, language: String
    struct Language: Decodable, Identifiable { let id, name: String }
    let languages: [Language]
    let languageSupport: LanguageSupport
    let systemLocale: String?
    let tinyAvailable, tinySelected, tinyReady: Bool?
    let hub: String?
    let aliases: [String]
    let services, presets, asrPresets: [Service]
    let asr, ask, llm, insight: Service
    let backup: Bool
    let privacy: Privacy
    let uses: [String: String]
}
struct LanguageSupport: Decodable { let note: String? }
struct Privacy: Codable, Equatable {
    let local: Bool
    let text: String
    let warning: String?
}
struct Reach: Codable, Equatable {
    let host, location: String
    let plain: Bool
    enum CodingKeys: String, CodingKey { case host, location = "where", plain }
    func recipient(_ audio: Bool) -> String {
        switch location {
        case "here": return tr("本机接口 · {0}", host)
        case "invalid": return tr("地址无效")
        case "relay": return audio ? tr("录音会经 {0} 上传", host) : tr("原文和纪要会经 {0} 上传", host)
        default: return audio ? tr("录音会上传至 {0}", host) : tr("原文和纪要会发送至 {0}", host)
        }
    }
}
struct Service: Codable, Equatable {
    var id, provider, title, name, maker, api, key, consent, destinations, effort: String?
    var url = ""
    var model = ""
    var saved = false
    var clear: Bool?
    var reach: Reach?
    var privacy: Privacy?
    var headline: String { title ?? tr("自定义") }
}
struct NetworkHelp: View {
    @Environment(\.openURL) private var openURL
    var body: some View {
        Text(tr("若本地网络访问已关闭，请在系统设置中打开「本地网络」。")).font(.label)
        Button(tr("系统设置")) { if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) } }
    }
}
func shown<T: Sendable>(_ value: Binding<T?>) -> Binding<Bool> {
    Binding(get: { value.wrappedValue != nil }, set: { if !$0 { value.wrappedValue = nil } })
}

struct ModelsView: View {
    var audioIDs: [String]?
    @Environment(LibraryStore.self) private var store
    @State private var editing: Editor?
    @State private var removing: Service?
    @State private var process: Batch?
    @State private var failure: String?
    @State private var confirmBackup = false
    private struct Editor: Identifiable {
        let id = UUID()
        let audio: Bool
        var service: Service?
    }
    struct Batch: Encodable {
        let values: [String]
        let value, host: String
        let notes: Service
        let plain: Bool
        var message: String {
            var parts = [value == "offline" ? tr("将在本机转写 {0} 条录音。", String(values.count)) : tr("将把 {0} 条录音发送至 {1} 转写。", String(values.count), host)]
            if let target = notes.destinations ?? notes.reach?.host, !target.isEmpty {
                if notes.destinations != nil { parts.append(tr("自动切换已开启，生成纪要时原文可能发送至 {0}。", target)) }
                else { parts.append(tr("转写后，原文将发送至 {0} 生成纪要。", target)) }
            }
            if plain || notes.privacy?.warning != nil { parts.append(tr("连接未加密")) }
            return parts.joined(separator: "\n")
        }
        enum CodingKeys: String, CodingKey { case values, value, notes = "llm" }
    }
    private struct Move: Encodable { let id: String; let index: Int }
    private var waiting: [String] {
        let all = store.shelf?.audioOnly ?? []
        if let audioIDs { return audioIDs.filter(all.contains) }
        return all
    }
    var body: some View {
        Form {
            if let failure { Text(failure).foregroundStyle(.red) }
            if let config = store.shelf?.config {
                if (config.backup || config.privacy.local) && !config.privacy.text.isEmpty {
                    Text(config.privacy.text).foregroundStyle(config.privacy.local ? Color.green : Color.dim)
                }
                audioSection(config)
                Section(tr("大模型")) {
                    ForEach(config.services.indices, id: \.self) { index in
                        let item = config.services[index]
                        HStack {
                            serviceButton(item, audio: false, primary: index == 0 && config.services.count > 1)
                            Menu {
                                if index != 0 { Button(tr("设为默认")) { change("llmDefault", ["id": item.id]) } }
                                if index > 1 { Button { move(item, -1) } label: { Label(tr("上移"), image: "ArrowUp") } }
                                if index > 0 && index < config.services.count - 1 { Button { move(item, 1) } label: { Label(tr("下移"), image: "ArrowDown") } }
                                Button(role: .destructive) { removing = item } label: { Label(tr("移除"), image: "Trash2") }
                            } label: { Label(tr("更多"), image: "More").labelStyle(.iconOnly).frame(width: 36, height: 44) }
                        }.buttonStyle(.borderless)
                    }
                    Button { editing = Editor(audio: false) } label: { Label(tr("添加大模型"), image: "Add") }.accessibilityIdentifier("add-chat")
                }
                if config.services.count > 1 {
                    Section {
                        usage(config, "notes", tr("纪要"))
                        usage(config, "ask", tr("问答"))
                        usage(config, "insight", tr("洞察"))
                        Toggle(tr("自动切换"), isOn: Binding(get: { config.backup }, set: { on in
                            if on { confirmBackup = true } else { change("llmBackup", ["enabled": false]) }
                        }))
                    } footer: { Text(tr("服务不可用时依次改用其他服务，文字也会发送给它们。")) }
                }
            }
        }
        .navigationTitle(tr("模型"))
        .sheet(item: $editing) { choice in ModelEditor(audio: choice.audio, original: choice.service).recordingSheet() }
        .alert(tr("移除「{0}」？", removing?.headline ?? ""), isPresented: shown($removing), presenting: removing) { service in
            Button(tr("移除"), role: .destructive) {
                if service.id == nil { change("asrSave", ["asr": Service(provider: "custom")]) }
                else { change("llmDrop", ["id": service.id]) }
            }
            Button(tr("取消"), role: .cancel) {}
        } message: { _ in Text(tr("此服务的 API Key 将一并删除。")) }
        .alert(tr("自动切换"), isPresented: $confirmBackup) {
            Button(tr("开启")) { change("llmBackup", ["enabled": true]) }
            Button(tr("取消"), role: .cancel) {}
        } message: { Text(tr("服务不可用时依次改用其他服务，文字也会发送给它们。")) }
        .alert(tr("处理录音"), isPresented: shown($process), presenting: process) { batch in
            Button(tr("处理")) {
                Task {
                    do {
                        guard store.shelf?.config.llm == batch.notes else { throw Library.Failure(message: tr("设置已变化，请重试")) }
                        let _: Int = try await Library.shared.call("processAudio", batch)
                        store.changed(.init(name: "library", id: ""))
                    } catch { failure = error.localizedDescription }
                }
            }
            Button(tr("取消"), role: .cancel) {}
        } message: { batch in Text(batch.message) }
    }
    private func audioSection(_ config: Configuration) -> some View {
        let tiny = config.tinyAvailable == true && config.tinySelected == true && config.asr.url.isEmpty
        return Section(tr("转写@@标题")) {
            if let models = store.models {
                NavigationLink { DownloadsView(models: models) } label: {
                    let status = tiny
                        ? (config.tinyReady == true ? tr("轻量") : (models.route != nil ? tr("系统转写") : tr("未下载")))
                        : (models.route == nil ? tr("不可用") : tr("可用"))
                    LabeledContent(tr("本机转写"), value: status)
                }.accessibilityIdentifier("offline-models")
                if models.route?.usesSystemLanguage == true {
                    Text(systemLanguageNotice).font(.label).foregroundStyle(.secondary)
                }
            }
            if tiny {
                NavigationLink { LanguagePacksView() } label: {
                    LabeledContent(tr("语言包"), value: config.tinyReady == true ? tr("已下载") : tr("未下载"))
                }.accessibilityIdentifier("language-packs")
            }
            if config.asr.url.isEmpty { Button(tr("选择服务")) { editing = Editor(audio: true) }.accessibilityIdentifier("add-asr") }
            else {
                serviceButton(config.asr, audio: true)
                Button(tr("移除转写服务"), role: .destructive) { removing = config.asr }
            }
            Picker(tr("识别语言"), selection: Binding(get: { config.language }, set: { change("recordingLanguage", ["value": $0]) })) {
                ForEach(config.languages) { option in Text(option.name).tag(option.id) }
                if !config.languages.contains(where: { $0.id == config.language }) { Text(config.language).tag(config.language) }
            }.pickerStyle(.navigationLink).accessibilityIdentifier("recognition-language")
            if let note = config.languageSupport.note { Text(note).font(.label).foregroundStyle(.secondary) }
            if !waiting.isEmpty, config.asr.url.isEmpty, (config.tinyReady == true || store.models?.route != nil) {
                Button(tr("处理 {0} 条录音", String(waiting.count))) {
                    process = Batch(values: waiting, value: "offline", host: "", notes: config.llm, plain: false)
                }
            } else if !waiting.isEmpty, let scope = config.asr.consent, !scope.isEmpty, let reach = config.asr.reach {
                Button(tr("处理 {0} 条录音", String(waiting.count))) { process = Batch(values: waiting, value: scope, host: reach.host, notes: config.llm, plain: reach.plain) }
                if let privacy = config.llm.privacy { Text(privacy.text).font(.label).foregroundStyle(.secondary) }
            }
        }
    }
    private func serviceButton(_ service: Service, audio: Bool, primary: Bool = false) -> some View {
        Button { editing = Editor(audio: audio, service: service) } label: {
            VStack(alignment: .leading, spacing: 4) {
                Text(primary ? tr("默认（{0}）", service.headline) : service.headline).font(.name)
                Text(service.model).font(.label).foregroundStyle(Color.dim)
                if let reach = service.reach {
                    if !audio && reach.location == "relay" { Text(tr("文字会转发至云端")).font(.label) }
                    Text(service.consent == nil ? tr("待确认") : reach.recipient(audio)).font(.label).foregroundStyle(Color.dim)
                    if reach.plain { Text(tr("连接未加密")).font(.label).foregroundStyle(.red) }
                }
            }.multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
        }.foregroundStyle(Color.ink).accessibilityIdentifier(audio ? "asr-service" : "chat-service")
    }
    private func usage(_ config: Configuration, _ use: String, _ label: String) -> some View {
        Picker(label, selection: Binding(get: { config.uses[use] ?? "" }, set: { change("llmUse", ["value": use, "id": $0]) })) {
            Text(tr("默认")).tag("")
            ForEach(config.services, id: \.id) { service in Text(tr("{0} · {1}", service.headline, service.model)).tag(service.id ?? "") }
        }
    }
    private func move(_ service: Service, _ delta: Int) { change("llmMove", Move(id: service.id ?? "", index: delta)) }
    private func change(_ method: String, _ args: some Encodable & Sendable) {
        Task {
            do { try await store.configure(method, args); failure = nil }
            catch { failure = error.localizedDescription }
        }
    }
}
