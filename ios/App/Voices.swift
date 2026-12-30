import SwiftUI

private struct People: Decodable {
    struct Person: Decodable, Identifiable {
        let name, voiceprint: String
        let recordings: Int
        let seconds: Double
        let me: Bool
        var id: String { name }
    }
    struct Suggestion: Decodable, Identifiable {
        let a, b, why: String
        var id: [String] { [a, b] }
    }
    struct Clip: Decodable, Identifiable {
        let id, label, path: String
        let seconds: Double
    }
    let people: [Person]
    let suggestions: [Suggestion]
    let samples: [String: [Clip]]
    let available: Bool
}

struct VoicesView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(Recorder.self) private var recorder
    @State var player: Playback
    @State private var people: People?
    @State private var enrollment: String?
    @State private var deleting: People.Person?
    @State private var merge: People.Suggestion?
    @State private var token: String?
    @State private var preview: String?
    @State private var revision = 0
    @State private var saving = false
    private var owner: String { store.shelf?.config.owner ?? tr("我") }
    private var available: Bool { people?.available == true }
    private var names: [People.Person] { people?.people.filter { !$0.me || $0.recordings > 0 || !$0.voiceprint.isEmpty } ?? [] }

    var body: some View {
        NavigationStack {
            List {
                if !available, people != nil {
                    Group {
                        if let models = store.models {
                            NavigationLink(tr("尚未下载声纹模型")) { DownloadsView(models: models) }
                        } else { Text(tr("此设备暂不支持")).foregroundStyle(Color.dim) }
                    }.listRowSeparator(.hidden).listRowBackground(Color.page)
                }
                if let suggestions = people?.suggestions, !suggestions.isEmpty {
                    Section(tr("可能为同一人")) {
                        ForEach(suggestions) { pair in
                            VStack(alignment: .leading, spacing: 8) {
                                HStack { personLabel(pair.a); Text(tr("与")).foregroundStyle(Color.dim); personLabel(pair.b) }
                                Text(pair.why == "voice" ? tr("声音高度相似") : tr("名字相近")).font(.label).foregroundStyle(Color.dim)
                                HStack {
                                    Button(tr("合并")) { merge = pair }.disabled(!canMerge(pair.a, pair.b))
                                    Button(tr("忽略")) { change("ignorePair", pair.a, pair.b) }
                                }.buttonStyle(.bordered)
                            }.listRowSeparator(.hidden).listRowBackground(Color.page)
                        }
                    }
                }
                group(tr("已录入声纹"), enrolled: true)
                group(tr("未录入声纹"), enrolled: false)
            }.listStyle(.plain).scrollContentBackground(.hidden).background(Color.page)
            .overlay {
                if people == nil { ProgressView() }
                else if names.isEmpty { ContentUnavailableView { Label(tr("暂无声纹"), image: "Soundwave") }.allowsHitTesting(false) }
            }
            .navigationTitle(tr("声纹"))
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { enrollment = "" } label: { Label(tr("录入声纹"), image: "UserAdd") }
                        .disabled(!available || saving).accessibilityIdentifier("add-voice")
                }
            }
            .safeAreaInset(edge: .bottom) {
                if let token { Button(tr("撤销")) { change("restoreVoice", "", token) }.buttonStyle(.bordered) }
            }
            .legacyRecordControl(recorder)
            .alert(tr("删除「{0}」的声纹？", deleting?.name ?? ""), isPresented: shown($deleting), presenting: deleting) { person in
                Button(tr("删除")) { change("forgetVoice", person.name, person.voiceprint) }
                Button(tr("取消"), role: .cancel) {}
            } message: { _ in Text(tr("将不再自动识别此人，已有名字不变。")) }
            .alert(tr("将「{0}」合并到「{1}」？", merge?.a ?? "", merge?.b ?? ""), isPresented: shown($merge), presenting: merge) { pair in
                Button(tr("合并"), role: .destructive) { change("mergePeople", pair.a, pair.b) }
                Button(tr("取消"), role: .cancel) {}
            } message: { pair in Text(tr("录音、纪要和待办将统一改为「{0}」，合并后无法拆分", pair.b)) }
            .sheet(isPresented: shown($enrollment), onDismiss: { revision += 1 }) {
                if let enrollment { EnrollVoice(name: enrollment).recordingSheet() }
            }
            .task(id: [revision, store.revision]) {
                do { people = try await Library.shared.call("people", [String: String]()) }
                catch { if !Task.isCancelled { store.failure = error.localizedDescription } }
            }
            .task(id: preview) {
                guard let preview else { return }
                await player.listen(preview)
                if self.preview == preview { self.preview = nil }
            }
            .onDisappear { preview = nil; player.pause() }
        }.frame(maxWidth: 760)
    }

    private func personLabel(_ name: String) -> some View {
        HStack { Face(name: name, owner: owner, size: 24); Text(name).font(.name) }
    }
    private func canMerge(_ a: String, _ b: String) -> Bool {
        available || names.contains { ($0.name == a || $0.name == b) && $0.voiceprint.isEmpty }
    }
    @ViewBuilder private func group(_ title: String, enrolled: Bool) -> some View {
        let list = names.filter { $0.voiceprint.isEmpty != enrolled }
        if !list.isEmpty {
            Section(title) {
                ForEach(list) { person in
                    VStack(alignment: .leading, spacing: 12) {
                        HStack(spacing: 12) {
                            Face(name: person.name, owner: owner, size: 48)
                            VStack(alignment: .leading, spacing: 4) {
                                Text(person.name).font(.heading)
                                Text(person.recordings == 0 ? tr("暂无录音") : tr("{0} 条录音 · 发言 {1}", String(person.recordings), durationClock(person.seconds)))
                                    .font(.label).foregroundStyle(Color.dim)
                            }
                            Spacer()
                            Menu {
                                Button(enrolled ? tr("添加声音样本") : tr("录入声纹")) { preview = nil; enrollment = person.name }.disabled(!available)
                                if names.count > 1 && !person.me {
                                    Menu(tr("合并到")) {
                                        ForEach(names.filter { $0.name != person.name }) { other in
                                            Button(other.name) { merge = .init(a: person.name, b: other.name, why: "") }.disabled(!canMerge(person.name, other.name))
                                        }
                                    }
                                }
                                if enrolled { Button(tr("删除声纹…")) { deleting = person } }
                            } label: { Label(tr("更多"), image: "More").labelStyle(.iconOnly).frame(width: 44, height: 44) }
                                .disabled(saving).accessibilityIdentifier("voice-" + person.name)
                        }
                        ForEach(people?.samples[person.voiceprint] ?? []) { clip in
                            Button { preview = preview == clip.path ? nil : clip.path } label: {
                                HStack {
                                    Image(preview == clip.path ? "Pause" : "Play")
                                    Text(clip.label).multilineTextAlignment(.leading)
                                    Spacer(); Text(durationClock(clip.seconds)).font(.time)
                                }.font(.label).frame(minHeight: 44)
                            }.buttonStyle(.borderless).tint(Color.accent).disabled(recorder.active || clip.path.isEmpty).accessibilityIdentifier("sample-" + person.name)
                        }
                    }.listRowSeparator(.hidden).listRowBackground(Color.page)
                }
            }
        }
    }
    private func change(_ method: String, _ from: String, _ into: String) {
        guard !saving else { return }
        saving = true; preview = nil
        Task {
            defer { saving = false }
            do {
                struct Request: Encodable { let was, value: String; let enabled = true }
                let args = Request(was: from, value: into)
                if method == "forgetVoice" { token = try await Library.shared.call(method, args) }
                else if method == "mergePeople" {
                    struct Merge: Decodable { let recordings: Int }
                    let _: Merge = try await Library.shared.call(method, args)
                    token = nil
                } else {
                    let _: Bool = try await Library.shared.call(method, args)
                    if method == "restoreVoice" { token = nil }
                }
                revision += 1
                store.changed(.init(name: "library", id: ""))
            } catch { store.failure = error.localizedDescription }
        }
    }
}

private struct EnrollVoice: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(LibraryStore.self) private var store
    private let fixedName: Bool
    @State private var name: String

    init(name: String) {
        fixedName = !name.isEmpty
        _name = State(initialValue: name)
    }
    @State private var recordings: [Recording] = []
    @State private var detail: Detail?
    @State private var selected: Int?
    @State private var consent = false
    @State private var saving = false
    @State private var error: String?
    private var owner: String { store.shelf?.config.owner ?? tr("我") }
    var body: some View {
        NavigationStack {
            Form {
                if let error { Text(error).foregroundStyle(.red) }
                if let detail {
                    Button(detail.item.title) { self.detail = nil; selected = nil }
                    Section(tr("说话人")) {
                        ForEach(detail.speakersInOrder, id: \.self) { number in
                            let label = detail.name(number, owner: owner)
                            Button {
                                selected = number
                                if !fixedName { name = label }
                            } label: {
                                HStack {
                                    Face(name: label, owner: owner, size: 24); Text(label); Spacer()
                                    if selected == number { Image("CheckCircle") }
                                }
                            }.accessibilityIdentifier("enroll-" + String(number))
                        }
                    }
                    TextField(tr("名字"), text: $name).disabled(fixedName)
                    Button(tr("录入")) { consent = true }.disabled(selected == nil || name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || saving)
                } else {
                    Section(tr("选择录音")) {
                        if recordings.isEmpty { Text(tr("无可用录音")) }
                        ForEach(recordings) { item in
                            Button(item.title) {
                                Task {
                                    do { detail = try await Library.shared.call("detail", ["id": item.id]); error = nil }
                                    catch { self.error = error.localizedDescription }
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle(tr("录入声纹")).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button(tr("取消")) { dismiss() } } }
            .task {
                do {
                    let all: Shelf = try await Library.shared.call("open", [String: String]())
                    recordings = all.records.filter { $0.audio == true && !$0.busy && $0.audioOnly != true && $0.silent_sample != true }
                } catch { self.error = error.localizedDescription }
            }
            .alert(tr("录入「{0}」的声纹？", name), isPresented: $consent) {
                Button(tr("取消"), role: .cancel) {}
                Button(tr("录入")) { enroll() }
            } message: {
                if let detail, let selected, detail.speakersInOrder.contains(where: { $0 != selected && detail.name($0, owner: owner) == name.trimmingCharacters(in: .whitespacesAndNewlines) }) {
                    Text([tr("录入后将自动识别此人，请先征得对方同意。"), tr("本条录音中的发言将合并，无法拆分。")].joined(separator: "\n"))
                } else { Text(tr("录入后将自动识别此人，请先征得对方同意。")) }
            }
        }
    }
    private func enroll() {
        guard let detail, let selected, !saving else { return }
        saving = true
        Task {
            defer { saving = false }
            do {
                struct Result: Decodable { let voice: String }
                let _: Result = try await Library.shared.call("enroll", SpeakerChange(id: detail.item.id, index: selected, value: name, enabled: true))
                store.changed(.init(name: "recording", id: detail.item.id))
                dismiss()
            } catch { self.error = error.localizedDescription }
        }
    }
}
