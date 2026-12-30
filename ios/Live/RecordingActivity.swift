import ActivityKit
import AppIntents
import Foundation

struct RecordingActivity: ActivityAttributes {
    let session: String

    struct ContentState: Codable, Hashable {
        enum Phase: String, Codable { case recording, paused, interrupted }
        let phase: Phase
        let seconds: Int

        private(set) var start: Date?
        let sampledAt: Date

        init(_ phase: Phase, frames: Int, now: Date = .now) {
            sampledAt = now
            if phase == .recording { start = now.addingTimeInterval(-Double(max(0, frames)) / 16000) }
            self.phase = phase
            seconds = max(0, frames) / 16000
        }

        // Refresh the stale deadline once a minute. Keep the running timer's
        // anchor unless it differs from written audio by more than a second.
        func following(_ previous: Self) -> Self? {
            guard phase == previous.phase else { return self }
            guard let start, let old = previous.start,
                  abs(sampledAt.timeIntervalSince(previous.sampledAt)) >= 60 else { return nil }
            var next = self
            if abs(start.timeIntervalSince(old)) <= 1 { next.start = old }
            return next
        }

        var deadline: Date { sampledAt.addingTimeInterval(600) }

        func needsCheck(stale: Bool, now: Date = .now) -> Bool {
            phase == .recording && (stale || now >= deadline)
        }

        var time: String {
            seconds >= 3600 ? String(format: "%d:%02d:%02d", seconds / 3600, seconds / 60 % 60, seconds % 60)
                : String(format: "%02d:%02d", seconds / 60, seconds % 60)
        }
    }
}

/// LiveActivityIntent runs in the app process. A control from a previous
/// activity cannot affect a later session, even if it wakes a cold app.
struct RecordingIntent: AudioRecordingIntent, LiveActivityIntent {
    static var title: LocalizedStringResource { "录音" }
    static var isDiscoverable: Bool { false }
    @Parameter(title: "录音") var session: String
    @Parameter(title: "操作") var command: String
    @MainActor static var handle: ((String, String) async -> Void)?

    init() {}
    init(_ session: String, _ command: String) {
        self.session = session
        self.command = command
    }

    @MainActor func perform() async throws -> some IntentResult {
        if let handle = Self.handle { await handle(session, command) }
        else {
            for activity in Activity<RecordingActivity>.activities where activity.attributes.session == session {
                await activity.end(nil, dismissalPolicy: .immediate)
            }
        }
        return .result()
    }
}
