import SwiftUI

struct Match: Decodable {
    struct Line: Decodable, Identifiable {
        let idx: Int
        let start: Double
        let who, text: String
        var id: Int { idx }
    }
    struct Note: Decodable { let text: String; let t: Double? }
    let lines: [Line]?
    let notes: [Note]?
    let total: Int
}

struct Matches: View {
    let item: Recording
    let query: String
    let match: Match
    @State private var next: [Match.Line] = []
    @State private var loading = false
    @State private var end = false
    @State private var failure: String?
    private struct Request: Encodable { let id, value: String; let index: Int }
    private struct Page: Decodable { let recordings: [Match]? }

    var body: some View {
        let lines = (match.lines ?? []) + next
        ForEach(lines) { line in Moment(id: item.id, start: line.start, speaker: line.who, text: line.text) }
        ForEach(Array((match.notes ?? []).enumerated()), id: \.offset) { _, note in
            Moment(id: item.id, start: note.t, speaker: tr("纪要"), text: note.text)
        }
        if !end && lines.count < match.total {
            Button(tr("查看更多")) { more(lines.count) }.disabled(loading)
                .alert(failure ?? "", isPresented: shown($failure)) { Button(tr("确定")) {} }
        }
    }
    private func more(_ count: Int) {
        loading = true
        Task {
            defer { loading = false }
            do {
                let page: Page = try await Library.shared.call("moreHits", Request(id: item.id, value: query, index: count))
                let seen = Set(((match.lines ?? []) + next).map(\.idx))
                let additional = (page.recordings?.first?.lines ?? []).filter { !seen.contains($0.idx) }
                end = additional.isEmpty
                next += additional
            } catch { failure = error.localizedDescription }
        }
    }
}

private struct Moment: View {
    let id: String
    let start: Double?
    let speaker, text: String
    var body: some View {
        NavigationLink(value: Evidence(id: id, time: start)) {
            VStack(alignment: .leading, spacing: 4) {
                HStack {
                    if !speaker.isEmpty { Text(speaker).font(.strong).foregroundStyle(Color.dim) }
                    if let start { Text(clock(start)).font(.time).foregroundStyle(Color.accent) }
                }
                Text(text).font(.reading).foregroundStyle(Color.ink).fixedSize(horizontal: false, vertical: true)
            }.padding(.vertical, 4)
        }.accessibilityIdentifier("search-moment")
    }
}

struct Find: View {
    @Environment(LibraryStore.self) private var store
    let query: String
    let ask: Service
    @Binding var showingResults: Bool
    let settings: () -> Void
    private struct Result: Decodable {
        struct Item: Decodable, Identifiable {
            let id, title, why: String
            let lines: [Match.Line]?
            let silent_sample: Bool
        }
        let recordings: [Item]?
    }
    @State private var request: Task<Void, Never>?
    @State private var result: Result?
    @State private var failure: String?
    var body: some View {
        Section {
            if let result {
                Button(tr("关闭查找")) { self.result = nil; showingResults = false }
                if (result.recordings ?? []).isEmpty { Text(tr("未找到「{0}」", query)) }
            } else if request != nil {
                HStack { ProgressView(); Text(tr("正在查找")); Spacer(); Button(tr("停止")) { request?.cancel() } }
            } else if let consent = ask.consent, !consent.isEmpty {
                Button { find(consent) } label: { Label(tr("AI 查找"), image: "PenSparkle") }.accessibilityIdentifier("ai-find")
            } else {
                Button(action: settings) { Label(tr("AI 查找"), image: "PenSparkle") }
            }
            if let failure { Text(failure).foregroundStyle(.red) }
        } footer: {
            if let privacy = ask.privacy {
                Text(privacy.text).foregroundStyle(Color.dim)
                if let warning = privacy.warning { Text(warning).foregroundStyle(.red) }
            }
        }.listRowBackground(Color.page)
        ForEach(result?.recordings ?? []) { item in
            Section {
                NavigationLink(value: item.id) {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(item.title).font(.name)
                        if item.silent_sample { Text(tr("示例录音无声")).font(.label).foregroundStyle(Color.dim) }
                        Text(item.why).font(.reading)
                    }
                }
                ForEach(item.lines ?? []) { line in Moment(id: item.id, start: line.start, speaker: line.who, text: line.text) }
            }.listRowBackground(Color.page)
        }
    }
    private func find(_ consent: String) {
        failure = nil
        request = Task {
            defer { request = nil }
            do {
                let response: Result = try await Library.shared.call("find", ["value": query, "was": consent])
                try Task.checkCancellation()
                guard store.query == query else { return }
                result = response
                showingResults = true
            } catch { if !Task.isCancelled { failure = error.localizedDescription } }
        }
    }
}
