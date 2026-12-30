import SwiftUI

struct Catalog: Decodable {
    struct Word: Codable, Identifiable {
        var word = ""
        var note = ""
        var heard: [String]?
        var source: String?
        var fixes: Int?
        var used_at, updated_at: String?
        var id: String { word }
    }
    struct Kind: Decodable, Identifiable {
        var id = ""
        var name = ""
        var hint = ""
        var base = "other"
        var icon = "folder"
        var color = "gray"
        var count = 0
        var built_in = false
    }
    struct Tag: Decodable, Identifiable {
        var name = ""
        var color = "blue"
        var count = 0
        var id: String { name }
    }
    let kinds: [Kind]
    let tags: [Tag]
    let words: [Word]
    let hits: [String: Int]
    let autofix: Bool
    let removed: Word?
    let corrections: [Int]?
}

@MainActor @Observable final class CatalogStore {
    var data: Catalog?
    var failure: String?
    func change(_ method: String, _ args: some Encodable & Sendable, _ store: LibraryStore) async throws {
        let result: Catalog = try await Library.shared.call(method, args)
        data = result
        if method != "words" { store.changed(.init(name: "library", id: "")) }
    }
    func run(_ method: String, _ args: some Encodable & Sendable, _ store: LibraryStore) {
        Task { do { try await change(method, args, store) } catch { failure = error.localizedDescription } }
    }
}

struct DictionaryView: View {
    @State private var catalog = CatalogStore()
    @Environment(LibraryStore.self) private var store
    @State private var editing: Catalog.Word?
    @State private var apply: Catalog.Word?
    @State private var drop: Catalog.Word?
    @State private var undo: Undo?
    @State private var search = ""
    @State private var importing = false
    private enum Undo { case restore(Catalog.Word), revert([Int]), paste(Int) }
    private var items: [Catalog.Word] { catalog.data?.words ?? [] }
    var body: some View {
        @Bindable var catalog = catalog
        Group {
            if items.count > 12 { list.searchable(text: $search, prompt: tr("搜索词表")) } else { list }
        }
        .navigationTitle(tr("词表"))
        .toolbar {
            Button { importing = true } label: { Label(tr("粘贴导入"), image: "DocumentText") }
            Button { editing = Catalog.Word() } label: { Label(tr("添加词条"), image: "Add") }
        }
        .sheet(item: $editing) { word in WordEditor(original: word, catalog: catalog).recordingSheet() }
        .sheet(isPresented: $importing) { WordImport(catalog: catalog) { undo = .paste($0) }.recordingSheet() }
        .alert(tr("更正录音库中的 {0} 处？", String(catalog.data?.hits[apply?.word ?? ""] ?? 0)), isPresented: shown($apply), presenting: apply) { item in
            Button(tr("更正")) { update("applyWord", item) }
            Button(tr("取消"), role: .cancel) {}
        } message: { _ in Text(tr("可撤销")) }
        .alert(tr("删除「{0}」？", drop?.word ?? ""), isPresented: shown($drop), presenting: drop) { item in
            Button(tr("删除"), role: .destructive) { update("dropWord", item) }
            Button(tr("取消"), role: .cancel) {}
        } message: { _ in Text(tr("可撤销")) }
        .alert(catalog.failure ?? "", isPresented: shown($catalog.failure)) { Button(tr("确定"), role: .cancel) {} }
        .task { catalog.run("words", [String: String](), store) }
    }
    private var list: some View {
        List {
            if let data = catalog.data {
                Toggle(tr("按词表自动更正新录音"), isOn: Binding(get: { data.autofix }, set: { catalog.run("autofix", ["enabled": $0], store) }))
                if let undo { Button { undoAction(undo) } label: { Label(tr("撤销"), image: "Undo") } }
                if items.isEmpty { Text(tr("暂无词条")).foregroundStyle(.secondary) }
                ForEach(items.filter { search.isEmpty || [$0.word, $0.note].joined().localizedCaseInsensitiveContains(search) || ($0.heard ?? []).joined().localizedCaseInsensitiveContains(search) }) { item in
                    VStack(alignment: .leading, spacing: 6) {
                        Button { editing = item } label: {
                            VStack(alignment: .leading, spacing: 6) {
                                Text(item.word).font(.name)
                                if !item.note.isEmpty { Text(item.note).font(.reading) }
                                if let heard = item.heard, !heard.isEmpty { Text(heard.joined(separator: ", ")).font(.label).foregroundStyle(Color.dim) }
                                Text(tr("{0} · {1}", item.source == "learned" ? tr("更正时添加") : tr("手动添加"), (item.fixes ?? 0) == 0 ? tr("尚未使用") : tr("已更正 {0} 处", String(item.fixes ?? 0)))).font(.label).foregroundStyle(Color.dim)
                            }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
                        }.buttonStyle(.plain)
                        if let count = data.hits[item.word], count > 0 { Button(tr("更正 {0} 处", String(count))) { apply = item }.buttonStyle(.borderless) }
                    }.swipeActions { Button(tr("删除"), role: .destructive) { drop = item } }
                }
            }
        }
    }
    private func update(_ method: String, _ item: Catalog.Word) {
        Task {
            do {
                try await catalog.change(method, ["value": item.word], store)
                if method == "dropWord" { undo = .restore(catalog.data?.removed ?? item) }
                else if let ids = catalog.data?.corrections, !ids.isEmpty { undo = .revert(ids) }
            } catch { catalog.failure = error.localizedDescription }
        }
    }
    private func undoAction(_ action: Undo) {
        Task {
            do {
                switch action {
                case .paste(let index): try await catalog.change("undoPaste", ["index": index], store)
                case .restore(let item): try await catalog.change("restoreWord", ["word": item], store)
                case .revert(let ids): try await catalog.change("undoWords", ["corrections": ids], store)
                }
                undo = nil
            } catch { catalog.failure = error.localizedDescription }
        }
    }
}

private struct WordEditor: View {
    let original: Catalog.Word
    let catalog: CatalogStore
    @Environment(\.dismiss) private var dismiss
    @Environment(LibraryStore.self) private var store
    @State private var word = ""
    @State private var note = ""
    @State private var heard = ""
    @State private var error: String?
    @State private var conflict: String?
    @State private var assignments: [String: [String]] = [:]
    var body: some View {
        NavigationStack {
            Form {
                TextField(tr("修改写法"), text: $word)
                TextField(tr("说明"), text: $note, axis: .vertical)
                TextField(tr("误识写法…"), text: $heard, axis: .vertical)
                if let error { Text(error).foregroundStyle(.red) }
            }.navigationTitle(original.word.isEmpty ? tr("添加词条") : tr("修改写法"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button(tr("保存")) { check() }.disabled(word.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) }
            }
            .alert(tr("“{0}”已归入", conflict ?? ""), isPresented: shown($conflict)) {
                Button(tr("移到 {0}", word)) { save(true) }
                Button(tr("同时保留")) { save(false) }
                Button(tr("取消"), role: .cancel) {}
            } message: { Text(Set(assignments.values.joined()).sorted().joined(separator: ", ")) }
            .onAppear { word = original.word; note = original.note; heard = original.heard?.joined(separator: ", ") ?? "" }
        }
    }
    private func check() {
        let new = Set(spellings(heard)).subtracting(original.heard ?? [])
        assignments = [:]
        for owner in catalog.data?.words ?? [] where owner.word != original.word {
            for form in new.intersection(owner.heard ?? []) { assignments[form, default: []].append(owner.word) }
        }
        if assignments.isEmpty { save(false) }
        else { conflict = assignments.keys.sorted().joined(separator: ", ") }
    }
    private func save(_ move: Bool) {
        struct Edit: Encodable { let word: Catalog.Word; let was, value, note: String; let values: [String]; let moveHeard: [String: [String]] }
        let add = original.word.isEmpty
        let args = Edit(word: original, was: add ? note : original.word, value: word, note: note, values: spellings(heard), moveHeard: move ? assignments : [:])
        Task {
            do { try await catalog.change(add ? "addWord" : "updateWord", args, store); dismiss() }
            catch { self.error = error.localizedDescription }
        }
    }
}

private struct WordImport: View {
    let catalog: CatalogStore
    let applied: (Int) -> Void
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    private struct Preview: Decodable { let added, updated: Int; let skipped: [Int]?; let undo: Int? }
    private struct Request: Encodable { let value: String; let enabled: Bool }
    @State private var text = ""
    @State private var preview: Preview?
    @State private var error: String?
    @State private var importing = false
    var body: some View {
        NavigationStack {
            Form {
                Section(tr("词 = 误识写法，每行一个")) { TextEditor(text: $text).frame(minHeight: 170) }
                if let result = preview {
                    Text(tr("新增 {0} · 补充 {1} · 跳过 {2}", String(result.added), String(result.updated), String(result.skipped?.count ?? 0)))
                }
                if let error { Text(error).foregroundStyle(.red) }
            }.navigationTitle(tr("粘贴导入"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    let count = (preview?.added ?? 0) + (preview?.updated ?? 0)
                    Button(tr("导入 {0} 个", String(count))) {
                        importing = true
                        Task { await load(true); importing = false }
                    }.disabled(count == 0 || importing)
                }
            }
            .disabled(importing)
            .task(id: text) { preview = nil; if !text.isEmpty { await load(false) } }
        }
    }
    private func load(_ apply: Bool) async {
        do {
            let result: Preview = try await Library.shared.call("importWords", Request(value: text, enabled: apply))
            try Task.checkCancellation()
            if apply { if let id = result.undo { applied(id) }; try await catalog.change("words", [String: String](), store); dismiss() }
            else { preview = result }
        } catch { if !Task.isCancelled { self.error = error.localizedDescription } }
    }
}
