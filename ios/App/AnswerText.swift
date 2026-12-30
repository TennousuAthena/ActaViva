import SwiftUI

struct Answer: Decodable {
    struct Reference: Decodable {
        let rec_id, title, recorded_at, text: String?
        let t: Double?
    }
    let answer: String
    let refs: [String: Reference]
}

/// Parse only the inline styles used by the desktop's md(). Model output
/// cannot create an image, an external link or its own recording target.
struct AnswerText: View {
    struct Block {
        var marker = ""
        var heading = false
        var body = AttributedString()
        var links: [URL: Evidence] = [:]
        var firstKey: String?
        var firstTime: Double?
    }
    let blocks: [Block]
    let open: (Evidence) -> Void

    init(_ answer: Answer, recording: String?, open: @escaping (Evidence) -> Void) {
        self.open = open
        var result: [Block] = []
        for line in answer.answer.replacing("\r", with: "").split(separator: "\n") {
            var source = line.trimmingCharacters(in: .whitespaces)
            if source.isEmpty { continue }
            var block = Block()
            if let match = source.prefixMatch(of: /#{1,4}\s+/) {
                block.heading = true
                source.removeSubrange(match.range)
            } else if let match = source.prefixMatch(of: /[-*•]\s+/) {
                block.marker = "•"
                source.removeSubrange(match.range)
            } else if let match = source.prefixMatch(of: /(\d+)[.)、]\s*/) {
                block.marker = String(match.1) + "."
                source.removeSubrange(match.range)
            }
            Self.inline(source, in: &block, refs: answer.refs, recording: recording)
            if !block.body.characters.isEmpty { result.append(block) }
        }
        blocks = result
    }

    private static func inline(_ source: String, in block: inout Block, refs: [String: Answer.Reference], recording: String?, bold: Bool = false) {
        var cursor = source.startIndex
        var previous: String?
        func text(_ value: Substring, code: Bool = false) -> AttributedString {
            var part = AttributedString(String(value))
            if code { part.font = Font.custom("GeistMono-Regular", size: 15, relativeTo: .body) }
            else if bold { part.font = Font.custom("Geist-Bold", size: 16, relativeTo: .body) }
            return part
        }
        for match in source.matches(of: /\*\*(.+?)\*\*|`([^`]+)`|\[\[cite:([^\]]+)\]\]/) {
            let prefix = source[cursor..<match.range.lowerBound]
            block.body += text(prefix)
            if !prefix.trimmingCharacters(in: .whitespaces).isEmpty || match.3 == nil { previous = nil }
            if let phrase = match.1 {
                inline(String(phrase), in: &block, refs: refs, recording: recording, bold: true)
            } else if let code = match.2 {
                block.body += text(code, code: true)
            } else if let keys = match.3 {
                for key in keys.split(separator: ",").map({ $0.trimmingCharacters(in: .whitespaces) }) {
                    guard let ref = refs[key], let id = recording ?? ref.rec_id, !id.isEmpty,
                          let url = URL(string: "evidence://turn/" + String(block.links.count)) else { continue }
                    var labels: [String] = []
                    if recording == nil && (previous != id || ref.t == nil) {
                        if let raw = ref.recorded_at, let date = try? Date(raw, strategy: .iso8601) {
                            labels.append(Calendar.current.isDate(date, equalTo: Date(), toGranularity: .year) ? date.formatted(.dateTime.month().day()) : date.formatted(.dateTime.year().month().day()))
                        } else if let title = ref.title { labels.append(String(title.prefix(8))) }
                    }
                    if let time = ref.t { labels.append(clock(time)) }
                    if labels.isEmpty { labels.append(tr("原文")) }
                    if !block.body.characters.isEmpty { block.body += AttributedString(" ") }
                    var link = AttributedString(labels.joined(separator: "\u{a0}"))
                    link.font = Font.time
                    link.link = url
                    block.body += link
                    if block.firstKey == nil { block.firstKey = key; block.firstTime = ref.t }
                    block.links[url] = Evidence(id: id, time: ref.t)
                    previous = id
                }
            }
            cursor = match.range.upperBound
        }
        block.body += text(source[cursor...])
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(blocks.indices, id: \.self) { i in
                let item = blocks[i]
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    if !item.marker.isEmpty { Text(item.marker).font(.reading) }
                    Text(item.body).font(item.heading ? .heading : .reading).lineSpacing(6)
                        .textSelection(.enabled).tint(Color.accent)
                        .accessibilityIdentifier(item.firstKey.map { "citation-" + $0 } ?? "answer-text")
                        .accessibilityValue(item.firstTime.map(clock) ?? "")
                        .environment(\.openURL, OpenURLAction { url in
                            guard let target = item.links[url] else { return .discarded }
                            open(target)
                            return .handled
                        })
                }
            }
        }.foregroundStyle(Color.ink)
    }
}
