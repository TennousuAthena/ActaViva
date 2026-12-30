import SwiftUI

struct RecordingView: View {
    private enum Page { case notes, transcript, map }
    let id: String
    @Environment(LibraryStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var actions = RecordingActions()
    @State var player: Playback
    var initial: Double?
    @Binding var path: NavigationPath
    @State private var linkTime: Double?
    @State private var speaker: Int?
    @State private var insights = false
    @State private var copied = false
    @State private var page = Page.notes
    @State private var detail: Detail?
    @State private var loadFailure: String?
    @Environment(Recorder.self) private var recorder

    var body: some View {
        Group {
            if let detail {
                GeometryReader { proxy in
                    if page == .map, let topics = detail.topics, !topics.isEmpty {
                        VStack(spacing: 16) {
                            if detail.item.silent_sample == true { Text(tr("示例录音无声")).font(.label).foregroundStyle(Color.dim) }
                            picker(wide: proxy.size.width >= 840).padding(.horizontal, 24)
                            RecordingMap(topics: topics, position: player.position) { jump($0) }
                        }
                    } else if proxy.size.width >= 840 {
                        HStack(alignment: .top, spacing: 0) {
                            ScrollView {
                                VStack(alignment: .leading, spacing: 32) {
                                    header(detail)
                                    if hasMap { picker(wide: true) }
                                    NotesView(detail: detail, player: player)
                                }
                                .readingInsets()
                            }
                            transcript(detail, wide: true)
                        }
                    } else if page == .notes {
                        ScrollView {
                            VStack(alignment: .leading, spacing: 32) {
                                header(detail)
                                picker(wide: false)
                                NotesView(detail: detail, player: player)
                            }
                            .readingInsets()
                        }
                    } else { transcript(detail, wide: false) }
                }
                .frame(maxWidth: 1120)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Menu {
                            actions.menu(detail.item, store: store)
                            Button { player.pause(); insights = true } label: { Label(tr("洞察"), image: "Bulb") }
                            if detail.notes != nil {
                                Button { copyNotes() } label: { Label(tr("复制纪要"), image: "Copy") }
                            }
                            ShareLink(item: MarkdownFile(id: id, title: detail.item.title), preview: SharePreview(detail.item.title)) {
                                Label(tr("导出 Markdown"), image: "Upload")
                            }
                            if detail.undo && !detail.item.busy { undoButton }
                        } label: { Label(tr("更多"), image: "More") }
                    }
                }
                .sheet(isPresented: shown($speaker)) {
                    if let speaker { SpeakerSheet(detail: detail, number: speaker, player: player.preview()).recordingSheet() }
                }
                .sheet(isPresented: $insights) {
                    InsightsView(detail: detail) { link in
                        if link.id == id { jump(link.time ?? 0) } else { path.append(link) }
                    }.recordingSheet()
                }
            } else if let loadFailure { EmptyState(text: loadFailure, icon: "Playlist") }
            else { ProgressView() }
        }
        .foregroundStyle(Color.ink)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(recorder.active ? .visible : .hidden, for: .tabBar)
        .playbackBar(player, recorder: recorder)
        .background(Color.page)
        .recordingActions(actions) { player.pause(); dismiss() }
        .task(id: store.revisions[id]) {
            do {
                let result: Detail = try await Library.shared.call("detail", ["id": id])
                try Task.checkCancellation()
                if detail?.audio != result.audio { await player.load(result.audio, total: result.item.duration) }
                try Task.checkCancellation()
                if detail == nil {
                    if result.notes == nil || initial != nil { page = .transcript }
                    if let initial { player.seek(initial) }
                }
                detail = result
            } catch { if !Task.isCancelled { detail = nil; loadFailure = error.localizedDescription } }
        }
        .onDisappear { player.pause() }
        .alert(tr("已复制"), isPresented: $copied) { Button(tr("确定"), role: .cancel) {} }
    }

    private var hasMap: Bool { detail?.topics?.isEmpty == false }
    private func jump(_ seconds: Double) {
        linkTime = seconds
        player.seek(seconds)
        page = .transcript
    }
    private func copyNotes() {
        Task {
            do {
                let text: String = try await Library.shared.call("copyNotes", ["id": id])
                UIPasteboard.general.string = text
                copied = true
            } catch { store.failure = error.localizedDescription }
        }
    }
    private var undoButton: some View {
        Button {
            Task {
                do {
                    let _: Int = try await Library.shared.call("undo", ["id": id])
                    store.changed(.init(name: "recording", id: id))
                } catch { store.failure = error.localizedDescription }
            }
        } label: { Label(tr("撤销上次修改"), image: "Undo") }
    }
    private var owner: String { store.shelf?.config.owner ?? tr("我") }

    private func header(_ detail: Detail) -> some View {
        let item = detail.item
        return VStack(alignment: .leading, spacing: 8) {
            Text(item.title).font(.title)
            if item.silent_sample == true { Text(tr("示例录音无声")).font(.label).foregroundStyle(Color.dim) }
            let date = item.recorded?.formatted(.dateTime.month().day().weekday().hour().minute()) ?? item.date
            let duration = Duration.seconds(item.duration).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .abbreviated, maximumUnitCount: 1))
            Text(tr("{0} · {1}@@录音日期和时长", date, duration)).font(.label).foregroundStyle(Color.dim)
            if let gap = detail.gapNotice, !gap.isEmpty {
                Text(gap).font(.label).foregroundStyle(Color.dim).accessibilityIdentifier("gap-notice")
            }
            if let gaps = detail.interruptions, !gaps.isEmpty {
                DisclosureGroup(tr("录音中断 {0} 次", String(gaps.count))) {
                    ForEach(gaps.indices, id: \.self) { index in
                        let gap = gaps[index]
                        let start = Date(timeIntervalSince1970: gap.interrupted).formatted(date: .abbreviated, time: .standard)
                        let end = gap.resumed.map { Date(timeIntervalSince1970: $0).formatted(date: .abbreviated, time: .standard) } ?? tr("未恢复")
                        Text(tr("{0} · {1} 至 {2}", clock(Double(gap.frame) / 16000), start, end))
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }.font(.label).foregroundStyle(Color.dim)
            }
            if detail.undo && !item.busy {
                HStack { Text(tr("原文已修改")).foregroundStyle(Color.dim); undoButton }.font(.label)
            }
            if !detail.lines.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 16) {
                        ForEach(detail.speakersInOrder, id: \.self) { index in
                            let name = detail.name(index, owner: owner)
                            Button { player.pause(); speaker = index } label: {
                                HStack(spacing: 8) { Face(name: name, owner: owner, size: 20); Text(name).font(.strong) }
                            }.buttonStyle(.plain).accessibilityIdentifier("speaker-" + String(index))
                        }
                    }
                }.padding(.top, 8)
            }
        }
    }

    private func picker(wide: Bool) -> some View {
        Picker(tr("内容"), selection: Binding(get: { wide && page == .transcript ? Page.notes : page }, set: { page = $0 })) {
            Text(tr("纪要")).tag(Page.notes)
            if !wide { Text(tr("原文")).tag(Page.transcript) }
            if hasMap { Text(tr("思维导图")).tag(Page.map) }
        }
        .pickerStyle(.segmented)
    }

    private func transcript(_ detail: Detail, wide: Bool) -> some View {
        Transcript(detail: detail, owner: owner, player: player, initial: linkTime ?? initial, showSpeaker: { player.pause(); speaker = $0 }) {
            if wide { Text(tr("原文")).font(.heading) }
            else { header(detail); picker(wide: false) }
        }
    }
}

private extension View {
    @ViewBuilder func playbackBar(_ player: Playback, recorder: Recorder) -> some View {
        if recorder.active { legacyRecordControl(recorder) }
        else if #available(iOS 26, *) {
            safeAreaBar(edge: .bottom, spacing: 0) { PlayerBar(player: player) }
        } else {
            safeAreaInset(edge: .bottom, spacing: 0) { PlayerBar(player: player) }
        }
    }

    func readingInsets() -> some View {
        padding(.horizontal, 24).padding(.top, 8).padding(.bottom, 32)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct Transcript<Header: View>: View {
    let detail: Detail
    let owner: String
    let player: Playback
    @Environment(Recorder.self) private var recorder
    let initial: Double?
    let showSpeaker: (Int) -> Void
    @State private var edit: PassageEdit?
    @Environment(LibraryStore.self) private var store
    @State private var models = false
    @State private var packs = false
    @State private var confirmRetranscribe = false
    @ViewBuilder let header: () -> Header
    @State private var following = true

    private var tinyMode: Bool {
        store.shelf?.config.tinyAvailable == true && store.shelf?.config.tinySelected == true && store.shelf?.config.asr.url.isEmpty == true
    }

    private func retryTranscribe() {
        Task {
            do {
                let _: Bool = try await Library.shared.call("requeue", ["id": detail.item.id, "value": "transcribe"])
                store.changed(.init(name: "recording", id: detail.item.id))
            } catch { store.failure = error.localizedDescription }
        }
    }

    private struct Playhead: Equatable { let line: Int?; let seek: Int }

    // Find the latest turn at the current position without scanning an entire meeting on every tick.
    private var current: Int? {
        let position = player.duration > 0 ? player.position : initial ?? 0
        guard (initial != nil || player.playing || position > 0), player.duration == 0 || position < player.duration else { return nil }
        var lower = 0, upper = detail.lines.count
        while lower < upper {
            let mid = (lower + upper) / 2
            if detail.lines[mid].start <= position { lower = mid + 1 } else { upper = mid }
        }
        return lower == 0 ? nil : detail.lines[lower - 1].idx
    }

    var body: some View {
        let active = current
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 32) {
                    header()
                    if let gap = detail.gapNotice, !gap.isEmpty, !detail.lines.isEmpty {
                        VStack(alignment: .leading, spacing: 8) {
                            Text(gap).font(.label).foregroundStyle(Color.dim).accessibilityIdentifier("transcript-gap-notice")
                            HStack(spacing: 12) {
                                if tinyMode {
                                    Button(tr("下载语言包")) { packs = true }
                                        .buttonStyle(.bordered)
                                        .accessibilityIdentifier("gap-download-packs")
                                }
                                Button(tr("重新转写")) { confirmRetranscribe = true }
                                    .buttonStyle(.bordered)
                                    .disabled(detail.item.busy)
                                    .accessibilityIdentifier("gap-retry")
                            }
                        }
                    }
                    if detail.lines.isEmpty {
                        VStack(alignment: .leading, spacing: 12) {
                            if !detail.item.error.isEmpty {
                                Text(detail.item.error).foregroundStyle(.red)
                                if store.shelf?.config.asr.reach?.location == "device" { NetworkHelp() }
                                HStack(spacing: 12) {
                                    if tinyMode {
                                        Button(tr("下载语言包")) { packs = true }
                                            .buttonStyle(.bordered)
                                            .accessibilityIdentifier("error-download-packs")
                                        Button(tr("重试")) { retryTranscribe() }
                                            .buttonStyle(.bordered)
                                            .disabled(detail.item.busy)
                                            .accessibilityIdentifier("error-retry")
                                    } else if store.shelf?.audioOnly?.contains(detail.item.id) == true {
                                        Button(tr("重新处理")) { models = true }
                                    }
                                }
                            } else if detail.item.audioOnly == true {
                                let missing = !store.canTranscribe
                                if missing && tinyMode {
                                    Text(tr("下载语言包后可在本机转写")).foregroundStyle(Color.dim)
                                    HStack(spacing: 12) {
                                        Button(tr("下载语言包")) { packs = true }
                                            .tint(.accent)
                                            .accessibilityIdentifier("audio-only-download-packs")
                                        Button(tr("前往设置")) { models = true }
                                    }
                                } else {
                                    Text(missing ? tr("未设置转写服务") : tr("待确认")).foregroundStyle(Color.dim)
                                    Button(missing ? tr("前往设置") : tr("处理录音")) { models = true }.tint(.accent)
                                }
                            } else { Text(tr("暂无原文")).foregroundStyle(Color.dim) }
                        }
                    }
                    if detail.lines.isEmpty, let preview = detail.preview, !preview.isEmpty {
                        DisclosureGroup(tr("实时转写片段")) {
                            ForEach(preview) { line in
                                VStack(alignment: .leading, spacing: 8) {
                                    Text(line.displayName).font(.strong)
                                    Text(line.text).font(.reading).lineSpacing(6)
                                }.frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 8)
                            }
                        }
                    }
                    LazyVStack(alignment: .leading, spacing: 24) {
                        ForEach(detail.lines) { line in
                            turn(line, active: line.idx == active).id(line.idx)
                        }
                    }
                }
                .readingInsets().id("transcript-start")
            }
            .sheet(item: $edit) { edit in PassageEditor(detail: detail, edit: edit).recordingSheet() }
            .sheet(isPresented: $models) { SettingsView(audioIDs: [detail.item.id]).recordingSheet() }
            .sheet(isPresented: $packs) {
                NavigationStack {
                    LanguagePacksView()
                        .toolbar { ToolbarItem(placement: .confirmationAction) { Button(tr("完成")) { packs = false } } }
                }.recordingSheet()
            }
            .alert(tr("重新转写？"), isPresented: $confirmRetranscribe) {
                Button(tr("取消"), role: .cancel) {}
                Button(tr("重新转写"), role: .destructive) { retryTranscribe() }
            } message: { Text(tr("重新转写会替换原文和纪要。")) }
            .onScrollPhaseChange { _, phase in
                if phase == .interacting { following = false }
            }
            .onChange(of: Playhead(line: active, seek: player.seekRevision), initial: true) { before, now in
                if before.seek != now.seek {
                    following = true
                    // A paused seek to zero has no highlighted line. Target the
                    // persistent container even if the first turn has scrolled out.
                    if player.position <= (detail.lines.first?.start ?? 0) || now.line == detail.lines.first?.id {
                        proxy.scrollTo("transcript-start", anchor: .top)
                    } else if let target = now.line ?? detail.lines.last?.id {
                        proxy.scrollTo(target, anchor: .center)
                    }
                } else if following, let active {
                    withAnimation { proxy.scrollTo(active, anchor: initial == nil ? nil : .center) }
                }
            }
        }
    }

    private func editLine(_ line: Detail.Line, split: Bool) {
        player.pause()
        edit = PassageEdit(detail.item.id, line: line, split: split)
    }
    private func turn(_ line: Detail.Line, active: Bool) -> some View {
        let name = detail.name(line.speaker, owner: owner)
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Face(name: name, owner: owner, size: 24)
                Text(name).font(.strong)
                Text(clock(line.start)).font(.time).foregroundStyle(active ? Color.accent : Color.dim)
            }
            Text(line.text).font(.reading).lineSpacing(6).foregroundStyle(active ? Color.accent : Color.ink)
        }
        .contentShape(Rectangle())
        .contextMenu {
            if detail.item.busy { Text(tr("正在处理，完成后可修改原文")) }
            else {
                Button(tr("修改本段")) { editLine(line, split: false) }
                Button(tr("更改说话人")) { editLine(line, split: false) }
                Button(tr("拆分")) { editLine(line, split: true) }.disabled(line.text.count < 2)
                Button(tr("说话人")) { showSpeaker(line.speaker) }
            }
            Button(tr("复制本段")) { UIPasteboard.general.string = line.text }
        }
        .onTapGesture { if player.duration > 0 && !recorder.active { Task { await player.play(at: line.start) } } }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(player.duration > 0 && !recorder.active ? .isButton : [])
    }
}

private struct NotesView: View {
    let detail: Detail
    let player: Playback
    @Environment(Recorder.self) private var recorder

    var body: some View {
        VStack(alignment: .leading, spacing: 48) {
            if let notes = detail.notes {
                if !notes.summary.isEmpty { Text(notes.summary).font(.reading).lineSpacing(6).textSelection(.enabled) }
                if let topics = notes.topics, !topics.isEmpty {
                    VStack(alignment: .leading, spacing: 24) {
                        Text(tr("议题")).font(.heading)
                        ForEach(topics.indices, id: \.self) { index in
                            let topic = topics[index]
                            VStack(alignment: .leading, spacing: 8) {
                                line(topic.title, topic.start, font: .name)
                                if !topic.summary.isEmpty {
                                    Text(topic.summary).font(.reading).foregroundStyle(Color.dim).lineSpacing(6).textSelection(.enabled)
                                }
                                points(topic.points)
                            }
                        }
                    }
                }
                section(tr("结论"), notes.conclusions)
                section(tr("待办"), notes.todos)
                section(tr("待确认"), notes.questions)
            } else { Text(tr("暂无纪要")).foregroundStyle(Color.dim) }
        }
    }

    @ViewBuilder private func section(_ title: String, _ items: [Detail.Point]?) -> some View {
        if let items, !items.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Text(title).font(.heading).padding(.bottom, 8)
                points(items)
            }
        }
    }

    @ViewBuilder private func points(_ points: [Detail.Point]?) -> some View {
        if let points {
            ForEach(points.indices, id: \.self) { index in
                let point = points[index]
                line(point.text, point.t, font: .reading)
                if point.owner != nil || point.due != nil {
                    HStack { Text(point.owner ?? ""); Text(point.due ?? "") }.font(.label).foregroundStyle(Color.dim)
                }
            }
        }
    }

    private func line(_ text: String, _ at: Double?, font: Font) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 16) {
            Text(text).font(font).lineSpacing(6).textSelection(.enabled)
            Spacer(minLength: 0)
            if let at, player.duration > 0 && !recorder.active {
                Button { Task { await player.play(at: at) } } label: {
                    Text(clock(at)).font(.time).foregroundStyle(Color.accent).frame(minWidth: 44, minHeight: 44, alignment: .trailing)
                        .contentShape(Rectangle())
                }.buttonStyle(.plain).padding(.vertical, -4)
            }
        }.frame(minHeight: 32)
    }
}
