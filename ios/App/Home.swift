import SwiftUI

struct Home: View {
    @Environment(LibraryStore.self) private var store
    @State private var actions = RecordingActions()
    @State private var kind = ""
    @State private var folder = ""
    @State private var settings = false
    @State private var folders = false
    @State private var picking = false
    @State private var showingResults = false
    // Attach the searchable List after NavigationStack has installed the
    // large title. The startup recovery snapshot can already be populated.
    @State private var appeared = false
    @State private var margin: CGFloat = 0

    private struct Month: Identifiable {
        let id: String
        var items: [Recording]
    }

    private func groups(_ shelf: Shelf) -> [Month] {
        var result: [Month] = []
        for item in shelf.records {
            guard kind.isEmpty || kind == item.kind,
                  folder.isEmpty || item.folder == folder || item.folder.hasPrefix(folder + "/") else { continue }
            let title = store.query.isEmpty ? (item.recorded?.formatted(.dateTime.year().month(.wide)) ?? item.date) : ""
            if result.last?.id != title { result.append(Month(id: title, items: [])) }
            result[result.count - 1].items.append(item)
        }
        return result
    }

    var body: some View {
        @Bindable var store = store
        Group {
            if appeared, let shelf = store.shelf {
                let empty = shelf.records.isEmpty && store.query.isEmpty && kind.isEmpty && folder.isEmpty
                Group {
                    if empty { EmptyState(text: tr("暂无录音"), icon: "Playlist") }
                    else {
                        Group {
                            if UIDevice.current.userInterfaceIdiom == .pad {
                                listing(shelf)
                                    .contentMargins(.horizontal, margin, for: .scrollContent)
                                    .onGeometryChange(for: CGFloat.self) { max(0, ($0.size.width - 1120) / 2) } action: { margin = $0 }
                            } else { listing(shelf) }
                        }
                        .searchable(text: $store.query, placement: .navigationBarDrawer(displayMode: .always), prompt: tr("搜索录音"))
                    }
                }
                .toolbar {
                    // Keep room for the centered compact title on phones.
                    ToolbarItem(placement: UIDevice.current.userInterfaceIdiom == .phone ? .topBarLeading : .topBarTrailing) {
                        Menu {
                            Button { picking = true } label: { Label(tr("导入录音"), image: "Upload") }
                            Button { folders = true } label: { Label(tr("管理文件夹"), image: "Folder") }
                        } label: { Label(tr("更多选项"), image: "Add") }.accessibilityIdentifier("library-add")
                    }
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        if !empty { filter(shelf) }
                        Button { settings = true } label: {
                            Face(name: shelf.config.owner, owner: shelf.config.owner, size: 32)
                        }
                        .accessibilityLabel(tr("设置"))
                    }
                }
                .sheet(isPresented: $folders) { Folders(selection: $folder).recordingSheet() }
                .sheet(isPresented: $settings, onDismiss: { store.presentPendingGuide() }) { SettingsView().recordingSheet() }
            } else { ProgressView() }
        }
        .modifier(ImportMedia(showing: $picking, folder: folder))
        .onAppear { appeared = true }
        .onChange(of: store.query) { showingResults = false }
        .navigationTitle(tr("录音"))
        .navigationBarTitleDisplayMode(.large)
        .recordingActions(actions)
    }

    private func listing(_ shelf: Shelf) -> some View {
        let months = groups(shelf)
        return List {
            if !store.query.isEmpty {
                Find(query: store.query, ask: shelf.config.ask, showingResults: $showingResults) { settings = true }.id(store.query)
                if months.isEmpty && !showingResults { Text(tr("未找到「{0}」", store.query)).foregroundStyle(Color.dim).listRowBackground(Color.page) }
            }
            ForEach(showingResults ? [] : months) { month in
                Section {
                    ForEach(month.items) { item in
                        NavigationLink(value: item.id) {
                            RecordingRow(item: item, category: shelf.kind(item.kind))
                        }
                        .listRowInsets(EdgeInsets(top: 12, leading: 24, bottom: 12, trailing: 20))
                        .listRowSeparator(.hidden)
                        .listRowBackground(Color.page)
                        .contextMenu { actions.menu(item, store: store) }
                        .swipeActions(edge: .trailing, allowsFullSwipe: false) { actions.swipe(item) }
                        if let hit = item.hit {
                            Matches(item: item, query: store.query, match: hit)
                                .id([item.id, store.query]).listRowBackground(Color.page)
                        }
                    }
                } header: {
                    if !month.id.isEmpty {
                        Text(month.id).font(.heading).foregroundStyle(Color.ink).textCase(nil)
                            .listRowInsets(EdgeInsets(top: 12, leading: 24, bottom: 8, trailing: 20))
                    }
                }
            }
        }
        .listStyle(.plain).scrollContentBackground(.hidden).background(Color.page)
        .overlay {
            if months.isEmpty && store.query.isEmpty {
                ContentUnavailableView {
                    Label(tr("无符合条件的录音"), image: "Filter")
                }.allowsHitTesting(false)
            }
        }
    }

    private func filter(_ shelf: Shelf) -> some View {
        Menu {
            Picker(tr("类型"), selection: $kind) {
                Text(tr("全部")).tag("")
                ForEach(shelf.kinds) { category in Text(category.name).tag(category.id) }
                Text(tr("未分类")).tag("auto")
            }
            if !shelf.folders.isEmpty {
                Picker(tr("文件夹"), selection: $folder) {
                    Text(tr("全部")).tag("")
                    ForEach(shelf.folders, id: \.path) { Text($0.path).tag($0.path) }
                }
                .pickerStyle(.menu)
            }
            if !kind.isEmpty || !folder.isEmpty {
                Button(tr("清除筛选")) { kind = ""; folder = "" }
            }
        } label: {
            Label(tr("筛选录音"), image: "Filter").foregroundStyle(kind.isEmpty && folder.isEmpty ? Color.primary : Color.accent)
        }
    }
}

private struct RecordingRow: View {
    let item: Recording
    let category: String
    @Environment(LibraryStore.self) private var store
    @Environment(\.dynamicTypeSize) private var size
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(item.title).font(.name).foregroundStyle(Color.ink)
            if item.silent_sample == true { Text(tr("示例录音无声")).font(.label).foregroundStyle(Color.dim) }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) { metadata }.fixedSize(horizontal: true, vertical: false)
                VStack(alignment: .leading, spacing: 4) { metadata }
            }
            .font(.label)
            if let (title, progress) = item.processing(store.progress[item.id]) {
                ProgressView(value: progress) { Text(title) } currentValueLabel: {
                    Text(progress, format: .percent.precision(.fractionLength(0)))
                }
            } else if item.status == "failed" || !item.error.isEmpty {
                Text(item.error.isEmpty ? tr("处理失败") : item.error).foregroundStyle(.red)
            } else if item.audioOnly == true {
                Text(store.canTranscribe ? tr("待确认") : tr("未设置转写服务")).font(.label)
            } else if item.hit == nil && !item.summary.isEmpty {
                Text(item.summary).font(.label).lineSpacing(4).lineLimit(size.isAccessibilitySize ? nil : 2)
            }
        }
        .fixedSize(horizontal: false, vertical: true).foregroundStyle(Color.dim)
    }

    @ViewBuilder private var metadata: some View {
        Text(item.recorded?.formatted(.dateTime.month().day().hour().minute()) ?? item.date)
        Text(durationClock(item.duration)).font(.time)
        Text(category)
    }
}
