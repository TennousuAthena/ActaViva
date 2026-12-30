import SwiftUI
import UniformTypeIdentifiers

struct MarkdownFile: Transferable {
    var id: String
    var title: String
    static var transferRepresentation: some TransferRepresentation {
        DataRepresentation(exportedContentType: UTType(filenameExtension: "md") ?? .plainText) { file in
            let text: String = try await Library.shared.call("export", ["id": file.id])
            return Data(text.utf8)
        }.suggestedFileName { file in file.title.replacing("/", with: "-") + ".md" }
    }
}

struct Insight: Decodable, Identifiable {
    let id: Int
    let content, kind, model, created_at: String
    let refs: [String: Answer.Reference]?
    enum Kind: String, CaseIterable, Identifiable {
        case sprout, critique, interrogate, polish
        var id: String { rawValue }
        var title: String {
            switch self {
            case .sprout: tr("发芽")
            case .critique: tr("点评")
            case .interrogate: tr("拷问")
            case .polish: tr("润色")
            }
        }
        var icon: String {
            switch self {
            case .sprout: "Bulb"
            case .critique: "MessageText2"
            case .interrogate: "MessageQuestion"
            case .polish: "PenSparkle"
            }
        }
    }
    var title: String { Kind(rawValue: kind)?.title ?? kind }
    func answer(recording: String) -> Answer {
        let links = (refs ?? [:]).mapValues { ref in
            ref.rec_id == nil ? Answer.Reference(rec_id: recording, title: nil, recorded_at: nil, text: ref.text, t: ref.t) : ref
        }
        return Answer(answer: content, refs: links)
    }
}

struct InsightsView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var size
    let detail: Detail
    let open: (Evidence) -> Void
    @State private var choosing: Insight.Kind?
    @State private var removing: Insight?
    @State private var generating: Task<Void, Never>?
    @State private var failure: String?
    @State private var settings = false
    @State private var destination: Int?
    @State private var saved: [Insight]?
    private var entries: [Insight] { saved ?? detail.insights }
    private var service: Service? { store.shelf?.config.insight }
    private var recipient: String {
        guard let service else { return tr("未设置大模型") }
        let notice = service.privacy?.text ?? ""
        let hosts = service.destinations ?? service.reach?.host ?? ""
        return [notice, notice.contains(hosts) ? "" : hosts, service.privacy?.warning ?? ""]
            .filter { !$0.isEmpty }.joined(separator: "\n")
    }
    private var confirmation: String {
        guard let choosing else { return "" }
        if entries.contains(where: { $0.kind == choosing.rawValue }) { return tr("再生成一份「{0}」？", choosing.title) }
        return tr("生成「{0}」？", choosing.title)
    }
    var body: some View {
        NavigationStack {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 20) {
                        if let failure { Text(failure).foregroundStyle(.red) }
                        if detail.lines.isEmpty { Text(tr("此录音暂无原文")).foregroundStyle(Color.dim) }
                        else if service?.consent?.isEmpty != false {
                            Text(service?.id == nil ? tr("未设置大模型") : tr("待确认"))
                            Button(tr("前往设置")) { settings = true }
                        } else {
                            if let generating {
                                HStack { ProgressView(); Spacer(); Button(tr("停止")) { generating.cancel() } }
                            } else {
                                LazyVGrid(columns: Array(repeating: GridItem(.flexible()), count: size.isAccessibilitySize ? 1 : 2)) {
                                    ForEach(Insight.Kind.allCases) { kind in
                                        Button { choosing = kind } label: {
                                            Label(kind.title, image: kind.icon).frame(maxWidth: .infinity, minHeight: 32)
                                        }.buttonStyle(.bordered).accessibilityIdentifier("insight-" + kind.rawValue)
                                    }
                                }
                            }
                            Text(recipient).font(.label).foregroundStyle(service?.privacy?.warning == nil ? Color.dim : Color.red)
                        }
                        if entries.isEmpty { EmptyState(text: tr("暂无洞察"), icon: "Bulb").padding(.top, 50) }
                        ForEach(entries) { item in
                            let answer = item.answer(recording: detail.item.id)
                            HStack {
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(item.title).font(.heading)
                                    if let date = try? Date(item.created_at, strategy: .iso8601) {
                                        Text(date, format: .dateTime.month().day().hour().minute()).font(.label).foregroundStyle(Color.dim)
                                    }
                                }
                                Spacer()
                                Button {
                                    let blocks = AnswerText(answer, recording: nil) { _ in }.blocks
                                    UIPasteboard.general.string = blocks.map { ($0.marker.isEmpty ? "" : $0.marker + " ") + String($0.body.characters) }.joined(separator: "\n")
                                } label: { Label(tr("复制"), image: "Copy").labelStyle(.iconOnly).frame(width: 44, height: 44) }
                                Button { removing = item } label: { Label(tr("删除"), image: "Trash2").labelStyle(.iconOnly).frame(width: 44, height: 44) }
                            }.id(item.id)
                            AnswerText(answer, recording: nil) { link in dismiss(); open(link) }
                            Text(item.model).foregroundStyle(Color.dim).font(.label)
                        }
                    }.frame(maxWidth: .infinity, alignment: .leading).padding(24)
                }
                .onChange(of: destination) {
                    guard let destination else { return }
                    proxy.scrollTo(destination, anchor: .top)
                    self.destination = nil
                }
            }
            .background(Color.page).navigationTitle(tr("洞察")).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { dismiss() } } }
            .sheet(isPresented: $settings) { SettingsView(models: true).recordingSheet() }
            .alert(confirmation, isPresented: shown($choosing), presenting: choosing) { kind in
                Button(tr("生成")) { generate(kind) }
                Button(tr("取消"), role: .cancel) { destination = entries.first { $0.kind == kind.rawValue }?.id }
            } message: { kind in
                Text(kind == .sprout ? tr("发芽还会使用其他录音的纪要。 {0}", recipient) : recipient)
            }
            .alert(tr("删除这条「{0}」？", removing?.title ?? ""), isPresented: shown($removing), presenting: removing) { entry in
                Button(tr("删除"), role: .destructive) { remove(entry) }
                Button(tr("取消"), role: .cancel) {}
            }
            .onDisappear { generating?.cancel() }
        }
    }
    private func generate(_ kind: Insight.Kind) {
        guard generating == nil, let service, service.consent?.isEmpty == false else { return }
        failure = nil
        generating = Task {
            defer { generating = nil }
            do {
                let next: Insight = try await Library.shared.call("insight", ["id": detail.item.id, "value": kind.rawValue])
                saved = [next] + entries.filter { $0.id != next.id }
                destination = next.id
                store.changed(.init(name: "recording", id: detail.item.id))
            } catch { if !Task.isCancelled { failure = error.localizedDescription } }
        }
    }
    private func remove(_ item: Insight) {
        struct Delete: Encodable { let id: String; let index: Int }
        Task {
            do {
                let _: Bool = try await Library.shared.call("dropInsight", Delete(id: detail.item.id, index: item.id))
                saved = entries.filter { $0.id != item.id }
                store.changed(.init(name: "recording", id: detail.item.id))
            } catch { failure = error.localizedDescription }
        }
    }
}
