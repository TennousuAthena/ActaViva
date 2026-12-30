import AVFoundation
import SwiftUI

@MainActor @Observable
final class Playback {
    private let volume: Float
    func preview() -> Playback { Playback(volume: volume) }
    init(volume: Float = 1) { self.volume = volume }

    @ObservationIgnored private var audio: AVPlayer?
    private(set) var duration = 0.0
    private(set) var totalDuration = 0.0
    private(set) var position = 0.0
    private(set) var playing = false
    private(set) var unavailable = false
    private(set) var seekRevision = 0
    private var scrubbing = false

    func load(_ path: String, total: Double = 0) async {
        pause()
        audio = nil
        unavailable = false
        playing = false
        duration = 0
        position = 0
        guard !path.isEmpty else { return }
        do {
            let asset = AVURLAsset(url: URL(filePath: path))
            let length = try await asset.load(.duration).seconds
            try Task.checkCancellation()
            guard length.isFinite, length > 0 else { unavailable = true; return }
            let player = AVPlayer(playerItem: AVPlayerItem(asset: asset))
            player.volume = volume
            audio = player
            duration = length
            totalDuration = total > 0 ? total : length
        } catch { if !Task.isCancelled { unavailable = true } }
    }

    func pause() {
        audio?.pause()
        AudioSession.shared.release(self)
        playing = false
    }

    func play(at seconds: Double? = nil) async {
        guard let audio, !AudioSession.shared.capturing else { return }
        do { try await AudioSession.shared.activate(self) }
        catch is CancellationError { return }
        catch { pause(); unavailable = true; return }
        if let seconds { seek(seconds) }
        else if position >= duration { seek(0) }
        audio.play()
        playing = true
    }

    // A separate preview player keeps the recording's playhead in place.
    func listen(_ path: String, start: Double = 0, seconds: Double? = nil) async {
        await load(path)
        guard !Task.isCancelled, duration > 0 else { return }
        if let seconds { audio?.currentItem?.forwardPlaybackEndTime = CMTime(seconds: start + seconds, preferredTimescale: 600) }
        await play(at: start)
        await track()
        pause()
    }

    func seek(_ seconds: Double) {
        position = min(duration, max(0, seconds))
        let time = CMTime(seconds: position, preferredTimescale: 600)
        audio?.seek(to: time, toleranceBefore: .zero, toleranceAfter: .zero)
        seekRevision += 1
    }

    func scrub(_ seconds: Double) {
        // VoiceOver and keyboard adjustments have no drag lifecycle.
        if scrubbing { position = seconds } else { seek(seconds) }
    }
    func editing(_ active: Bool) {
        scrubbing = active
        if !active { seek(position) }
    }

    func track() async {
        guard let audio else { return }
        while playing && !Task.isCancelled {
            if !scrubbing {
                if audio.currentItem?.status == .failed { unavailable = true; pause(); return }
                let time = audio.currentTime().seconds
                if time.isFinite { position = min(duration, max(0, time)) }
                if audio.timeControlStatus == .paused {
                    if duration - position < 0.1 { position = duration }
                    pause()
                    break
                }
            }
            try? await Task.sleep(for: .milliseconds(100))
        }
    }
}

struct PlayerBar: View {
    let player: Playback
    @Environment(\.dynamicTypeSize) private var size
    var body: some View {
        if player.unavailable { Text(tr("无法播放录音")).foregroundStyle(.secondary).padding() }
        else if player.duration > 0 {
            VStack(spacing: 0) {
                Slider(value: Binding(get: { player.position }, set: player.scrub), in: 0...player.duration,
                       onEditingChanged: player.editing)
                    .accessibilityLabel(tr("播放位置")).accessibilityValue(clock(player.position))
                if size.isAccessibilitySize || size >= .xxLarge || player.duration >= 3600 {
                    HStack { elapsed; Spacer(); remaining }.dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                    controls
                } else {
                    HStack(spacing: 0) {
                        elapsed.frame(maxWidth: .infinity, alignment: .leading)
                        controls
                        remaining.frame(maxWidth: .infinity, alignment: .trailing)
                    }
                }
            }
            .padding(.horizontal, 20).padding(.vertical, 8).frame(maxWidth: 640)
            .playerMaterial()
            .padding(.horizontal, 12).padding(.bottom, 4)
            .task(id: player.playing) { await player.track() }
        }
    }

    private var elapsed: some View { Text(player.position >= player.duration ? durationClock(player.totalDuration) : clock(player.position)).font(.time).foregroundStyle(Color.ink) }
    private var remaining: some View { Text(durationClock(player.totalDuration)).font(.time).foregroundStyle(Color.ink) }

    private var controls: some View {
        HStack(spacing: 8) {
            Button { player.seek(player.position - 15) } label: { Image("Backward15Seconds").frame(width: 44, height: 44) }
                .accessibilityLabel(tr("后退 15 秒")).keyboardShortcut(.leftArrow, modifiers: [])
            Button { if player.playing { player.pause() } else { Task { await player.play() } } } label: {
                Image(player.playing ? "Pause" : "Play").frame(width: 32, height: 32)
            }
            .buttonStyle(.borderedProminent).buttonBorderShape(.circle).controlSize(.regular).frame(minWidth: 48, minHeight: 48)
            .accessibilityLabel(player.playing ? tr("暂停") : tr("播放")).keyboardShortcut(.space, modifiers: [])
            Button { player.seek(player.position + 15) } label: { Image("Forward15Seconds").frame(width: 44, height: 44) }
                .accessibilityLabel(tr("前进 15 秒")).keyboardShortcut(.rightArrow, modifiers: [])
        }
        .buttonStyle(.plain)
    }
}

private extension View {
    @ViewBuilder func playerMaterial() -> some View {
        let shape = RoundedRectangle(cornerRadius: 32)
        if #available(iOS 26, *) { glassEffect(.regular, in: shape) }
        else { background(.regularMaterial, in: shape) }
    }
}
