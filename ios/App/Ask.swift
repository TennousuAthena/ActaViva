import SwiftUI

enum AskScope: Hashable {
    case library
    case recording(String, String)
}

// The navigation entry owns this conversation. Moving to another tab or
// opening a citation keeps it alive. Popping it releases the pending call.
@MainActor @Observable final class Conversation {
    var turns: [Exchange] = []
    var task: Task<Void, Never>?
    var scrollID = UUID()
    struct Exchange: Identifiable {
        let id = UUID()
        let question: String
        var answer: Answer?
        var failure: String?
    }
    private struct Turn: Encodable { let role, text: String }
    private struct Request: Encodable { let id, value: String; let history: [Turn] }
    deinit { _task?.cancel() }

    func send(_ draft: String, scope: AskScope, retry: Bool) {
        guard task == nil else { return }
        let text = retry ? turns.last?.question ?? "" : draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        if retry { turns.removeLast() }
        let history: [Turn] = turns.suffix(3).flatMap { item in
            guard let answer = item.answer else { return [Turn]() }
            return [Turn(role: "user", text: item.question), Turn(role: "assistant", text: answer.answer)]
        }
        let index = turns.count
        turns.append(Exchange(question: text))
        scrollID = UUID()
        task = Task { [weak self] in
            defer { self?.task = nil; self?.scrollID = UUID() }
            do {
                let response: Answer
                switch scope {
                case .library: response = try await Library.shared.call("askLibrary", Request(id: "", value: text, history: history))
                case .recording(let id, _): response = try await Library.shared.call("ask", Request(id: id, value: text, history: history))
                }
                try Task.checkCancellation()
                guard !response.answer.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { throw Library.Failure(message: tr("未收到回答")) }
                self?.turns[index].answer = response
            } catch { self?.turns[index].failure = Task.isCancelled ? tr("已停止") : error.localizedDescription }
        }
    }

}

struct AskView: View {
    let scope: AskScope
    @Environment(LibraryStore.self) private var store
    @State private var settings = false
    @State private var question = ""
    @State private var centered = false
    @Binding var path: NavigationPath
    @State var chat = Conversation()
    @FocusState private var typing: Bool
    private var turns: [Conversation.Exchange] { chat.turns }
    private var task: Task<Void, Never>? { chat.task }
    private var recording: String? { if case .recording(let id, _) = scope { id } else { nil } }
    private var service: Service? { store.shelf?.config.ask }
    private var title: String { if case .recording(_, let name) = scope { return name }; return tr("问答") }
    private var ready: Bool { service?.consent?.isEmpty == false }
    private var empty: Bool { scope == .library && store.shelf?.total == 0 }

    var body: some View {
        Group {
            if empty { EmptyState(text: tr("暂无录音"), icon: "ChatRoundDots") }
            else if !ready {
                ContentUnavailableView {
                    Label(service?.id == nil ? tr("未设置大模型") : tr("待确认"), image: "ChatRoundDots")
                } actions: { Button(tr("前往设置")) { settings = true }.buttonStyle(.borderedProminent) }
            } else {
                conversation.safeAreaInset(edge: .bottom, spacing: 0) { composer }
            }
        }.frame(maxWidth: 760).frame(maxWidth: .infinity).background(Color.page)
        .onGeometryChange(for: Bool.self) { $0.size.width >= 760 } action: { centered = $0 && scope == .library }
        .navigationTitle(title).navigationBarTitleDisplayMode(scope == .library ? .large : .inline)
        .sheet(isPresented: $settings) { SettingsView(models: true).recordingSheet() }
    }

    private var conversation: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 24) {
                    if turns.isEmpty {
                        if case .recording = scope { Text(tr("仅限这条录音")).font(.heading) }
                        ForEach(examples.indices, id: \.self) { i in
                            Button { question = examples[i]; typing = true } label: {
                                Text(examples[i]).font(.reading).multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            }.buttonStyle(.plain).foregroundStyle(Color.ink)
                        }
                    }
                    ForEach(turns) { item in
                        Text(item.question).font(.heading).textSelection(.enabled)
                        if let answer = item.answer { AnswerText(answer, recording: recording) { path.append($0) } }
                        if let failure = item.failure {
                            Text(failure).foregroundStyle(Color.red)
                            if service?.reach?.location == "device" { NetworkHelp() }
                        }
                        if item.id == turns.last?.id {
                            if task == nil { Button { send(retry: true) } label: { Label(tr("重试"), image: "Restart") } }
                            else { ProgressView(tr("正在查找")) }
                        }
                    }
                    Color.clear.frame(height: 1).id("end")
                }.padding(.vertical, 24).padding(.horizontal, centered ? 0 : 24).frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: chat.scrollID) { proxy.scrollTo("end", anchor: .bottom) }
        }
    }
    private var examples: [String] {
        switch scope {
        case .library: (store.shelf?.samples ?? []).map { tr("「{0}」有哪些要点？", $0) }
        case .recording(_, let title): [tr("「{0}」有哪些要点？", title), tr("我承诺了哪些事项？")]
        }
    }
    private var composer: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let privacy = service?.privacy {
                Text(privacy.text).font(.label).foregroundStyle(Color.dim)
                if let destinations = service?.destinations { Text(destinations).font(.label) }
                if let warning = privacy.warning { Text(warning).font(.label).foregroundStyle(.red) }
            }
            HStack {
                TextField(scope == .library ? tr("向录音库提问") : tr("只问这条录音"), text: $question)
                    .focused($typing).textFieldStyle(.roundedBorder).submitLabel(.send).onSubmit { send() }
                    .onKeyPress(.return, phases: .down) { key in
                        guard key.modifiers.isEmpty || key.modifiers == .command else { return .ignored }
                        send()
                        return .handled
                    }
                    .accessibilityIdentifier("question")
                if let task {
                    Button { task.cancel() } label: { Label(tr("停止"), image: "Stop").labelStyle(.iconOnly) }.buttonStyle(.bordered)
                } else {
                    Button { send() } label: { Label(tr("发送"), image: "Send").labelStyle(.iconOnly) }
                        .buttonStyle(.borderedProminent).keyboardShortcut(.return, modifiers: [.command])
                        .disabled(question.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }.padding(.horizontal, centered ? 0 : 20).padding(.vertical, 12).background(Color.page)
    }
    private func send(retry: Bool = false) {
        guard ready, task == nil else { return }
        chat.send(question, scope: scope, retry: retry)
        if task != nil { if !retry { question = "" }; typing = false }
    }
}
