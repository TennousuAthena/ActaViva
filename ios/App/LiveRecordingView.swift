import SwiftUI

struct LiveRecordingView: View {
    @Environment(Recorder.self) private var recorder
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var packs = false
    private var title: String {
        switch recorder.state {
        case .paused: tr("已暂停")
        case .interrupted: tr("已中断")
        case .saving: tr("正在保存录音")
        default: tr("录音中")
        }
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 16) {
                if recorder.preview == nil { Spacer() }
                VStack(spacing: 12) {
                    Text(clock(recorder.seconds)).font(.largeTitle.bold().monospacedDigit()).lineLimit(1).minimumScaleFactor(0.55)
                    HStack(spacing: 12) {
                        Image("Microphone").foregroundStyle(Color.dim)
                        ProgressView(value: recorder.level).tint(Color.accent).accessibilityLabel(tr("麦克风"))
                    }.frame(maxWidth: 256)
                }
                if let preview = recorder.preview {
                    if preview.usesSystemLanguage {
                        Text(systemLanguageNotice).font(.label).foregroundStyle(Color.dim).padding(.horizontal, 20)
                    }
                    if let notice = preview.notice, !notice.isEmpty, !preview.failed {
                        HStack(spacing: 12) {
                            Text(notice).font(.label).foregroundStyle(Color.dim)
                            if store.shelf?.config.tinyAvailable == true {
                                Button(tr("下载语言包")) { packs = true }.buttonStyle(.bordered).accessibilityIdentifier("live-notice-packs")
                            }
                        }.padding(.horizontal, 20)
                    }
                    if preview.failed {
                        HStack {
                            Text(preview.notice ?? tr("实时转写中断，录音不受影响")).font(.label)
                            Button(tr("重试")) { preview.start(from: recorder.frames) }.buttonStyle(.bordered)
                        }.padding(.horizontal, 20)
                    }
                    LivePages(preview: preview)
                } else {
                    Text(tr("录完后转写")).font(.reading).foregroundStyle(Color.dim)
                    if let config = store.shelf?.config, config.tinyAvailable == true, config.tinySelected == true,
                       config.tinyReady != true, config.asr.url.isEmpty {
                        Button(tr("下载语言包")) { packs = true }
                            .buttonStyle(.bordered)
                            .accessibilityIdentifier("live-download-packs")
                    }
                    Spacer()
                }
            }
            .frame(maxWidth: 1120).frame(maxWidth: .infinity).background(Color.page)
            .navigationTitle(title).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .topBarLeading) { Button(tr("返回")) { dismiss() } } }
            .sheet(isPresented: $packs) {
                NavigationStack {
                    LanguagePacksView()
                        .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { packs = false } } }
                }
            }
            .safeAreaInset(edge: .bottom) {
                HStack(spacing: 16) {
                    Button {
                        if recorder.state == .recording { recorder.pause() } else { Task { await recorder.resume() } }
                    } label: {
                        Label(recorder.state == .recording ? tr("暂停") : tr("继续"), image: recorder.state == .recording ? "Pause" : "Play")
                            .frame(maxWidth: .infinity, minHeight: 32)
                    }.buttonStyle(.bordered).buttonBorderShape(.capsule)
                    Button { Task { await recorder.stop() } } label: {
                        Label(tr("停止"), image: "Stop").frame(maxWidth: .infinity, minHeight: 32)
                    }.primaryCapture()
                }.lineLimit(1).minimumScaleFactor(0.6).disabled(recorder.state == .saving).frame(maxWidth: 440).padding(.horizontal, 24).padding(.vertical, 8)
            }
        }
    }
}

private struct LivePages: View {
    enum Page { case transcript, map, highlights }
    let preview: LiveTranscript
    @State private var page = Page.transcript
    @State private var selected: Int?
    @State private var search = ""
    @State private var filter: String?
    @State private var searching = false
    @Environment(LibraryStore.self) private var store

    var body: some View {
        GeometryReader { proxy in
            let wide = proxy.size.width >= 840
            HStack(alignment: .top, spacing: 0) {
                if wide {
                    VStack(alignment: .leading, spacing: 12) {
                        Text(tr("原文")).font(.heading).padding(.horizontal, 24)
                        transcript
                    }
                }
                VStack(spacing: 12) {
                    Picker(tr("内容"), selection: Binding(get: { wide && page == .transcript ? .map : page }, set: { page = $0 })) {
                        if !wide { Text(tr("原文")).tag(Page.transcript) }
                        Text(tr("思维导图")).tag(Page.map)
                        Text(tr("要点")).tag(Page.highlights)
                    }.pickerStyle(.segmented).padding(.horizontal, 24)
                    if !wide && page == .transcript { transcript }
                    else if preview.topics.isEmpty { EmptyState(text: tr("等待首个议题"), icon: "Bulb2") }
                    else {
                        FollowingScroll(revision: preview.turns.count, draft: "", selected: nil) {
                            TopicOutline(topics: preview.topics, active: preview.topics.indices.last, highlights: page == .highlights,
                                         names: preview.turns.map(\.displayName)) { point in
                                filter = nil; search = ""; searching = false
                                if !wide { page = .transcript }
                                selected = point.index
                            }
                        }.id(page)
                    }
                }
            }
        }
        .toolbar {
            ToolbarItemGroup(placement: .topBarTrailing) {
                Button {
                    page = .transcript; searching.toggle(); search = ""
                } label: { Label(tr("搜索"), image: "Search") }.keyboardShortcut("f", modifiers: .command)
                Menu {
                    Picker(tr("按说话人筛选"), selection: $filter) {
                        Text(tr("全部")).tag(nil as String?)
                        ForEach(Set(preview.turns.map(\.displayName)).sorted(), id: \.self) { Text($0).tag(Optional($0)) }
                    }
                    Section(tr("发言时间轴")) {
                        ForEach(preview.turns) { turn in
                            Button { filter = nil; search = ""; page = .transcript; selected = turn.index } label: {
                                Text(turn.displayName); Text(clock(turn.start))
                            }
                        }
                    }
                } label: { Label(tr("按说话人筛选"), image: "Filter") }
            }
        }.onChange(of: filter) { _, _ in page = .transcript }
    }
    private var matching: [LiveTurn] {
        preview.turns.filter { (filter == nil || filter == $0.displayName) && (search.isEmpty || $0.text.localizedCaseInsensitiveContains(search)) }
    }
    @ViewBuilder private var transcript: some View {
        if searching { TextField(tr("搜索"), text: $search).textFieldStyle(.roundedBorder).padding(.horizontal, 24) }
        let lines = matching
        let draft = search.isEmpty && filter == nil ? preview.draft : ""
        if lines.isEmpty && draft.isEmpty {
            EmptyState(text: preview.turns.isEmpty ? tr("等待发言") : tr("无匹配发言"), icon: "Soundwave")
        } else {
            FollowingScroll(revision: lines.count, draft: draft, selected: selected) {
                ForEach(lines.indices, id: \.self) { i in
                    let turn = lines[i]
                    let first = i == 0 || lines[i-1].displayName != turn.displayName || turn.index != lines[i-1].index + 1
                    VStack(alignment: .leading, spacing: 8) {
                        if first {
                            HStack(spacing: 8) {
                                Face(name: turn.displayName, owner: store.shelf?.config.owner ?? tr("我"), size: 28)
                                Text(turn.displayName).font(.name)
                                Spacer()
                                Text(clock(turn.start)).font(.time).foregroundStyle(Color.dim)
                            }.padding(.top, i == 0 ? 0 : 12)
                        }
                        Text(turn.text).font(.reading).lineSpacing(6).textSelection(.enabled)
                            .foregroundStyle(selected == turn.index ? Color.accent : Color.ink)
                    }.id(turn.index)
                }
                if !draft.isEmpty { Text(draft).font(.reading).lineSpacing(6).foregroundStyle(Color.dim).accessibilityIdentifier("draft") }
            }.onChange(of: selected) { _, index in
                if index != nil { clearHighlight(index) }
            }.onAppear { clearHighlight(selected) }
        }
    }
    private func clearHighlight(_ index: Int?) {
        guard let index else { return }
        Task {
            try? await Task.sleep(for: .seconds(3))
            if selected == index { selected = nil }
        }
    }
}

private struct FollowingScroll<Content: View>: View {
    let revision: Int
    let draft: String
    let selected: Int?
    @ViewBuilder let content: () -> Content
    @State private var following = true
    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) {
                    content()
                    Color.clear.frame(height: 1).id("latest")
                }.padding(.horizontal, 24).padding(.vertical, 12)
            }
            .onScrollPhaseChange { _, phase in if phase == .interacting { following = false } }
            .onChange(of: revision, initial: true) { _, _ in if following && selected == nil { proxy.scrollTo("latest", anchor: .bottom) } }
            .onChange(of: draft) { _, _ in if following { proxy.scrollTo("latest", anchor: .bottom) } }
            .onChange(of: selected, initial: true) { _, index in
                if let index { following = false; proxy.scrollTo(index, anchor: .center) }
            }
            .safeAreaInset(edge: .bottom) {
                if !following {
                    Button { following = true; proxy.scrollTo("latest", anchor: .bottom) } label: {
                        Label(tr("回到最新"), image: "ArrowDown")
                    }.buttonStyle(.bordered)
                }
            }
        }
    }
}

struct TopicOutline: View {
    typealias Point = MapBranch.Point
    let topics: [MapBranch]
    var active: Int?
    var bilateral = false
    var highlights = false
    var names: [String] = []
    let jump: (Point) -> Void
    @State private var folded = Set<Int>()
    private struct Group { let name: String; let items: [(String, Point)] }
    private var groups: [Group] {
        let items = topics.flatMap { topic in topic.points.map { (topic.title, $0) } }
        return [("decision", tr("决定@@导图")), ("action", tr("待办@@导图")), ("question", tr("问题@@导图")), ("", tr("其他要点"))].compactMap { kind, name in
            let match = items.filter { kind.isEmpty ? !["decision", "action", "question", "subject"].contains($0.1.kind ?? "") : $0.1.kind == kind }
            return match.isEmpty ? nil : Group(name: name, items: match)
        }
    }
    var body: some View {
        if highlights {
            let groups = groups
            if groups.isEmpty { Text(tr("等待首个议题")).foregroundStyle(Color.dim) }
            ForEach(groups.indices, id: \.self) { i in
                VStack(alignment: .leading, spacing: 8) {
                    Text(groups[i].name).font(.heading).padding(.top, 12)
                    ForEach(groups[i].items.indices, id: \.self) { j in
                        let (topic, point) = groups[i].items[j]
                        row(point, topic: topic)
                    }
                }
            }
        } else {
            ForEach(topics.indices, id: \.self) { i in
                let topic = topics[i]
                HStack(alignment: .top, spacing: 16) {
                    let left = bilateral && i % 2 == 0
                    if bilateral {
                        if left { branch(topic, i) } else { Color.clear.frame(maxWidth: .infinity) }
                    }
                    VStack(spacing: 4) {
                        if let first = topic.points.first {
                            Button(clock(first.start)) { jump(first) }.font(.time).tint(Color.accent).dynamicTypeSize(...DynamicTypeSize.xxLarge)
                        }
                        Circle().fill(i == active ? Color.accent : Color.dim).frame(width: 8, height: 8)
                        HStack { Divider() }.frame(maxHeight: .infinity)
                    }.fixedSize(horizontal: true, vertical: false)
                    if left { Color.clear.frame(maxWidth: .infinity) } else { branch(topic, i) }
                }.padding(.vertical, 8)
            }
        }
    }
    private func branch(_ topic: MapBranch, _ i: Int) -> some View {
        DisclosureGroup(isExpanded: Binding(get: { !folded.contains(i) }, set: { open in
            if open { folded.remove(i) } else { folded.insert(i) }
        })) {
            ForEach(topic.points.indices, id: \.self) { j in
                let point = topic.points[j]
                if point.kind != "subject" { row(point) }
            }
        } label: { Text(topic.title).font(.heading).foregroundStyle(i == active ? Color.accent : Color.ink) }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
    private func row(_ point: Point, topic: String? = nil) -> some View {
        Button { jump(point) } label: {
            VStack(alignment: .leading, spacing: 4) {
                if let title = point.label, !title.isEmpty { Text(title).font(.strong) }
                Text(point.text).font(.reading).lineSpacing(6).fixedSize(horizontal: false, vertical: true)
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    if let topic {
                        if names.indices.contains(point.index) { Text(names[point.index]) }
                        Text(topic)
                    }
                    Text(clock(point.start)).foregroundStyle(Color.accent)
                }.font(.label).foregroundStyle(Color.dim)
            }.frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 6).contentShape(Rectangle())
        }.buttonStyle(.plain).multilineTextAlignment(.leading).accessibilityIdentifier("point-" + String(point.index))
    }
}
