import SwiftUI

/// One set of actions for row swipes, context menus and the detail toolbar.
@MainActor @Observable
final class RecordingActions {
    var processing: Recording?
    var retranscribing: Recording?
    var renaming: Recording?
    var moving: Recording?
    var deleting: Recording?
    var name = ""

    @ViewBuilder func menu(_ item: Recording, store: LibraryStore) -> some View {
        NavigationLink(value: AskScope.recording(item.id, item.title)) { Label(tr("只问这条录音"), image: "ChatRoundDots") }
        if item.silent_sample != true && (item.audioOnly == true && item.status == "ready" || store.shelf?.audioOnly?.contains(item.id) == true) {
            Button { self.processing = item } label: { Label(tr("重新处理"), image: "Restart") }
        } else if item.silent_sample != true && item.audio == true && !item.busy && store.canTranscribe {
            Button {
                self.retranscribing = item
            } label: { Label(tr("重新转写"), image: "Restart") }
        }
        rename(item)
        move(item)
        delete(item)
    }
    @ViewBuilder func swipe(_ item: Recording) -> some View {
        delete(item)
        move(item).tint(.blue)
        rename(item)
    }
    private func rename(_ item: Recording) -> some View {
        Button { self.name = item.title; self.renaming = item } label: { Label(tr("改名"), image: "Edit2") }
    }
    private func move(_ item: Recording) -> some View {
        Button { self.moving = item } label: { Label(tr("移动"), image: "Folder") }
    }
    private func delete(_ item: Recording) -> some View {
        Button(role: .destructive) { self.deleting = item } label: { Label(tr("删除"), image: "Trash2") }
    }
}

extension View {
    func recordingActions(_ actions: RecordingActions, deleted: @escaping () -> Void = {}) -> some View {
        modifier(ActionDialogs(actions: actions, deleted: deleted))
    }
}

private struct ActionDialogs: ViewModifier {
    @Environment(LibraryStore.self) private var store
    @Bindable var actions: RecordingActions
    let deleted: () -> Void

    private func presented(_ key: ReferenceWritableKeyPath<RecordingActions, Recording?>) -> Binding<Bool> {
        Binding(get: { actions[keyPath: key] != nil }, set: { if !$0 { actions[keyPath: key] = nil } })
    }

    func body(content: Content) -> some View {
        content
            .sheet(item: $actions.processing) { item in SettingsView(audioIDs: [item.id]).recordingSheet() }
            .alert(tr("重新转写？"), isPresented: presented(\.retranscribing), presenting: actions.retranscribing) { item in
                Button(tr("取消"), role: .cancel) {}
                Button(tr("重新转写"), role: .destructive) {
                    Task { _ = await store.change("requeue", item, value: "transcribe") }
                }
            } message: { _ in Text(tr("重新转写会替换原文和纪要。")) }
            .alert(tr("改名"), isPresented: presented(\.renaming), presenting: actions.renaming) { item in
                TextField(tr("名称"), text: $actions.name)
                Button(tr("取消"), role: .cancel) {}
                Button(tr("保存")) {
                    let name = actions.name
                    Task { _ = await store.change("rename", item, value: name) }
                }.disabled(actions.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            .alert(tr("删除「{0}」？", actions.deleting?.title ?? ""), isPresented: presented(\.deleting), presenting: actions.deleting) { item in
                Button(tr("取消"), role: .cancel) {}
                Button(tr("删除"), role: .destructive) {
                    Task { if await store.change("delete", item) { deleted() } }
                }
            } message: { _ in Text(tr("录音库中的音频、原文、纪要和相关待办将一并删除，无法恢复。")) }
            .sheet(item: $actions.moving) { item in MoveView(item: item).recordingSheet() }
    }
}

private struct MoveView: View {
    let item: Recording
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var create = false
    @State private var name = ""
    @State private var busy = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            List {
                if !item.folder.isEmpty { Button(tr("移出文件夹")) { move("") } }
                ForEach(store.shelf?.folders ?? [], id: \.path) { folder in
                    Button { move(folder.path) } label: { Label(folder.path, image: "Folder") }
                        .disabled(folder.path == item.folder)
                }
                Button { create = true } label: { Label(tr("新建文件夹"), image: "Add") }
            }
            .disabled(busy)
            .navigationTitle(tr("移到"))
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } } }
            .alert(tr("新建文件夹"), isPresented: $create) {
                TextField(tr("文件夹名称"), text: $name)
                Button(tr("取消"), role: .cancel) {}
                Button(tr("移动")) { move(name, new: true) }.disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            .alert(failure ?? "", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) { Button(tr("确定")) {} }
        }
    }

    private func move(_ path: String, new: Bool = false) {
        busy = true
        Task {
            defer { busy = false }
            do {
                let folder: String = new ? try await Library.shared.call("newFolder", ["value": path]) : path
                let _: Bool = try await Library.shared.call("move", ["id": item.id, "folder": folder])
                dismiss()
            } catch { failure = error.localizedDescription }
        }
    }
}
