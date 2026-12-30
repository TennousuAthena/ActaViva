import SwiftUI

struct Guide: Decodable, Identifiable {
    let show: Bool
    let sample: String
    var id: String { sample }
}

struct FirstRun: View {
    let guide: Guide
    let finish: (String?) -> Void
    @Environment(LibraryStore.self) private var store
    @Environment(Recorder.self) private var recorder
    private enum Setup: String, Identifiable { case audio, text; var id: String { rawValue } }
    @State private var setup: Setup?
    @State private var choice: String?
    @State private var busy = false
    @State private var failure: String?
    private var sample: String? { choice ?? (guide.sample.isEmpty ? nil : guide.sample) }

    var body: some View {
        NavigationStack {
            if let sample {
                List {
                    if !sample.isEmpty {
                        Section(tr("从示例录音开始")) {
                            Label(tr("点按时间跳转"), image: "Play")
                            Label(tr("点按头像，为说话人命名"), image: "User")
                            Label(tr("在「待办」查看任务"), image: "Checklist")
                            Button(tr("打开")) { end(sample) }.accessibilityIdentifier("guide-open")
                        }
                    }
                    Section {
                        Button { end(nil, start: true) } label: { Label(tr("从这里开始录音"), image: "Microphone") }
                    }
                    Section(tr("模型")) {
                        if store.shelf?.config.tinyAvailable == true, store.shelf?.config.tinySelected == true,
                           store.shelf?.config.tinyReady != true {
                            NavigationLink { LanguagePacksView() } label: {
                                Label(tr("下载语言包"), image: "Soundwave")
                            }.accessibilityIdentifier("guide-packs")
                        }
                        if let models = store.models {
                            NavigationLink { DownloadsView(models: models) } label: { Label(tr("本机转写"), image: "Soundwave") }
                        }
                        Button { setup = .audio } label: { Label(tr("选择转写服务"), image: "Soundwave") }
                        Button { setup = .text } label: { Label(tr("选择纪要模型"), image: "Cpu") }
                    }
                }.navigationTitle(tr("新手引导"))
                    .sheet(item: $setup) { item in
                        let audio = item == .audio
                        let selected = audio ? store.shelf?.config.asr : store.shelf?.config.llm
                        ModelEditor(audio: audio, original: selected?.url.isEmpty == false ? selected : nil)
                    }
                    .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { end(nil) }.accessibilityIdentifier("guide-done") } }
            } else {
                ScrollView {
                    VStack(spacing: 24) {
                        Image("Playlist").resizable().frame(width: 40, height: 40).foregroundStyle(Color.accent)
                        Text(tr("导入示例录音？")).font(.title2.bold()).multilineTextAlignment(.center)
                        Button { add() } label: { Text(tr("导入示例")).frame(maxWidth: .infinity) }
                            .buttonStyle(.borderedProminent).controlSize(.large).accessibilityIdentifier("guide-add")
                        Button(tr("暂不导入")) { skip() }.accessibilityIdentifier("guide-skip")
                    }.padding(24).frame(maxWidth: 380).frame(maxWidth: .infinity)
                }.defaultScrollAnchor(.center, for: .alignment)
            }
        }.disabled(busy).interactiveDismissDisabled()
            .alert(failure ?? "", isPresented: shown($failure)) { Button(tr("确定")) {} }
    }
    private func add() {
        busy = true
        Task {
            defer { busy = false }
            do {
                let id: String = try await Library.shared.call("addSample", [String: String]())
                choice = id
                store.changed(.init(name: "recording", id: id))
            } catch { failure = error.localizedDescription }
        }
    }
    private func skip() {
        busy = true
        Task {
            defer { busy = false }
            do {
                let _: Bool = try await Library.shared.call("endGuide", [String: String]())
                choice = ""
            } catch { failure = error.localizedDescription }
        }
    }
    private func end(_ id: String?, start: Bool = false) {
        busy = true
        Task {
            defer { busy = false }
            do {
                let _: Bool = try await Library.shared.call("endGuide", [String: String]())
                finish(id)
                if start { await recorder.start() }
            } catch { failure = error.localizedDescription }
        }
    }
}
