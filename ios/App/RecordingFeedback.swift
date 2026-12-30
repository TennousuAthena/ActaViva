import ActivityKit
import Foundation
import UserNotifications

typealias CaptureStatus = RecordingActivity.ContentState

@MainActor protocol RecordingFeedback: AnyObject {
    func begin(_ session: String, _ status: CaptureStatus)
    func update(_ status: CaptureStatus)
    func end()
}

@MainActor protocol RecordingAlerts {
    func authorize()
    func interrupt()
    func clear()
}

private struct Notifications: RecordingAlerts {
    // Even removing a notification can wait synchronously on the system
    // service at cold launch. Keep dismissal ordered with delivery off the UI.
    private static let queue = DispatchQueue(label: "moe.kiwi.actaviva.alerts")
    private let id = "capture-interrupted"

    func authorize() {
        Task.detached {
            let center = UNUserNotificationCenter.current()
            if await center.notificationSettings().authorizationStatus == .notDetermined {
                _ = try? await center.requestAuthorization(options: [.alert])
            }
        }
    }

    func interrupt() {
        let title = tr("录音已中断")
        Self.queue.async { [id] in
            let alert = UNMutableNotificationContent()
            alert.title = title
            UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: id, content: alert, trigger: nil)) { _ in }
        }
    }

    func clear() {
        Self.queue.async { [id] in
            let center = UNUserNotificationCenter.current()
            center.removePendingNotificationRequests(withIdentifiers: [id])
            center.removeDeliveredNotifications(withIdentifiers: [id])
        }
    }
}

@MainActor final class SystemRecordingFeedback: RecordingFeedback {
    private var activityID: String?
    private var previous: CaptureStatus?
    private var updates: Task<Void, Never>?
    private let alerts: RecordingAlerts?
    private let activitiesEnabled: () -> Bool

    init(alerts: RecordingAlerts? = Notifications(),
         activitiesEnabled: @escaping () -> Bool = { ActivityAuthorizationInfo().areActivitiesEnabled }) {
        self.alerts = alerts
        self.activitiesEnabled = activitiesEnabled
    }

    static func cleanup() async {
        for activity in Activity<RecordingActivity>.activities {
            await activity.end(nil, dismissalPolicy: .immediate)
        }
        Notifications().clear()
    }

    private func content(_ status: CaptureStatus) -> ActivityContent<CaptureStatus> {
        // The system marks a stale snapshot if the app stops reporting.
        .init(state: status, staleDate: status.phase == .recording ? status.deadline : nil)
    }

    func begin(_ session: String, _ status: CaptureStatus) {
        previous = status
        if activitiesEnabled() {
            activityID = try? Activity.request(attributes: RecordingActivity(session: session), content: content(status), pushType: nil).id
        }
        alerts?.authorize()
    }

    func update(_ status: CaptureStatus) {
        guard let before = previous, let status = status.following(before) else { return }
        previous = status
        if before.phase != status.phase {
            if status.phase == .interrupted { alerts?.interrupt() }
            else { alerts?.clear() }
        }
        guard let activityID else { return }
        let next = content(status)
        let pending = updates
        updates = Task.detached {
            await pending?.value
            await Activity<RecordingActivity>.activities.first { $0.id == activityID }?.update(next)
        }
    }

    func end() {
        alerts?.clear()
        if let activityID {
            let pending = updates
            Task.detached {
                await pending?.value
                await Activity<RecordingActivity>.activities.first { $0.id == activityID }?.end(nil, dismissalPolicy: .immediate)
            }
        }
        updates = nil
        previous = nil
        activityID = nil
    }
}
