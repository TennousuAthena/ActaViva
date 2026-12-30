import SwiftUI

struct Evidence: Hashable {
    let id: String
    let time: Double?
}

struct Todo: Decodable, Identifiable {
    let id: Int
    let rec_id, text, owner, due: String
    let title: String?
    let t: Double?
    var status: String

    let owners: [String]
    func assigned(_ config: Configuration) -> [String] {
        owners.reduce(into: []) { result, label in
            let me = config.aliases.contains(label) || ["用户", "我", "Me"].contains(label) // i18n:off
            let name = me ? config.owner : label
            if !result.contains(name) { result.append(name) }
        }
    }
    @MainActor var deadline: String { Illustrations.shared.deadline(due) }
}

struct TodosView: View {
    @Environment(LibraryStore.self) private var store
    @Environment(\.dynamicTypeSize) private var size
    @State private var filter = "open"
    @State private var centered = false
    @State private var picked: String?
    @State private var removed: Todo?
    private var me: String { store.shelf?.config.owner ?? tr("我") }
    private var selected: String { picked ?? me }
    private var rows: [Todo] { store.shelf?.todos ?? [] }
    private func people(_ item: Todo) -> [String] {
        guard let config = store.shelf?.config else { return [] }
        let list = item.assigned(config)
        return list.isEmpty ? [tr("未指定")] : list
    }

    var body: some View {
        // In a centered navigation stack the title sits at the column edge.
        // A plain List also has a separate inset on each row and header.
        let inset: EdgeInsets? = centered ? EdgeInsets(top: 8, leading: 0, bottom: 8, trailing: 0) : nil
        let assigned = rows.filter { selected.isEmpty || people($0).contains(selected) }
        let visible = assigned.filter { filter == "all" || $0.status == filter }
        let groups = Dictionary(grouping: visible, by: \.rec_id)
        let ids = visible.map(\.rec_id).reduce(into: [String]()) { if !$0.contains($1) { $0.append($1) } }
        List {
            if !rows.isEmpty {
                Picker(tr("状态"), selection: $filter) {
                    Text(tr("未完成")).tag("open")
                    Text(tr("已完成")).tag("done")
                    Text(tr("全部")).tag("all")
                }.pickerStyle(.segmented).listRowBackground(Color.page).listRowSeparator(.hidden).listRowInsets(inset)
            }
            ForEach(ids, id: \.self) { id in
                let items = groups[id] ?? []
                Section {
                    ForEach(items) { item in
                        row(item).listRowBackground(Color.page).listRowSeparator(.hidden).listRowInsets(inset)
                            .swipeActions { remove(item) }.contextMenu { remove(item) }
                    }
                } header: {
                    Text(items.first?.title ?? "").font(.heading).foregroundStyle(Color.ink).textCase(nil).listRowInsets(inset)
                }
            }
        }
        .listStyle(.plain).scrollContentBackground(.hidden).background(Color.page)
        .contentMargins(.horizontal, centered ? 0 : nil, for: .scrollContent)
        .onGeometryChange(for: Bool.self) { $0.size.width >= 760 } action: { centered = $0 }
        .overlay {
            if visible.isEmpty {
                let message = assigned.isEmpty ? tr("暂无待办") : filter == "open" ? tr("全部已完成") : tr("暂无已完成事项")
                ContentUnavailableView { Label(message, image: "Checklist") }.allowsHitTesting(false)
            }
        }
        .safeAreaInset(edge: .bottom) {
            if let removed {
                Button { Task { if await store.setTodo(removed, status: removed.status) { self.removed = nil } } } label: {
                    Label(tr("撤销移出待办"), image: "Undo")
                }.buttonStyle(.bordered).padding(8)
            }
        }
        .navigationTitle(tr("待办"))
        .toolbar {
            if !rows.isEmpty {
                Menu {
                    let counts = Dictionary(grouping: rows.flatMap(people), by: { $0 })
                    Picker(tr("负责人"), selection: Binding(get: { selected }, set: { picked = $0 == me ? nil : $0 })) {
                        Text(tr("{0}（{1}）", tr("所有人"), String(rows.count))).tag("")
                        ForEach([me] + counts.keys.filter { $0 != me && $0 != tr("未指定") }.sorted() + (counts[tr("未指定")] == nil ? [] : [tr("未指定")]), id: \.self) { name in
                            Text(tr("{0}（{1}）", name, String(counts[name]?.count ?? 0))).tag(name)
                        }
                    }
                } label: {
                    HStack(spacing: 6) {
                        Image("User")
                        Text(selected.isEmpty ? tr("所有人") : selected).font(.strong)
                    }
                }
            }
        }
    }

    private func row(_ item: Todo) -> some View {
        let done = item.status == "done"
        return HStack(alignment: .top, spacing: 8) {
            Button { Task { _ = await store.setTodo(item, status: done ? "open" : "done") } } label: {
                Image(done ? "CheckCircle" : "Record").frame(width: 44, height: 44)
                    .foregroundStyle(done ? Color.accent : Color.dim)
            }.accessibilityIdentifier("check-todo").accessibilityLabel(done ? tr("未完成") : tr("已完成")).buttonStyle(.plain)
            NavigationLink(value: Evidence(id: item.rec_id, time: item.t)) {
                VStack(alignment: .leading, spacing: 8) {
                    Text(item.text.replacing(/[。.]+$/, with: "")).font(.reading).strikethrough(done).foregroundStyle(done ? Color.dim : Color.ink)
                    let layout = size.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(spacing: 12))
                    layout {
                        HStack(spacing: 4) {
                            if let first = people(item).first, first != tr("未指定") { Face(name: first, owner: me, size: 20) }
                            Text(people(item).formatted(.list(type: .and))).foregroundStyle(people(item).contains(me) ? Color.accent : Color.dim)
                        }
                        if !item.due.isEmpty { Text(item.deadline).accessibilityHint(item.due) }
                        if let time = item.t {
                            HStack(spacing: 4) { Image("Play"); Text(clock(time)).font(.time) }.fixedSize()
                        }
                    }.font(.label).foregroundStyle(Color.dim)
                }.fixedSize(horizontal: false, vertical: true).padding(.vertical, 8)
            }.accessibilityIdentifier("todo-evidence")
        }
    }
    private func remove(_ item: Todo) -> some View {
        Button(role: .destructive) { Task { if await store.setTodo(item, status: "dismissed") { removed = item } } } label: {
            Label(tr("移出待办"), image: "Trash2")
        }
    }
}
