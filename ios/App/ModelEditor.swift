import SwiftUI

struct ModelEditor: View {
    let audio: Bool
    let original: Service?
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var draft = Service()
    @State private var notice: Notice?
    @State private var error: String?
    @State private var hints: Hints?
    @State private var tested = false
    @State private var busy: Task<Void, Never>?
    @State private var choices: [Model] = []
    @State private var choosing = false
    @State private var listFailure: String?
    @State private var confirm = false
    @State private var force = false
    @State private var listing = false
    @State private var query = ""
    @FocusState private var addressFocused: Bool
    private struct Hints: Decodable {
        let guesses: [String]
        let host, keyPage: String
        let needKey: Bool
        let manualASR: Bool?
        let languageSupport: LanguageSupport?
    }
    private var missingKey: Bool {
        hints?.needKey == true && !draft.saved && (draft.key ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
    private var mismatch: Bool { !(hints?.guesses.isEmpty ?? true) }
    private struct Notice: Decodable { let scope: String; let reach: Reach }
    private struct Model: Decodable, Identifiable { let id: String; let reach: Reach? }
    private struct Request: Encodable { let value: String; let asr, llm: Service?; let disableSystem = true }
    private var prefix: String { audio ? "asr" : "llm" }
    private var presets: [Service] {
        guard let c = store.shelf?.config else { return [] }
        return audio ? c.asrPresets : c.presets
    }
    private var custom: Bool { draft.provider == "custom" }
    private var needsConsent: Bool { original?.consent != notice?.scope || original == nil }
    private var valid: Bool { !missingKey && !mismatch && notice?.scope.isEmpty == false && !draft.model.isEmpty && !draft.url.isEmpty }
    private var accessDetails: String {
        guard let reach = notice?.reach else { return "" }
        let detail = audio ? tr("转写服务会收到整段录音。") : tr("生成纪要、问答和洞察时，模型会接收相关原文和纪要。")
        let access = reach.location == "device" ? tr("能管理该设备的人可以读取这些内容。") : reach.location == "here" ? (audio ? tr("如果它会转发到其他服务，录音也会上传，对方可以读取。") : tr("如果此服务转发文字，接收方也可以读取。")) : tr("服务方可以读取这些内容。")
        return [detail, access].joined(separator: "\n")
    }
    private var disclosure: String {
        guard let reach = notice?.reach else { return "" }
        return [reach.recipient(audio), accessDetails, reach.plain ? tr("连接未加密，同一网络中的其他人也可能看到。") : ""].filter { !$0.isEmpty }.joined(separator: "\n")
    }
    var body: some View {
        NavigationStack {
            Form {
                if draft.provider == nil || choosing {
                    providers
                } else {
                    Button { busy?.cancel(); choosing = true } label: {
                        LabeledContent(tr("选择服务"), value: custom ? tr("自定义") : draft.headline)
                    }.accessibilityIdentifier("change-provider")
                    connection
                    if !audio, notice?.reach.location == "relay" { Text(tr("文字会转发至云端")) }
                    if let notice, notice.reach.location != "invalid" {
                        Section(tr("使用范围")) {
                            DisclosureGroup {
                                Text(accessDetails).font(.label).foregroundStyle(Color.dim)
                            } label: { Text(notice.reach.recipient(audio)).font(.reading) }
                            if notice.reach.plain { Text(tr("连接未加密，同一网络中的其他人也可能看到。")).foregroundStyle(.red) }
                        }
                    }
                    if notice?.reach.location == "invalid" && !draft.url.isEmpty && !addressFocused {
                        Text(tr("地址无效")).foregroundStyle(.red)
                    }
                    Section {
                        if let error {
                            Text(error).foregroundStyle(.red).textSelection(.enabled)
                            if notice?.reach.location == "device" { NetworkHelp() }
                        }
                        if let busy { ProgressView(); Button(tr("停止")) { busy.cancel() } }
                        else {
                            Button(tested ? tr("测试通过") : tr("测试")) { perform(.test) }.disabled(!valid)
                            if force { Button(tr("仍然保存")) { save() }.disabled(!valid) }
                        }
                    }
                }
            }
            .scrollDismissesKeyboard(.immediately)
            .navigationTitle(audio ? tr("转写@@标题") : tr("大模型")).navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button(tr("保存")) { save() }.disabled(!valid || busy != nil || force || choosing) }
            }
            .alert(tr("使用范围"), isPresented: $confirm) {
                Button(original == nil ? tr("同意并添加") : tr("同意并保存")) { perform(.save) }
                Button(tr("取消"), role: .cancel) {}
            } message: { Text(disclosure) }
            .task(id: draft) {
                notice = nil; hints = nil; tested = false; error = nil; listFailure = nil; force = false
                busy?.cancel()
                guard draft.provider != nil else { return }
                do {
                    let input = request(draft)
                    let info: Hints = try await Library.shared.call("modelHints", input)
                    try Task.checkCancellation()
                    hints = info
                    let result: Notice = try await Library.shared.call("modelNotice", input)
                    try Task.checkCancellation()
                    notice = result
                } catch { if !Task.isCancelled { self.error = error.localizedDescription } }
            }
            .onAppear { if draft.provider == nil, let original { draft = original } }
            .onChange(of: draft.key) { choices = [] }
            .onChange(of: draft.api) { choices = [] }
            .onChange(of: draft.saved) { choices = [] }
            .onDisappear { busy?.cancel() }
            .sheet(isPresented: $listing) {
                NavigationStack {
                    List(choices.filter { query.isEmpty || $0.id.localizedCaseInsensitiveContains(query) }) { model in
                        Button { draft.model = model.id; listing = false } label: {
                            VStack(alignment: .leading, spacing: 4) {
                                Text(model.id)
                                if model.reach?.location == "relay" { Text(tr("文字会转发至云端")).font(.label).foregroundStyle(Color.dim) }
                            }
                        }.accessibilityIdentifier("choice-" + model.id)
                    }.searchable(text: $query, prompt: tr("搜索")).navigationTitle(tr("模型"))
                        .toolbar { ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { listing = false } } }
                }.recordingSheet()
            }
        }
    }
    private var providers: some View {
        Section(tr("选择服务")) {
            ForEach(presets, id: \.provider) { preset in
                Button { select(preset.provider ?? "") } label: {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(preset.headline).foregroundStyle(Color.ink)
                        Text(preset.reach?.location == "relay" ? tr("文字会转发至云端") : preset.maker ?? tr("云端"))
                            .font(.label).foregroundStyle(Color.dim)
                    }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
                }.accessibilityIdentifier("provider-" + (preset.provider ?? ""))
            }
            Button { select("custom") } label: {
                VStack(alignment: .leading, spacing: 4) {
                    Text(tr("自定义")).foregroundStyle(Color.ink)
                    if !audio {
                        Text(custom && notice?.reach.location == "relay" ? tr("文字会转发至云端") : tr("兼容 OpenAI 或 Anthropic 接口"))
                            .font(.label).foregroundStyle(Color.dim)
                    }
                }
            }.accessibilityIdentifier("provider-custom")
        }
    }
    private var connection: some View {
        Section(tr("连接")) {
            if custom {
                if !audio { TextField(tr("名称"), text: Binding(get: { draft.name ?? "" }, set: { draft.name = $0 })) }
                TextField(tr("地址"), text: Binding(get: { draft.url }, set: { text in
                    if draft.url != text { draft.key = nil; draft.saved = false; draft.clear = true; choices = [] }
                    draft.url = text
                })).keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled().accessibilityIdentifier("address")
                    .focused($addressFocused)
                    .onChange(of: addressFocused) { was, focused in
                        guard was, !focused, original?.url != draft.url else { return }
                        let text = draft.url.trimmingCharacters(in: .whitespacesAndNewlines)
                        guard !text.isEmpty else { return }
                        let url = text.contains("://") ? text : "https://" + text
                        guard var base = URLComponents(string: url), base.host != nil else { return }
                        if base.path.isEmpty || base.path == "/" { base.path = "/v1" }
                        if let normalized = base.string { draft.url = normalized }
                    }
                if !audio {
                    Picker(tr("接口格式"), selection: Binding(get: { draft.api ?? "" }, set: { draft.api = $0 })) {
                        Text(verbatim: "OpenAI").tag("")
                        Text(verbatim: "Anthropic").tag("anthropic")
                    }
                }
            }
            SecureField(draft.saved ? "••••••••" : tr("粘贴 API Key"), text: Binding(get: { draft.key ?? "" }, set: { draft.key = $0 }))
                .textInputAutocapitalization(.never).autocorrectionDisabled()
            if let hints {
                if !hints.guesses.isEmpty {
                    Text(tr("此 Key 可能属于")).foregroundStyle(.red)
                    ForEach(hints.guesses, id: \.self) { id in
                        if let preset = presets.first(where: { $0.provider == id }) {
                            Button(preset.headline) { let key = draft.key; select(id); draft.key = key }
                        } else { Text(id) }
                    }
                } else if custom, let preset = presets.first(where: { $0.provider == hints.host }) {
                    LabeledContent(tr("此地址属于"), value: preset.headline)
                }
                if !hints.keyPage.isEmpty, let url = URL(string: hints.keyPage) { Link(tr("获取"), destination: url) }
            }
            if draft.saved { Button(tr("清除 API Key"), role: .destructive) { draft.saved = false; draft.key = nil; draft.clear = true } }
            TextField(tr("输入模型名"), text: $draft.model).submitLabel(.done).textInputAutocapitalization(.never).autocorrectionDisabled().accessibilityIdentifier("model")
            if let note = hints?.languageSupport?.note { Text(note).font(.label).foregroundStyle(.secondary) }
            if missingKey { Text(tr("请填写 API Key")).foregroundStyle(.secondary).accessibilityIdentifier("no-key") }
            if hints?.manualASR == true {
                Text(tr("此服务未提供模型列表")).foregroundStyle(.secondary)
            } else {
                if !choices.isEmpty { Button(tr("选择模型")) { query = ""; listing = true } }
                if let listFailure {
                    Text(listFailure).foregroundStyle(.red).accessibilityIdentifier("catalog-error")
                    if notice?.reach.location == "device" { NetworkHelp() }
                }
                Button(listFailure == nil ? tr("获取模型列表") : tr("重试")) { perform(.list) }
                    .disabled(missingKey || draft.url.isEmpty || hints == nil || busy != nil || mismatch)
                    .accessibilityIdentifier("fetch-models")
            }
        }
    }
    private func save() {
        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        if needsConsent { confirm = true } else { perform(.save) }
    }
    private func select(_ provider: String) {
        choosing = false
        guard provider != draft.provider else { return }
        draft = presets.first { $0.provider == provider } ?? Service(provider: provider.isEmpty ? nil : provider)
        draft.id = original?.id
        choices = []
    }
    private func request(_ service: Service) -> Request {
        Request(value: prefix, asr: audio ? service : nil, llm: audio ? nil : service)
    }
    private enum Operation { case save, test, list }
    private func perform(_ operation: Operation) {
        guard busy == nil, !mismatch else { return }
        var service = draft
        service.consent = notice?.scope
        let args = request(service)
        error = nil
        if operation == .list { choices = []; listFailure = nil }
        let submitted = draft
        busy = Task {
            defer { busy = nil }
            do {
                if operation == .list {
                    let models: [Model] = try await Library.shared.call(prefix + "List", args)
                    try Task.checkCancellation()
                    guard draft == submitted else { return }
                    guard !models.isEmpty else { throw Library.Failure(message: tr("未找到模型")) }
                    choices = models; query = ""; listing = true
                    return
                }
                if operation == .test || (!tested && !force && (needsConsent || draft.key != nil || draft.clear == true)) {
                    do {
                        let _: Bool = try await Library.shared.call(prefix + "Test", args)
                        try Task.checkCancellation()
                        tested = true; force = false
                    } catch { if !Task.isCancelled { tested = false; force = true }; throw error }
                }
                if operation == .save {
                    try Task.checkCancellation()
                    guard service.url == draft.url, service.model == draft.model, service.key == draft.key else { return }
                    try await store.configure(prefix + "Save", args)
                    dismiss()
                }
            } catch {
                guard !Task.isCancelled, draft == submitted else { return }
                if operation == .list { listFailure = error.localizedDescription }
                else { self.error = error.localizedDescription }
            }
        }
    }
}
