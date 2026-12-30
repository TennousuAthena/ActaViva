import SwiftUI

struct SpeakerChange: Encodable {
    let id: String
    let index: Int
    let value: String
    var enabled = false
}

struct PassageEdit: Encodable, Identifiable {
    struct Part: Encodable {
        var speaker: Int
        var text: String
        var name = ""
    }
    let id: String
    let index: Int
    let was: String
    var parts: [Part]

    init(_ recording: String, line: Detail.Line, split: Bool) {
        id = recording; index = line.idx; was = line.text
        parts = [Part(speaker: line.speaker, text: line.text)]
        if split { divide(0) }
    }
    mutating func divide(_ index: Int, at cursor: String.Index? = nil) {
        let part = parts[index], text = part.text
        guard text.count > 1 else { return }
        let middle = text.index(text.startIndex, offsetBy: text.count / 2)
        let stops = text.indices.filter { "，。？！,.?! ".contains(text[$0]) && text.index(after: $0) != text.endIndex }
        let nearest = stops.min { abs(text.distance(from: $0, to: middle)) < abs(text.distance(from: $1, to: middle)) }
        let cut = cursor.flatMap { $0 > text.startIndex && text.indices.contains($0) ? $0 : nil } ?? nearest.map { text.index(after: $0) } ?? middle
        parts[index].text = String(text[..<cut])
        parts.insert(Part(speaker: part.speaker, text: String(text[cut...]), name: part.name), at: index + 1)
    }
}

struct PassageEditor: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(LibraryStore.self) private var store
    let detail: Detail
    @State var edit: PassageEdit
    @State private var selection: TextSelection?
    @FocusState private var focus: Int?
    @State private var error: String?
    @State private var saving = false
    private var owner: String { store.shelf?.config.owner ?? tr("我") }

    var body: some View {
        NavigationStack {
            Form {
                if let error { Text(error).foregroundStyle(.red) }
                ForEach(edit.parts.indices, id: \.self) { i in
                    Section {
                        Picker(tr("说话人"), selection: $edit.parts[i].speaker) {
                            ForEach(detail.speakersInOrder, id: \.self) { number in
                                Text(detail.name(number, owner: owner)).tag(number)
                            }
                            Text(tr("新说话人")).tag(Int.min)
                        }
                        if edit.parts[i].speaker == Int.min { TextField(tr("名字"), text: $edit.parts[i].name) }
                        TextField(tr("原文"), text: $edit.parts[i].text, selection: Binding(get: { focus == i ? selection : nil }, set: { if focus == i { selection = $0 } }), axis: .vertical)
                            .font(.reading).focused($focus, equals: i).accessibilityIdentifier("part-" + String(i))
                        HStack {
                            Button(tr("拆分")) {
                                var cut: String.Index?
                                if focus == i, case .selection(let range) = selection?.indices { cut = range.lowerBound }
                                selection = nil; focus = nil; edit.divide(i, at: cut)
                            }.disabled(edit.parts[i].text.count < 2)
                            if i > 0 {
                                Spacer()
                                Button(tr("合并到上一段")) {
                                    focus = nil; selection = nil
                                    edit.parts[i-1].text += edit.parts[i].text
                                    edit.parts.remove(at: i)
                                }
                            }
                        }.buttonStyle(.borderless)
                    }
                }
            }
            .navigationTitle(tr("修改本段")).navigationBarTitleDisplayMode(.inline)
            .onChange(of: focus) { selection = nil }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button(tr("保存")) { Task { await save() } }.keyboardShortcut(.return, modifiers: .command)
                        .disabled(saving || edit.parts.contains { $0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || ($0.speaker == Int.min && $0.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) })
                }
            }
        }
    }

    private func save() async {
        saving = true
        defer { saving = false }
        var request = edit
        for i in request.parts.indices {
            if request.parts[i].speaker == Int.min { request.parts[i].speaker = -1 }
            else { request.parts[i].name = "" }
        }
        do {
            struct Result: Decodable { let count: Int }
            let _: Result = try await Library.shared.call("edit", request)
            store.changed(.init(name: "recording", id: edit.id))
            dismiss()
        } catch { self.error = error.localizedDescription }
    }
}

struct SpeakerSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var size
    @Environment(LibraryStore.self) private var store
    @Environment(Recorder.self) private var recorder
    let detail: Detail
    let number: Int
    @State var player: Playback
    @State private var name = ""
    @State private var merging: String?
    @State private var error: String?
    @State private var listening = false
    private var owner: String { store.shelf?.config.owner ?? tr("我") }
    private var current: String { detail.name(number, owner: owner) }
    private var others: [Int] { detail.speakersInOrder.filter { $0 != number && $0 >= 0 } }
    private var lines: [Detail.Line] { detail.lines.filter { $0.speaker == number } }
    private var longest: Detail.Line? { lines.max { $0.end - $0.start < $1.end - $1.start } }

    var body: some View {
        NavigationStack {
            Form {
                let layout = size.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 12)) : AnyLayout(HStackLayout(spacing: 12))
                layout {
                    HStack(spacing: 12) {
                        Face(name: current, owner: owner, size: 40)
                        VStack(alignment: .leading) {
                            Text(current).font(.heading)
                            Text(tr("发言 {0}", durationClock(lines.reduce(0) { $0 + $1.end - $1.start }))).font(.label)
                        }
                    }.frame(maxWidth: .infinity, alignment: .leading)
                    if let longest, !detail.audio.isEmpty {
                        Button(listening ? tr("停止") : tr("试听")) { listening.toggle() }.buttonStyle(.bordered)
                            .disabled(recorder.active)
                            .task(id: listening) {
                                guard listening else { return }
                                await player.listen(detail.audio, start: longest.start, seconds: min(12, longest.end - longest.start))
                                listening = false
                            }
                    }
                }
                if let error { Text(error).foregroundStyle(.red) }
                if detail.item.busy { Text(tr("正在处理，完成后可修改原文")) }
                else {
                    Section {
                        TextField(tr("名字"), text: $name).accessibilityIdentifier("speaker-name")
                        Button(tr("改名")) {
                            let value = name.trimmingCharacters(in: .whitespacesAndNewlines)
                            if others.contains(where: { detail.name($0, owner: owner) == value }) { merging = value }
                            else { save(value) }
                        }.disabled(name.isEmpty || name == current)
                    }
                    if !others.isEmpty {
                        Section(tr("和谁是同一个人")) {
                            ForEach(others, id: \.self) { speaker in
                                let label = detail.name(speaker, owner: owner)
                                Button { merging = label } label: {
                                    HStack { Face(name: label, owner: owner, size: 24); Text(label) }
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle(tr("说话人")).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { dismiss() } } }
            .onAppear { name = current }
            .onDisappear { player.pause() }
            .alert(tr("将「{0}」合并到「{1}」？", current, merging ?? ""), isPresented: shown($merging), presenting: merging) { target in
                Button(tr("合并"), role: .destructive) { save(target) }
                Button(tr("取消"), role: .cancel) {}
            } message: { _ in Text(tr("本条录音中的发言将合并，无法拆分。")) }
        }
    }
    private func save(_ value: String) {
        Task {
            do {
                struct Result: Decodable { let merged: Bool }
                let _: Result = try await Library.shared.call("speaker", SpeakerChange(id: detail.item.id, index: number, value: value))
                store.changed(.init(name: "recording", id: detail.item.id))
                dismiss()
            } catch { self.error = error.localizedDescription }
        }
    }
}
