import SwiftUI

struct CategoriesView: View {
    @Environment(LibraryStore.self) private var store
    @State private var catalog = CatalogStore()
    @State private var editing: Editor?
    @State private var removing: Catalog.Kind?
    @State private var tag: Catalog.Tag?
    private struct Editor: Identifiable {
        let id = UUID()
        var kind: Catalog.Kind?
        var tag: Catalog.Tag?
    }
    private var kinds: [Catalog.Kind] { catalog.data?.kinds ?? [] }
    var body: some View {
        @Bindable var catalog = catalog
        List {
            Section(tr("类型@@标题")) {
                ForEach(kinds) { kind in
                    entry(kind.name, kind.count, kind.icon, kind.color) { editing = Editor(kind: kind) }
                        .contextMenu {
                            if kind.id != kinds.first?.id { Button { move(kind, -1) } label: { Label(tr("上移"), image: "ArrowUp") } }
                            if kind.id != kinds.last?.id { Button { move(kind, 1) } label: { Label(tr("下移"), image: "ArrowDown") } }
                            delete { removing = kind }
                        }.swipeActions { delete { removing = kind } }
                }
                Button { editing = Editor(kind: Catalog.Kind()) } label: { Label(tr("新类型"), image: "Add") }
            }
            Section(tr("标签")) {
                ForEach(catalog.data?.tags ?? []) { item in
                    entry(item.name, item.count, "tag", item.color) { editing = Editor(tag: item) }
                        .swipeActions { delete { tag = item } }.contextMenu { delete { tag = item } }
                }
                Button { editing = Editor(tag: Catalog.Tag()) } label: { Label(tr("新标签"), image: "Add") }
                    .disabled(store.shelf?.total == 0)
            }
        }.navigationTitle(tr("类型和标签"))
        .task { catalog.run("words", [String: String](), store) }
        .sheet(item: $editing) { item in CategoryEditor(catalog: catalog, kind: item.kind, tag: item.tag).recordingSheet() }
        .alert(tr("删除「{0}」？", tag?.name ?? ""), isPresented: shown($tag), presenting: tag) { item in
            Button(tr("删除"), role: .destructive) { catalog.run("dropTag", ["value": item.name], store) }
            Button(tr("取消"), role: .cancel) {}
        } message: { item in Text(tr("将从 {0} 条录音中移除", String(item.count))) }
        .confirmationDialog(tr("删除「{0}」？", removing?.name ?? ""), isPresented: shown($removing), titleVisibility: .visible, presenting: removing) { item in
            if item.count == 0 { Button(tr("删除"), role: .destructive) { drop(item, "auto") } }
            else {
                ForEach(kinds.filter { $0.id != item.id }) { kind in Button(kind.name) { drop(item, kind.id) } }
                Button(tr("由 AI 判断")) { drop(item, "auto") }
            }
            Button(tr("取消"), role: .cancel) {}
        } message: { item in if item.count > 0 { Text(tr("将 {0} 条录音改为", String(item.count))) } }
        .alert(catalog.failure ?? "", isPresented: shown($catalog.failure)) { Button(tr("确定"), role: .cancel) {} }
    }
    private func move(_ kind: Catalog.Kind, _ index: Int) {
        struct Move: Encodable { let id: String; let index: Int }
        catalog.run("moveKind", Move(id: kind.id, index: index), store)
    }
    private func drop(_ kind: Catalog.Kind, _ target: String) { catalog.run("dropKind", ["id": kind.id, "value": target], store) }
    private func delete(_ action: @escaping () -> Void) -> some View {
        Button(role: .destructive, action: action) { Label(tr("删除"), image: "Trash2") }
    }
    private func entry(_ name: String, _ count: Int, _ icon: String, _ color: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack {
                Image(icons.first { $0.0 == icon }?.1 ?? "Tag").foregroundStyle(colors.first { $0.0 == color }?.1 ?? .gray)
                Text(name).foregroundStyle(Color.ink)
                Spacer()
                Text(tr("{0} 条", String(count))).font(.label).foregroundStyle(Color.dim)
            }.contentShape(Rectangle())
        }
    }
}

private var icons: [(String, String, String)] { [
    ("users", "Users", tr("会议")), ("teacher", "Teacher", tr("课堂")), ("note", "Note", tr("速记")), ("call", "Call", tr("通话")),
    ("mic", "Microphone2", tr("访谈")), ("film", "Film", tr("视频")), ("podcast", "Podcast", tr("播客")), ("headphones", "Headphones", tr("收听")),
    ("chat", "ChatRound", tr("聊天")), ("book", "BookOpen", tr("读书")), ("pen", "Pen", tr("写作")), ("briefcase", "Briefcase", tr("工作")),
    ("bulb", "Bulb2", tr("想法")), ("code", "Code", tr("技术")), ("chart", "Chart", tr("数据")), ("flag", "Flag", tr("目标")),
    ("star", "Star", tr("重要")), ("heart", "Heart", tr("生活")), ("globe", "Globe", tr("外出")), ("folder", "Folder", tr("其他"))
] }
private var colors: [(String, Color, String)] { [
    ("blue", .blue, tr("蓝")), ("green", .green, tr("绿")), ("yellow", .yellow, tr("黄")), ("orange", .orange, tr("橙")), ("purple", .purple, tr("紫")),
    ("pink", .pink, tr("粉")), ("teal", .teal, tr("青")), ("red", .red, tr("红")), ("gray", .gray, tr("灰"))
] }

private struct CategoryEditor: View {
    let catalog: CatalogStore
    let kind: Catalog.Kind?
    let tag: Catalog.Tag?
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var icon = "folder"
    @State private var color = "gray"
    @State private var base = "other"
    @State private var hint = ""
    @State private var target = ""
    @State private var recordings: [Recording] = []
    @State private var merge = false
    @State private var initialized = false
    @State private var failure: String?
    private var value: String {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard tag != nil else { return trimmed }
        return trimmed.drop(while: { "#＃".contains($0) }).split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
    }
    var body: some View {
        NavigationStack {
            Form {
                TextField(kind == nil ? tr("标签名") : tr("类型名称"), text: $name)
                if let kind {
                    if !kind.built_in {
                        Picker(tr("纪要格式"), selection: $base) {
                            Text(tr("通用格式")).tag("other")
                            Text(tr("{0}格式", tr("会议"))).tag("meeting")
                            Text(tr("{0}格式", tr("课堂"))).tag("lecture")
                            Text(tr("{0}格式", tr("速记"))).tag("memo")
                            Text(tr("{0}格式", tr("访谈"))).tag("interview")
                            Text(tr("{0}格式", tr("通话"))).tag("call")
                            Text(tr("视频格式")).tag("media")
                        }
                    }
                    TextField(tr("纪要要求"), text: $hint, axis: .vertical)
                } else if tag?.name == "" {
                    Picker(tr("录音"), selection: $target) {
                        Text(tr("选择录音")).tag("")
                        ForEach(recordings) { record in Text(record.title).tag(record.id) }
                    }.pickerStyle(.navigationLink)
                }
                Section(kind == nil ? tr("颜色") : tr("图标和颜色")) {
                    LazyVGrid(columns: Array(repeating: GridItem(.flexible(minimum: 44), spacing: 0), count: 5)) {
                        if kind != nil {
                            ForEach(icons, id: \.0) { key, image, label in
                                Button { icon = key } label: { Image(image).frame(width: 44, height: 44) }
                                    .foregroundStyle(icon == key ? Color.accent : Color.dim).accessibilityLabel(label).accessibilityAddTraits(icon == key ? .isSelected : [])
                            }
                        }
                        ForEach(colors, id: \.0) { key, tint, label in
                            Button { color = key } label: {
                                Circle().fill(tint).frame(width: 22, height: 22).overlay { if color == key { Circle().strokeBorder(Color.page, lineWidth: 3).padding(2) } }.frame(width: 44, height: 44)
                            }.accessibilityLabel(label).accessibilityAddTraits(color == key ? .isSelected : [])
                        }
                    }.buttonStyle(.borderless)
                }
                if let failure { Text(failure).foregroundStyle(.red) }
            }.navigationTitle(kind == nil ? tr("标签@@按钮") : tr("类型"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button(tr("保存")) {
                        if let tag, tag.name != value, catalog.data?.tags.contains(where: { $0.name == value }) == true { merge = true }
                        else { save() }
                    }.disabled(value.isEmpty || value.count > 12 || (tag?.name == "" && target.isEmpty))
                }
            }
            .alert(tr("将「{0}」合并到「{1}」？", tag?.name ?? "", value), isPresented: $merge) {
                Button(tr("合并")) { save() }; Button(tr("取消"), role: .cancel) {}
            }
            .task {
                guard !initialized else { return }
                initialized = true
                name = kind?.name ?? tag?.name ?? ""; color = kind?.color ?? tag?.color ?? "blue"
                if let kind { base = kind.base; hint = kind.hint; icon = kind.icon }
                if tag?.name == "" {
                    do {
                        let shelf: Shelf = try await Library.shared.call("open", [String: String]())
                        recordings = shelf.records
                    } catch { failure = error.localizedDescription }
                }
            }
        }
    }
    private func save() {
        Task {
            do {
                if let kind {
                    let add = kind.id.isEmpty
                    try await catalog.change(add ? "addKind" : "updateKind", ["id": add ? base : kind.id, "folder": base, "value": value, "was": hint, "icon": icon, "color": color], store)
                } else if let tag {
                    if tag.name.isEmpty { try await catalog.change("addTag", ["id": target, "value": value], store) }
                    else if tag.name != value { try await catalog.change("renameTag", ["was": tag.name, "value": value], store) }
                    try await catalog.change("tagColor", ["id": value, "value": color], store)
                }
                dismiss()
            } catch { failure = error.localizedDescription }
        }
    }
}
