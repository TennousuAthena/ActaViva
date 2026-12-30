import ActivityKit
import SwiftUI
import WidgetKit

private typealias Context = ActivityViewContext<RecordingActivity>
private func tr(_ key: String) -> String { Bundle.main.localizedString(forKey: key, value: nil, table: nil) }

@main struct RecordingWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: RecordingActivity.self) { context in
            HStack(spacing: 12) {
                Status(context: context)
                Spacer(minLength: 0)
                Controls(context: context)
            }.padding(16)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) { Status(context: context).padding(.leading, 6) }
                DynamicIslandExpandedRegion(.trailing) {
                    Controls(context: context).padding(.trailing, 6)
                }
            } compactLeading: { Indicator(context: context) }
              compactTrailing: {
                Group {
                    if context.needsCheck || context.interrupted { Text(context.label) }
                    else { Elapsed(state: context.state, compact: true) }
                }.font(.caption).lineLimit(1).minimumScaleFactor(0.65)
              }
              minimal: { Indicator(context: context) }
        }
    }
}

private extension ActivityViewContext where Attributes == RecordingActivity {
    var needsCheck: Bool { state.needsCheck(stale: isStale) }
    var interrupted: Bool { state.phase == .interrupted }
    var recording: Bool { !needsCheck && state.phase == .recording }
    var label: String { needsCheck ? tr("打开应用查看") : interrupted ? tr("已中断") : recording ? tr("录音中") : tr("已暂停") }
}

private struct Elapsed: View {
    let state: RecordingActivity.ContentState
    var compact = false
    var body: some View {
        Group {
            if let start = state.start {
                Text(timerInterval: start...state.deadline, countsDown: false)
                    .frame(width: compact ? (state.seconds >= 3000 ? 55 : 38) : 72, alignment: compact ? .trailing : .leading)
            } else { Text(state.time) }
        }.contentTransition(.identity).monospacedDigit()
    }
}

private struct Indicator: View {
    let context: Context
    var body: some View {
        Circle().fill(context.interrupted ? .orange : context.recording ? Color.accentColor : .secondary)
            .frame(width: 10, height: 10).accessibilityLabel(context.label)
    }
}

private struct Status: View {
    let context: Context
    var body: some View {
        HStack(spacing: 8) {
            Indicator(context: context)
            VStack(alignment: .leading) {
                Text(context.label).font(.caption).foregroundStyle(.secondary)
                if !context.needsCheck {
                    Elapsed(state: context.state).font(.headline).lineLimit(1).minimumScaleFactor(0.65)
                }
            }
        }
    }
}

private struct Controls: View {
    let context: Context
    var body: some View {
        HStack(spacing: 8) {
            if !context.needsCheck {
                Button(intent: RecordingIntent(context.attributes.session, context.recording ? "pause" : "resume")) {
                    Image(context.recording ? "Pause" : "Play").frame(width: 24, height: 30)
                }.accessibilityLabel(context.recording ? tr("暂停") : tr("继续录音")).buttonStyle(.bordered)
            }
            Button(intent: RecordingIntent(context.attributes.session, "stop")) {
                ViewThatFits(in: .horizontal) {
                    Label(tr("停止"), image: "Stop").fixedSize()
                    Image("Stop")
                }.frame(minHeight: 30)
            }
            .accessibilityLabel(tr("停止")).buttonStyle(.borderedProminent)
            .tint(Color(red: 0, green: 113 / 255, blue: 227 / 255)).foregroundStyle(.white)
        }
    }
}
