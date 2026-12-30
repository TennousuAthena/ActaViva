import AVFoundation

@MainActor
protocol AudioInput: AnyObject {
    var driver: SessionDriver { get }
    var engineID: ObjectIdentifier? { get }
    var needsRebuild: Bool { get }
    func authorize() async -> Bool
    func start(_ track: PCMTrack) throws
    func stop()
}

extension AudioInput {
    var engineID: ObjectIdentifier? { nil }
    var needsRebuild: Bool { false }
}

// The tap and the main actor share only a locked file and sample counter.
// Every successful write is immediately visible to recovery after a kill.
final class PCMTrack: @unchecked Sendable {
    private let lock = NSLock()
    private let file: FileHandle
    private var count = 0
    private var problem: String?
    private var peak: Int32 = 0

    // Read at UI cadence. No queues, speech or network work on the audio tap.
    func takeLevel() -> Double {
        let sample = lock.withLock { defer { peak = 0 }; return peak }
        let dB = 20 * log10(Double(max(1, sample)) / 32768)
        return min(1, max(0, (dB + 55) / 45))
    }
    var status: (frames: Int, error: String?) { lock.withLock { (count, problem) } }

    init(file: FileHandle) { self.file = file }
    static func create(_ path: String) throws -> PCMTrack {
        guard FileManager.default.createFile(atPath: path, contents: nil), let file = FileHandle(forWritingAtPath: path) else {
            throw Library.Failure(message: tr("无法写入音频，请检查磁盘空间"))
        }
        return PCMTrack(file: file)
    }

    func append(_ samples: UnsafeBufferPointer<Int16>) {
        lock.withLock {
            guard problem == nil, let base = samples.baseAddress else { return }
            do {
                try file.write(contentsOf: Data(bytes: base, count: samples.count * 2))
                count += samples.count
                for sample in samples { peak = max(peak, abs(Int32(sample))) }
            } catch { problem = tr("无法写入音频，请检查磁盘空间") }
        }
    }

    func failed() { lock.withLock { problem = tr("无法转换录音") } }

    func close() {
        lock.withLock {
            do { try file.synchronize(); try file.close() }
            catch { problem = tr("无法写入音频，请检查磁盘空间") }
        }
    }
}

/// Keep the resampler between buffers. Supply each input exactly once and
/// drain its final frames before a pause, route change or stop.
final class PCMConverter: @unchecked Sendable {
    private let lock = NSLock()
    private let converter: AVAudioConverter
    private let output: AVAudioPCMBuffer
    private let track: PCMTrack
    private var closed = false

    init(format: AVAudioFormat, track: PCMTrack) throws {
        guard format.sampleRate > 0, format.channelCount > 0,
              let mono = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: false),
              let converter = AVAudioConverter(from: format, to: mono),
              let output = AVAudioPCMBuffer(pcmFormat: mono, frameCapacity: 4096) else {
            throw Library.Failure(message: tr("无法转换录音"))
        }
        self.converter = converter
        self.output = output
        self.track = track
    }

    // AVAudioConverter calls the input block synchronously while lock is held.
    private var pending: AVAudioPCMBuffer?
    func consume(_ buffer: AVAudioPCMBuffer?) {
        lock.withLock {
            guard !closed else { return }
            closed = buffer == nil
            pending = buffer
            while true {
                var error: NSError?
                output.frameLength = 0
                let result = converter.convert(to: output, error: &error) { [self] _, status in
                    if let input = pending {
                        pending = nil
                        status.pointee = .haveData
                        return input
                    }
                    status.pointee = closed ? .endOfStream : .noDataNow
                    return nil
                }
                guard result != .error, let channel = output.int16ChannelData else { track.failed(); return }
                if output.frameLength > 0 { track.append(.init(start: channel[0], count: Int(output.frameLength))) }
                if result != .haveData || output.frameLength == 0 { return }
            }
        }
    }
}

@MainActor
final class Microphone: AudioInput {
    #if targetEnvironment(simulator)
    // Never authorize or capture the Mac's microphone. Tests inject a source.
    let driver = SessionDriver(activate: {}, deactivate: {})
    func authorize() async -> Bool { false }
    func start(_ track: PCMTrack) throws { throw CancellationError() }
    func stop() {}
    #else
    private var engine: AVAudioEngine?
    private var sink: PCMConverter?
    let driver = SessionDriver.device(.record)
    private var inputFormat: AVAudioFormat?
    var engineID: ObjectIdentifier? { engine.map(ObjectIdentifier.init) }
    var needsRebuild: Bool {
        guard let engine, engine.isRunning else { return true }
        return engine.inputNode.outputFormat(forBus: 0) != inputFormat
    }

    func authorize() async -> Bool { await AVAudioApplication.requestRecordPermission() }

    func start(_ track: PCMTrack) throws {
        let engine = AVAudioEngine()
        let node = engine.inputNode
        let format = node.outputFormat(forBus: 0)
        let sink = try PCMConverter(format: format, track: track)
        node.installTap(onBus: 0, bufferSize: 2048, format: format) { @Sendable buffer, _ in sink.consume(buffer) }
        inputFormat = format
        self.sink = sink
        self.engine = engine
        engine.prepare()
        try engine.start()
    }

    func stop() {
        engine?.stop()
        engine?.inputNode.removeTap(onBus: 0)
        sink?.consume(nil)
        engine = nil
        sink = nil
        inputFormat = nil
    }
    #endif
}
