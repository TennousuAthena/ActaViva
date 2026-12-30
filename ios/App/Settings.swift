import SwiftUI

struct SettingsView: View {
    var audioIDs: [String]?
    var models = false
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @AppStorage("appearance") private var appearance = "system"
    var body: some View {
        NavigationStack {
            Group {
                if models || audioIDs != nil { ModelsView(audioIDs: audioIDs) }
                else { menu }
            }
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { dismiss() } } }
        }.preferredColorScheme(appearance == "system" ? nil : appearance == "dark" ? .dark : .light)
    }
    @ScaledMetric(relativeTo: .body) private var iconColumn: CGFloat = 22
    private func sectionLabel(_ title: String, image: String) -> some View {
        HStack(spacing: 16) {
            Image(image).foregroundStyle(.tint).frame(width: iconColumn).accessibilityHidden(true)
            Text(title).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
        }
    }
    private var menu: some View {
        Form {
            if let config = store.shelf?.config {
                NavigationLink { GeneralView(config: config, close: { dismiss() }) } label: {
                    HStack(spacing: 12) {
                        Face(name: config.owner, owner: config.owner, size: 40)
                        VStack(alignment: .leading, spacing: 4) {
                            Text(config.owner).font(.heading)
                            Text(tr("通用")).font(.label).foregroundStyle(Color.dim)
                        }
                    }.padding(.vertical, 4)
                }
                Section {
                    NavigationLink { ModelsView() } label: { sectionLabel(tr("模型"), image: "Cpu") }.accessibilityIdentifier("model-settings")
                    NavigationLink { DictionaryView() } label: { sectionLabel(tr("词表"), image: "BookOpen") }
                    NavigationLink { CategoriesView() } label: { sectionLabel(tr("类型和标签"), image: "Category") }
                }
                NavigationLink { AboutView() } label: { sectionLabel(tr("关于"), image: "InfoCircle") }
            }
        }.navigationTitle(tr("设置"))
    }
}

private struct GeneralView: View {
    let close: () -> Void
    @Environment(LibraryStore.self) private var store
    @Environment(Recorder.self) private var recorder
    @Environment(\.openURL) private var openURL
    @AppStorage("appearance") private var appearance = "system"
    @State private var owner: String
    @State private var aliases: String
    @State private var confirm = false
    @State private var busy = false
    @State private var failure: String?
    @FocusState private var editing: Int?
    init(config: Configuration, close: @escaping () -> Void) {
        self.close = close
        _owner = State(initialValue: config.owner)
        _aliases = State(initialValue: config.aliases.joined(separator: ", "))
    }
    var body: some View {
        Form {
            Section {
                Picker(tr("外观"), selection: $appearance) {
                    Text(tr("跟随系统")).tag("system")
                    Text(tr("浅色")).tag("light")
                    Text(tr("深色")).tag("dark")
                }
                Button(tr("语言")) { if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) } }
                Toggle(tr("系统云备份"), isOn: Binding(get: { store.cloudBackup }, set: { on in
                    if on { confirm = true } else { backup(false) }
                }))
                Button(tr("新手引导")) { restartGuide() }.disabled(busy || recorder.active).accessibilityIdentifier("restart-guide")
            }
            Section {
                TextField(tr("名字"), text: $owner).focused($editing, equals: 1)
                TextField(tr("别名"), text: $aliases, axis: .vertical).focused($editing, equals: 2)
            } header: { Text(tr("我的名字")) } footer: { Text(tr("多个别名用逗号分隔。")) }
            if let failure { Text(failure).foregroundStyle(.red) }
        }.navigationTitle(tr("通用"))
        .onChange(of: editing) { was, _ in if was != nil { save() } }
        .onSubmit { editing = nil }
        .onDisappear { save() }
        .alert(tr("开启系统云备份？"), isPresented: $confirm) {
            Button(tr("开启")) { backup(true) }
            Button(tr("取消"), role: .cancel) {}
        } message: { Text(tr("录音和原文将包含在 Apple 的 iCloud 备份中。API Key 不会备份。")) }
    }
    private func restartGuide() {
        busy = true
        Task {
            defer { busy = false }
            do {
                let next: Guide = try await Library.shared.call("guide", ["enabled": true])
                store.pendingGuide = next
                close()
            } catch { failure = error.localizedDescription }
        }
    }
    private func backup(_ on: Bool) {
        do { try store.backup(on); failure = nil } catch { failure = error.localizedDescription }
    }
    private func save() {
        struct Profile: Encodable { let value: String; let values: [String] }
        let name = owner.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let config = store.shelf?.config, !name.isEmpty else { return }
        let other = spellings(aliases)
        guard name != config.owner || other != config.aliases else { return }
        Task {
            do { try await store.configure("owner", Profile(value: name, values: other)); failure = nil }
            catch { failure = error.localizedDescription }
        }
    }
}

func spellings(_ text: String) -> [String] {
    text.components(separatedBy: CharacterSet(charactersIn: ",，、\n")).map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
}

private struct AboutView: View {
    private struct Project: Decodable { let build: String; let development: Bool; let website, github: URL }
    @State private var project: Project?
    @State private var failure: String?
    var body: some View {
        Form {
            if let project {
                LabeledContent(tr("记得")) {
                    if project.development { Text(tr("开发版")).foregroundStyle(.orange) }
                    Text(tr("版本 {0}", project.build)).textSelection(.enabled)
                }
                Link(tr("官网"), destination: project.website)
                Link(destination: project.github) { Text(verbatim: "GitHub") }
            }
            if let failure { Text(failure).foregroundStyle(.red) }
            document(tr("隐私政策"), "privacy-policy")
            document(tr("许可"), "licenses")
        }.navigationTitle(tr("关于"))
        .task {
            do { project = try await Library.shared.call("project", [String: String]()) }
            catch { failure = error.localizedDescription }
        }
    }
    private func document(_ title: String, _ key: String) -> some View {
        NavigationLink(title) {
            ScrollView {
                let body = Bundle.main.localizedString(forKey: key, value: tr("无法读取文档"), table: nil)
                let sections = body.components(separatedBy: "\n\n")
                LazyVStack(alignment: .leading, spacing: 16) {
                    ForEach(sections.indices, id: \.self) { index in
                        let text = sections[index]
                        if text.hasPrefix("# ") { Text(text.dropFirst(2)).font(.title) }
                        else if text.hasPrefix("## ") { Text(text.dropFirst(3)).font(.heading) }
                        else { Text(text).font(.reading).lineSpacing(5) }
                    }
                }.textSelection(.enabled).padding(24)
            }.navigationTitle(title).navigationBarTitleDisplayMode(.inline)
        }
    }
}
