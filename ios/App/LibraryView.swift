import SwiftUI

struct LibraryView: View {
    let home: URL
    @State var recorder = Recorder()
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var phase
    var makePlayer: () -> Playback = { Playback() }
    @State var store = LibraryStore()
    private enum Section { case library, todos, ask, voices }
    @State private var selection = Section.library
    @State private var path = NavigationPath()
    @State private var showingLive = false
    @State private var pendingRecording: String?
    @State private var todosPath = NavigationPath()
    @State private var libraryChat = Conversation()
    @State private var askPath = NavigationPath()
    @AppStorage("appearance") private var appearance = "system"
    private var atRoot: Bool {
        switch selection {
        case .library: path.isEmpty
        case .todos: todosPath.isEmpty
        case .ask: askPath.isEmpty
        case .voices: true
        }
    }
    @State private var retry = 0
    @State private var backgroundWork = UIBackgroundTaskIdentifier.invalid

    var body: some View {
        @Bindable var store = store
        Group {
            if store.opened {
                tabs
                    .task(id: SpeechRequest(language: store.shelf?.config.language, generation: store.models?.generation,
                                            active: phase == .active, tinySelected: store.shelf?.config.tinySelected,
                                            tinyReady: store.shelf?.config.tinyReady, asrURL: store.shelf?.config.asr.url)) {
                        guard let models = store.models, let config = store.shelf?.config, phase == .active else { return }
                        await models.load(config) { route in
                            if let route, route.source == .tiny {
                                recorder.transcriber = TinyLiveReader(route)
                            } else {
                                recorder.transcriber = route.map { LiveReader($0) }
                            }
                        }
                        if !Task.isCancelled {
                            store.changed(.init(name: "library", id: ""))
                        }
                    }
                    .recordControl(recorder, visible: recorder.active || atRoot)
                    .sheet(item: $store.guide) { guide in
                        FirstRun(guide: guide) { id in
                            store.guide = nil
                            if let id { path = NavigationPath([id]) }
                        }
                    }
                    .environment(\.showingLive, $showingLive)
                    .fullScreenCover(isPresented: $showingLive, onDismiss: openSaved) { LiveRecordingView() }
                    .onChange(of: recorder.active) { _, active in
                        guard !active else { return }
                        pendingRecording = recorder.saved
                        // Present from the stable tab container and finish the dismissal
                        // before navigating. The accessory disappears in the detail view.
                        if showingLive { showingLive = false } else { openSaved() }
                    }
                    .task(id: Request(query: store.query, revision: store.revision, retry: retry)) { await store.load() }
            } else { ProgressView() }
        }
        .preferredColorScheme(appearance == "system" ? nil : appearance == "dark" ? .dark : .light)
        .environment(store)
        .environment(recorder)
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.didReceiveMemoryWarningNotification)) { _ in
            // Release optional models. The recorder and its committed track
            // remain live even when the active inference has to be abandoned.
            Task {
                await OfflineHost.unload()
                if store.opened {
                    let _: Bool? = try? await Library.shared.call("memoryWarning", [String: String]())
                }
            }
        }
        .onChange(of: phase) { _, current in
            if current == .background {
                store.tinyPacks.enterBackground()
                guard store.opened, store.shelf?.records.contains(where: \.busy) == true,
                      backgroundWork == .invalid else { return }
                backgroundWork = UIApplication.shared.beginBackgroundTask(withName: "Transcribe") {
                    Task { @MainActor in
                        let _: Bool? = try? await Library.shared.call("memoryWarning", [String: String]())
                        endBackgroundWork()
                    }
                }
            } else if current == .active {
                endBackgroundWork()
                store.tinyPacks.enterForeground(store: store)
                if store.opened {
                    Task { let _: Bool? = try? await Library.shared.call("kickQueue", [String: String]()) }
                }
            }
        }
        .alert(recorder.failure ?? "", isPresented: Binding(get: { recorder.failure != nil }, set: { if !$0 { recorder.failure = nil } })) {
            if recorder.denied {
                Button(tr("系统设置")) { if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) } }
            }
            Button(tr("确定"), role: .cancel) {}
        }
        .task(id: retry) {
            if !store.opened { await SystemRecordingFeedback.cleanup() }
            await store.open(home)
        }
        .alert(store.failure ?? "", isPresented: Binding(get: { store.failure != nil }, set: { if !$0 { store.failure = nil } })) {
            if store.shelf == nil { Button(tr("重试")) { retry += 1 } }
            else { Button(tr("确定"), role: .cancel) {} }
        }
    }

    private func openSaved() {
        guard let id = pendingRecording else { return }
        pendingRecording = nil
        selection = .library
        path = NavigationPath([id])
    }

    private func endBackgroundWork() {
        if backgroundWork != .invalid {
            UIApplication.shared.endBackgroundTask(backgroundWork)
            backgroundWork = .invalid
        }
    }

    private struct SpeechRequest: Equatable {
        let language: String?
        let generation: Int?
        let active: Bool
        let tinySelected: Bool?
        let tinyReady: Bool?
        let asrURL: String?
    }
    private struct Request: Equatable { let query: String; let revision, retry: Int }

    private var tabs: some View {
        TabView(selection: $selection) {
            Tab(tr("录音"), image: "Playlist", value: .library) {
                NavigationStack(path: $path) {
                    destinations(Home(), in: $path)
                }
            }
            Tab(tr("待办"), image: "Checklist", value: .todos) {
                NavigationStack(path: $todosPath) { destinations(TodosView(), in: $todosPath) }
                    .frame(maxWidth: todosPath.isEmpty ? 760 : .infinity)
            }.badge(store.shelf?.mine ?? 0)
            Tab(tr("问答"), image: "ChatRoundDots", value: .ask) {
                NavigationStack(path: $askPath) { destinations(AskView(scope: .library, path: $askPath, chat: libraryChat), in: $askPath) }
                    .frame(maxWidth: askPath.isEmpty ? 760 : .infinity)
            }
            Tab(tr("声纹"), image: "Soundwave", value: .voices) { VoicesView(player: makePlayer()) }
        }
        .tabViewStyle(.sidebarAdaptable)
    }

    private func destinations(_ view: some View, in stack: Binding<NavigationPath>) -> some View {
        view.legacyRecordControl(recorder)
            .navigationDestination(for: String.self) { id in RecordingView(id: id, player: makePlayer(), path: stack) }
            .navigationDestination(for: Evidence.self) { link in RecordingView(id: link.id, player: makePlayer(), initial: link.time, path: stack) }
            .navigationDestination(for: AskScope.self) { scope in AskView(scope: scope, path: stack).legacyRecordControl(recorder) }
    }

}

struct EmptyState: View {
    var text, icon: String
    var body: some View {
        ContentUnavailableView { Label(text, image: icon) }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.page)
    }
}

extension View {
    @ViewBuilder func recordControl(_ recorder: Recorder, visible: Bool) -> some View {
        if #available(iOS 26.1, *) {
            tabBarMinimizeBehavior(.onScrollDown)
                .tabViewBottomAccessory(isEnabled: visible) { CaptureBar(recorder: recorder) }
        } else if #available(iOS 26, *) {
            tabBarMinimizeBehavior(.onScrollDown)
                .tabViewBottomAccessory { CaptureBar(recorder: recorder) }
        } else { self }
    }

    func recordingSheet() -> some View { modifier(SheetCapture()) }

    @ViewBuilder func legacyRecordControl(_ recorder: Recorder) -> some View {
        if #available(iOS 26, *) { self }
        else {
            safeAreaInset(edge: .bottom, spacing: 0) { CaptureBar(recorder: recorder).background(.bar) }
        }
    }
}

private extension EnvironmentValues {
    @Entry var showingLive: Binding<Bool> = .constant(false)
}

private struct SheetCapture: ViewModifier {
    @State private var showing = false
    @Environment(\.dismiss) private var dismiss
    @Environment(Recorder.self) private var recorder
    func body(content: Content) -> some View {
        content.safeAreaInset(edge: .bottom, spacing: 0) {
            if recorder.active { CaptureBar(recorder: recorder).background(.bar) }
        }
        .environment(\.showingLive, $showing)
        .fullScreenCover(isPresented: $showing, onDismiss: { if recorder.saved != nil { dismiss() } }) { LiveRecordingView() }
        .onChange(of: recorder.active) { _, active in
            guard !active else { return }
            if showing { showing = false } else if recorder.saved != nil { dismiss() }
        }
    }
}

private struct CaptureBar: View {
    @Environment(\.showingLive) private var showing
    let recorder: Recorder
    var body: some View {
        Group {
            if recorder.active {
                HStack(spacing: 8) {
                    Button { showing.wrappedValue = true } label: {
                        HStack(spacing: 8) {
                            Circle().fill(recorder.state == .recording ? Color.accent : Color.dim).frame(width: 8, height: 8)
                            Text(recorder.state == .interrupted ? tr("已中断") : clock(recorder.seconds)).monospacedDigit().lineLimit(1).minimumScaleFactor(0.65)
                            Spacer(minLength: 0)
                        }.frame(minHeight: 44).contentShape(Rectangle())
                    }.buttonStyle(.plain)
                        .accessibilityLabel(recorder.state == .interrupted ? tr("已中断") : recorder.state == .recording ? tr("录音中") : tr("已暂停"))
                        .accessibilityValue(clock(recorder.seconds)).accessibilityIdentifier("show-recording")
                    Button {
                        if recorder.state == .recording { recorder.pause() } else { Task { await recorder.resume() } }
                    } label: {
                        Image(recorder.state == .recording ? "Pause" : "Play").frame(width: 44, height: 44)
                    }
                    .accessibilityLabel(recorder.state == .recording ? tr("暂停") : tr("继续录音"))
                    Button { Task { await recorder.stop() } } label: { Label(tr("停止"), image: "Stop").lineLimit(1).frame(minHeight: 26) }
                        .primaryCapture()
                }
                .disabled(recorder.state == .saving)
                .padding(.leading, 16).frame(maxWidth: 480)
            } else {
                Button { Task { await recorder.start() } } label: {
                    Label(tr("录音@@按钮"), image: "Microphone").lineLimit(1).frame(maxWidth: .infinity, minHeight: 26)
                }
                .primaryCapture()
                .frame(maxWidth: UIDevice.current.userInterfaceIdiom == .pad ? 320 : .infinity)
                .disabled(recorder.state != .idle)
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.xLarge)
        .padding(4).frame(maxWidth: .infinity)
    }
}

extension View {
    func primaryCapture() -> some View {
        buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.regular)
            .tint(Color(uiColor: UIColor(hex: 0x0071E3))).foregroundStyle(.white)
    }
}
