import AVFoundation
import UIKit

/// Activation may wait on another app. Playback and recording share this FIFO,
/// so releasing the previous owner always precedes activating the next one.
struct SessionDriver: Sendable {
    let activate: @Sendable () throws -> Void
    let deactivate: @Sendable () -> Void

    static func device(_ category: AVAudioSession.Category) -> SessionDriver {
        SessionDriver(activate: {
            let session = AVAudioSession.sharedInstance()
            if category == .record {
                try session.setCategory(.record, mode: .default, options: [.allowBluetoothHFP])
            } else {
                try session.setCategory(.playback, mode: .spokenAudio)
            }
            try session.setActive(true)
        }, deactivate: {
            try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
        })
    }
}

@MainActor
final class AudioSession: NSObject {
    static let shared = AudioSession()
    private let queue = DispatchQueue(label: "moe.kiwi.actaviva.session", qos: .userInitiated)
    private let playback = SessionDriver.device(.playback)
    private weak var player: Playback?
    private weak var recorder: Recorder?
    private(set) var playbackActive = false
    private var generation = 0
    var capturing: Bool { recorder != nil }

    private override init() {
        super.init()
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(interruption), name: AVAudioSession.interruptionNotification, object: nil)
        center.addObserver(self, selector: #selector(route), name: AVAudioSession.routeChangeNotification, object: nil)
        center.addObserver(self, selector: #selector(configuration), name: .AVAudioEngineConfigurationChange, object: nil)
        center.addObserver(self, selector: #selector(reset), name: AVAudioSession.mediaServicesWereResetNotification, object: nil)
        center.addObserver(self, selector: #selector(foreground), name: UIApplication.didBecomeActiveNotification, object: nil)
    }

    func activate(_ driver: SessionDriver) async throws {
        try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, any Error>) in
            queue.async { done.resume(with: Result { try driver.activate() }) }
        }
    }

    func deactivate(_ driver: SessionDriver) { queue.async(execute: driver.deactivate) }

    func activate(_ source: Playback) async throws {
        guard recorder == nil else { throw CancellationError() }
        if player === source && playbackActive { return }
        player?.pause()
        player = source
        let token = generation
        try await activate(playback)
        guard token == generation, player === source else { throw CancellationError() }
        playbackActive = true
    }

    func release(_ source: Playback) {
        guard player === source else { return }
        generation += 1
        player = nil
        deactivate(playback)
        playbackActive = false
    }

    func reserve(_ owner: Recorder) {
        player?.pause()
        recorder = owner
    }

    func release(_ owner: Recorder) {
        if recorder === owner { recorder = nil }
    }

    @objc nonisolated private func interruption(_ note: Notification) {
        let type = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt
        let options = note.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt ?? 0
        Task { @MainActor in
            if type == AVAudioSession.InterruptionType.began.rawValue {
                player?.pause()
                recorder?.interrupted()
            } else if type == AVAudioSession.InterruptionType.ended.rawValue {
                await recorder?.interruptionEnded(resume: AVAudioSession.InterruptionOptions(rawValue: options).contains(.shouldResume))
            }
        }
    }

    @objc nonisolated private func route(_ note: Notification) {
        guard let raw = note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt,
              let reason = AVAudioSession.RouteChangeReason(rawValue: raw),
              [.oldDeviceUnavailable, .newDeviceAvailable, .routeConfigurationChange, .override, .noSuitableRouteForCategory].contains(reason) else { return }
        Task { @MainActor in
            if reason == .oldDeviceUnavailable { player?.pause() }
            recorder?.routeChanged()
        }
    }

    @objc nonisolated private func configuration(_ note: Notification) {
        guard let engine = note.object as? AVAudioEngine else { return }
        let id = ObjectIdentifier(engine)
        Task { @MainActor in recorder?.configurationChanged(id) }
    }

    @objc nonisolated private func reset(_ note: Notification) {
        Task { @MainActor in
            player?.pause()
            await recorder?.reset()
        }
    }

    @objc nonisolated private func foreground(_ note: Notification) {
        Task { @MainActor in await recorder?.foreground() }
    }
}
