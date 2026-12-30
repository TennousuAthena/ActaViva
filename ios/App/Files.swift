import SwiftUI
import UniformTypeIdentifiers

// Keep the provider's grant only while copying one selected file. The core
// verifies the private copy before storing and queuing a new recording.
enum MediaPicker {
    struct Pick: Encodable {
        let value, folder: String
        let asr, llm: Recipient
        struct Recipient: Encodable { let consent, destinations: String? }
    }
    struct Receipt: Decodable { let id: String; let known: Bool }
    static func save(_ source: URL, in folder: String, config: Configuration) async throws -> Receipt {
        let root = URL.temporaryDirectory.appending(path: UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        let copy = root.appending(path: source.lastPathComponent)
        let granted = source.startAccessingSecurityScopedResource()
        do {
            defer { if granted { source.stopAccessingSecurityScopedResource() } }
            var error: NSError?
            var failure: (any Error)?
            NSFileCoordinator().coordinate(readingItemAt: source, error: &error) { path in
                do { try FileManager.default.copyItem(at: path, to: copy) } catch { failure = error }
            }
            if let error { throw error }
            if let failure { throw failure }
        }
        let request = Pick(value: copy.path, folder: folder,
                           asr: .init(consent: config.asr.consent, destinations: nil),
                           llm: .init(consent: config.llm.consent, destinations: config.llm.destinations))
        return try await Library.shared.call("pickMedia", request)
    }
}

struct ImportMedia: ViewModifier {
    @Binding var showing: Bool
    let folder: String
    @Environment(LibraryStore.self) private var store
    @State private var pending: [URL] = []
    @State private var progress: Double?
    @State private var confirmation: ModelsView.Batch?
    @State private var summary: String?
    @State private var task: Task<Void, Never>?

    func body(content: Content) -> some View {
        content.fileImporter(isPresented: $showing, allowedContentTypes: [.audio, .movie], allowsMultipleSelection: true) { result in
            guard let config = store.shelf?.config else { return }
            do {
                let urls = try result.get()
                guard !urls.isEmpty else { return }
                pending = urls
                if let consent = config.asr.consent, !consent.isEmpty, let reach = config.asr.reach {
                    confirmation = .init(values: urls.map(\.lastPathComponent), value: consent, host: reach.host, notes: config.llm, plain: reach.plain)
                } else if config.asr.url.isEmpty, store.models?.route != nil, !config.llm.url.isEmpty {
                    confirmation = .init(values: urls.map(\.lastPathComponent), value: "offline", host: "", notes: config.llm, plain: false)
                } else { start(config) }
            } catch { summary = error.localizedDescription }
        }
        .alert(tr("导入录音"), isPresented: shown($confirmation), presenting: confirmation) { batch in
            Button(tr("取消"), role: .cancel) { pending = [] }
            Button(tr("导入")) {
                guard let config = store.shelf?.config, (batch.value == "offline" ? config.asr.url.isEmpty : config.asr.consent == batch.value), config.llm == batch.notes else {
                    summary = tr("设置已变化，请重试"); return
                }
                start(config)
            }
        } message: { Text($0.message) }
        .alert(summary ?? "", isPresented: shown($summary)) { Button(tr("确定")) {} }
        .safeAreaInset(edge: .top) {
            if let progress {
                HStack { ProgressView(value: progress); Button(tr("停止")) { task?.cancel() } }.padding(.horizontal, 24)
            }
        }
    }
    private func start(_ config: Configuration) {
        guard task == nil else { return }
        let urls = pending
        pending = []
        task = Task {
            defer { task = nil; progress = nil }
            var added = 0, known = 0, errors: [String] = []
            for (index, url) in urls.enumerated() {
                if Task.isCancelled { break }
                progress = Double(index) / Double(urls.count)
                do {
                    let receipt = try await MediaPicker.save(url, in: folder, config: config)
                    if receipt.known { known += 1 } else { added += 1 }
                    store.changed(.init(name: "recording", id: receipt.id))
                } catch { if !Task.isCancelled { errors.append(tr("{0} · {1}", url.lastPathComponent, error.localizedDescription)) } }
            }
            let result = tr("已导入 {0} 个，跳过重复文件 {1} 个，失败 {2} 个", String(added), String(known), String(errors.count))
            summary = ([result] + errors.prefix(3)).joined(separator: "\n")
        }
    }
}

struct Folders: View {
    @Binding var selection: String
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    private struct Removed: Codable { let paths: [String]; let recordings: [String: String] }
    @State private var gone: Removed?
    @State private var deleting: String?
    @State private var prompt: String?
    @State private var editing = ""
    @State private var name = ""
    @State private var failure: String?
    private var folders: [Shelf.Folder] { store.shelf?.folders ?? [] }
    var body: some View {
        NavigationStack {
            List {
                if let gone {
                    Button { undo(gone) } label: { Label(tr("撤销"), image: "Undo") }
                }
                ForEach(folders, id: \.path) { folder in
                    HStack {
                        Button { selection = folder.path; dismiss() } label: {
                            Label(folder.name, image: "Folder").padding(.leading, folder.parent.isEmpty ? 0 : 24)
                        }.buttonStyle(.plain)
                        Spacer()
                        Menu { menu(folder) } label: { Label(tr("更多选项"), image: "More").labelStyle(.iconOnly) }
                            .accessibilityIdentifier("folder-" + folder.path)
                    }.contextMenu { menu(folder) }
                }
                Button { edit("newFolder", "") } label: { Label(tr("新建文件夹"), image: "Add") }
            }.navigationTitle(tr("管理文件夹"))
                .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { dismiss() } } }
                .alert(prompt == "renameFolder" ? tr("改名") : tr("新建文件夹"), isPresented: shown($prompt), presenting: prompt) { method in
                    TextField(tr("文件夹名称"), text: $name)
                    Button(tr("保存")) { change(method, editing, name) }.disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    Button(tr("取消"), role: .cancel) {}
                }
                .alert(tr("删除「{0}」？", deleting ?? ""), isPresented: shown($deleting), presenting: deleting) { path in
                    Button(tr("删除"), role: .destructive) { remove(path) }
                    Button(tr("取消"), role: .cancel) {}
                } message: { _ in Text(tr("子文件夹将一并删除，录音仍会保留。")) }
                .alert(failure ?? "", isPresented: shown($failure)) { Button(tr("确定")) {} }
        }
    }
    @ViewBuilder private func menu(_ item: Shelf.Folder) -> some View {
        Button(tr("改名")) { edit("renameFolder", item.path, item.name) }
        if item.parent.isEmpty { Button(tr("新建子文件夹")) { edit("newFolder", item.path) } }
        if !folders.contains(where: { $0.parent == item.path }) {
            Menu(tr("移到")) {
                if !item.parent.isEmpty { Button(tr("最外层")) { change("moveFolder", item.path, item.name) } }
                ForEach(folders.filter { $0.parent.isEmpty && $0.path != item.path && $0.path != item.parent }, id: \.path) { parent in
                    Button(parent.name) { change("moveFolder", item.path, parent.name + "/" + item.name) }
                }
            }
        }
        Button(tr("删除"), role: .destructive) { deleting = item.path }
    }
    private func edit(_ action: String, _ path: String, _ current: String = "") {
        editing = path; name = current; prompt = action
    }
    private func change(_ method: String, _ old: String, _ value: String) {
        Task {
            do {
                let path: String = try await Library.shared.call(method, ["folder": old, "value": value])
                if method != "newFolder", selection == old || selection.hasPrefix(old + "/") { selection = path + selection.dropFirst(old.count) }
                store.changed(.init(name: "library", id: ""))
            } catch { failure = error.localizedDescription }
        }
    }
    private func remove(_ path: String) {
        Task {
            do {
                gone = try await Library.shared.call("deleteFolder", ["folder": path])
                if selection == path || selection.hasPrefix(path + "/") { selection = "" }
                store.changed(.init(name: "library", id: ""))
            } catch { failure = error.localizedDescription }
        }
    }
    private func undo(_ removed: Removed) {
        Task {
            do {
                let _: Bool = try await Library.shared.call("restoreFolder", ["gone": removed])
                gone = nil
                store.changed(.init(name: "library", id: ""))
            } catch { failure = error.localizedDescription }
        }
    }
}
