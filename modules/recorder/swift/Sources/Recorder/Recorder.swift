// The macOS implementation of package recorder (recorder.go).
//
// It records the way Cicada does (github.com/wquguru/cicada, Apache-2.0):
// a Core Audio process tap for the sound of other apps (its
// SystemAudioTap.swift), the voice-processing I/O unit for a microphone that
// keeps the speakers' sound out (VoiceMic.swift), AAC written as the sound
// comes, in ADTS so that a file stays readable however the app stops, and
// silence where a source fell behind, so the two files stay in step
// (AudioFiles.swift, AudioRouter.swift). Meeting apps using a microphone are
// found as its MicUsers.swift finds them.

import AVFoundation
import AppKit
import AudioToolbox
import CoreAudio
import Foundation

func makeRecorder() throws -> any Recorder { MacRecorder() }

final class MacRecorder: Recorder, @unchecked Sendable {
    private let lock = NSLock()
    private var session: Session?

    func access() -> Access { Access(microphone: Permissions.microphone(), system: Permissions.system()) }

    func askMicrophone() async throws -> Bool { await AVCaptureDevice.requestAccess(for: .audio) }

    func microphones() -> [Microphone] {
        let current = CA.defaultInput()
        return CA.inputs()
            .map { Microphone(uid: CA.uid($0) ?? "", name: CA.name($0) ?? "", default: $0 == current) }
            .filter { !$0.uid.isEmpty }
            .sorted { ($0.default ? 0 : 1, $0.name) < ($1.default ? 0 : 1, $1.name) }
    }

    func start(opts: Options) throws {
        try lock.withLock {
            guard session == nil else { throw RecorderError.busy }
            let s = Session(opts: opts)
            try s.begin()
            session = s
        }
    }

    func setPaused(paused: Bool) {
        lock.withLock { session }?.clock.setPaused(paused)
    }

    func state() -> State {
        guard let s = lock.withLock({ session }) else {
            let off = Source(on: false, running: false, level: 0, heard: false, device: "", echoCancel: false, problem: .working)
            return State(recording: false, paused: false, seconds: 0, microphone: off, system: off)
        }
        return s.state()
    }

    func readPreview() -> Data {
        guard let s = lock.withLock({ session }) else { return Data() }
        return s.preview?.read(elapsed: s.clock.elapsed(), flush: s.clock.paused) ?? Data()
    }

    func stop() throws -> Result {
        let s: Session? = lock.withLock {
            defer { session = nil }
            return session
        }
        guard let s else { throw RecorderError.idle }
        return s.finish()
    }

    @MainActor func meetingApps() -> [App] { Meetings.now() }

    func onLog(f: @escaping @Sendable (String) -> Void) -> any Closer {
        Log.shared.set(f)
        return NativeCloser { Log.shared.set(nil) }
    }
}

// MARK: - Log

final class Log: @unchecked Sendable {
    static let shared = Log()
    private let lock = NSLock()
    private var sink: (@Sendable (String) -> Void)?

    func set(_ f: (@Sendable (String) -> Void)?) { lock.withLock { sink = f } }

    func write(_ line: String) {
        let f = lock.withLock { sink }
        f?(line)
    }
}

func note(_ line: String) { Log.shared.write("recorder: " + line) }

func uptime() -> Double { ProcessInfo.processInfo.systemUptime }

// MARK: - Permissions

enum Permissions {
    static func microphone() -> Permission {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return .granted
        case .denied, .restricted: return .denied
        default: return .unknown
        }
    }

    /// The sound of other apps: TCC's preflight says, without asking, as
    /// there is no public API but making a tap. On macOS 27 a tap heard
    /// other apps once the microphone was allowed, with no prompt of its
    /// own, and this stayed unknown: only denied counts as a problem.
    static func system() -> Permission {
        typealias Preflight = @convention(c) (CFString, CFDictionary?) -> Int32
        guard let tcc = dlopen("/System/Library/PrivateFrameworks/TCC.framework/Versions/A/TCC", RTLD_LAZY),
              let sym = dlsym(tcc, "TCCAccessPreflight") else { return .unknown }
        switch unsafeBitCast(sym, to: Preflight.self)("kTCCServiceAudioCapture" as CFString, nil) {
        case 0: return .granted
        case 1: return .denied
        default: return .unknown
        }
    }
}

// MARK: - Core Audio

enum CA {
    static let system = AudioObjectID(kAudioObjectSystemObject)
    static let aggregatePrefix = "dev.actaviva.recorder."

    static func address(_ selector: AudioObjectPropertySelector,
                        _ scope: AudioObjectPropertyScope = kAudioObjectPropertyScopeGlobal) -> AudioObjectPropertyAddress {
        AudioObjectPropertyAddress(mSelector: selector, mScope: scope, mElement: kAudioObjectPropertyElementMain)
    }

    static func value<T>(_ object: AudioObjectID, _ selector: AudioObjectPropertySelector, _ initial: T,
                         scope: AudioObjectPropertyScope = kAudioObjectPropertyScopeGlobal) -> T? {
        var addr = address(selector, scope)
        var v = initial
        var size = UInt32(MemoryLayout<T>.size)
        return AudioObjectGetPropertyData(object, &addr, 0, nil, &size, &v) == noErr ? v : nil
    }

    static func string(_ object: AudioObjectID, _ selector: AudioObjectPropertySelector) -> String? {
        var addr = address(selector)
        var v: Unmanaged<CFString>?
        var size = UInt32(MemoryLayout<Unmanaged<CFString>?>.size)
        guard AudioObjectGetPropertyData(object, &addr, 0, nil, &size, &v) == noErr, let s = v?.takeRetainedValue() else { return nil }
        return s as String
    }

    static func objects(_ object: AudioObjectID, _ selector: AudioObjectPropertySelector,
                        scope: AudioObjectPropertyScope = kAudioObjectPropertyScopeGlobal) -> [AudioObjectID] {
        var addr = address(selector, scope)
        var size: UInt32 = 0
        guard AudioObjectGetPropertyDataSize(object, &addr, 0, nil, &size) == noErr, size > 0 else { return [] }
        var ids = [AudioObjectID](repeating: 0, count: Int(size) / MemoryLayout<AudioObjectID>.size)
        guard AudioObjectGetPropertyData(object, &addr, 0, nil, &size, &ids) == noErr else { return [] }
        return ids
    }

    static func defaultOutput() -> AudioObjectID? { device(kAudioHardwarePropertyDefaultOutputDevice) }
    static func defaultInput() -> AudioObjectID? { device(kAudioHardwarePropertyDefaultInputDevice) }

    private static func device(_ selector: AudioObjectPropertySelector) -> AudioObjectID? {
        guard let d = value(system, selector, AudioObjectID(kAudioObjectUnknown)), d != kAudioObjectUnknown else { return nil }
        return d
    }

    static func uid(_ d: AudioObjectID) -> String? { string(d, kAudioDevicePropertyDeviceUID) }
    static func name(_ d: AudioObjectID) -> String? { string(d, kAudioObjectPropertyName) }

    static func rate(_ d: AudioObjectID) -> Double? {
        guard let r = value(d, kAudioDevicePropertyNominalSampleRate, Float64(0)), r > 0 else { return nil }
        return r
    }

    static func transport(_ d: AudioObjectID) -> UInt32 { value(d, kAudioDevicePropertyTransportType, UInt32(0)) ?? 0 }

    static func channels(_ d: AudioObjectID, input: Bool) -> Int {
        var addr = address(kAudioDevicePropertyStreamConfiguration, input ? kAudioObjectPropertyScopeInput : kAudioObjectPropertyScopeOutput)
        var size: UInt32 = 0
        guard AudioObjectGetPropertyDataSize(d, &addr, 0, nil, &size) == noErr, size > 0 else { return 0 }
        let raw = UnsafeMutableRawPointer.allocate(byteCount: Int(size), alignment: MemoryLayout<AudioBufferList>.alignment)
        defer { raw.deallocate() }
        guard AudioObjectGetPropertyData(d, &addr, 0, nil, &size, raw) == noErr else { return 0 }
        return UnsafeMutableAudioBufferListPointer(raw.assumingMemoryBound(to: AudioBufferList.self)).reduce(0) { $0 + Int($1.mNumberChannels) }
    }

    /// The microphones: devices with an input that isn't a system's own
    /// aggregate or the speakers' echo reference.
    static func inputs() -> [AudioObjectID] {
        objects(system, kAudioHardwarePropertyDevices).filter { d in
            guard channels(d, input: true) > 0, let uid = uid(d) else { return false }
            if uid.hasPrefix("VPAUAggregateAudioDevice") || uid.hasPrefix("CADefaultDeviceAggregate") || uid.hasPrefix(aggregatePrefix) {
                return false
            }
            return !isEchoReference(d)
        }
    }

    static func device(uid: String) -> AudioObjectID? {
        objects(system, kAudioHardwarePropertyDevices).first { self.uid($0) == uid }
    }

    /// The input of a built-in output device whose streams have no terminal
    /// type: the reference the system cancels echo with, not a microphone.
    static func isEchoReference(_ d: AudioObjectID) -> Bool {
        let t = transport(d)
        guard d == defaultOutput(), t != kAudioDeviceTransportTypeBluetooth, t != kAudioDeviceTransportTypeBluetoothLE else { return false }
        let inputs = objects(d, kAudioDevicePropertyStreams, scope: kAudioObjectPropertyScopeInput)
        guard !inputs.isEmpty, !objects(d, kAudioDevicePropertyStreams, scope: kAudioObjectPropertyScopeOutput).isEmpty else { return false }
        return inputs.allSatisfy { value($0, kAudioStreamPropertyTerminalType, UInt32(0)) == kAudioStreamTerminalTypeUnknown }
    }

    // Active output is evidence of playback, not proof of audible samples.
    // Ignore our own VoiceProcessingIO output and streams on other devices.
    static func otherOutput() -> Bool {
        guard let device = defaultOutput() else { return false }
        return objects(system, kAudioHardwarePropertyProcessObjectList).contains { process in
            guard let pid = value(process, kAudioProcessPropertyPID, pid_t(0)), pid > 0, pid != getpid(),
                  value(process, kAudioProcessPropertyIsRunningOutput, UInt32(0)) == 1 else { return false }
            return objects(process, kAudioProcessPropertyDevices, scope: kAudioObjectPropertyScopeOutput).contains(device)
        }
    }

    static func process(pid: pid_t) -> AudioObjectID? {
        var addr = address(kAudioHardwarePropertyTranslatePIDToProcessObject)
        var p = pid
        var obj = AudioObjectID(kAudioObjectUnknown)
        var size = UInt32(MemoryLayout<AudioObjectID>.size)
        let status = AudioObjectGetPropertyData(system, &addr, UInt32(MemoryLayout<pid_t>.size), &p, &size, &obj)
        return status == noErr && obj != kAudioObjectUnknown ? obj : nil
    }
}

struct RecorderFailure: LocalizedError {
    let message: String
    var errorDescription: String? { message }
    init(_ message: String, _ status: OSStatus? = nil) {
        self.message = status.map { "\(message) (\($0))" } ?? message
    }
}

// MARK: - The session's clock

/// Seconds since the session started, pauses left out.
final class Clock: @unchecked Sendable {
    private let lock = NSLock()
    private let now: () -> Double
    private let start: Double
    private var pausedAt: Double?
    private var pausedFor = 0.0

    init(now: @escaping () -> Double = uptime) {
        self.now = now
        start = now()
    }

    var paused: Bool { lock.withLock { pausedAt != nil } }

    func setPaused(_ on: Bool) {
        lock.withLock {
            let now = self.now()
            if on, pausedAt == nil { pausedAt = now }
            if !on, let at = pausedAt {
                pausedFor += now - at
                pausedAt = nil
            }
        }
    }

    func elapsed() -> Double {
        lock.withLock { max(0, (pausedAt ?? now()) - start - pausedFor) }
    }
}

// MARK: - Levels

/// How loud a source is, whether it sounds at all, and whether it delivers.
final class Meter: @unchecked Sendable {
    static let heardRMS: Float = 0.003
    private let lock = NSLock()
    private var peak: Float = 0
    private var heard = false
    private var signalSinceRestart = false
    private var buffers = 0
    private var lastBuffer = 0.0
    private var lastSound = uptime()

    func measure(_ data: UnsafePointer<Float>, _ n: Int) {
        guard n > 0 else { return }
        var sum: Float = 0
        var sound = false
        for i in 0..<n {
            let v = data[i]
            sum += v * v
            if v != 0 { sound = true }
        }
        let rms = (sum / Float(n)).squareRoot()
        let now = uptime()
        lock.withLock {
            peak = max(peak, rms)
            if rms >= Self.heardRMS { heard = true; signalSinceRestart = true }
            lastBuffer = now
            buffers += 1
            if sound { lastSound = now }
        }
    }

    /// The loudest since the last call, and the rest.
    func take() -> (level: Float, heard: Bool, running: Bool, quietFor: Double) {
        lock.withLock {
            defer { peak = 0 }
            let now = uptime()
            return (min(1, peak), heard, now - lastBuffer < 1.5, now - lastSound)
        }
    }

    /// Read the cumulative count and activity together, independently of UI
    /// level reads. A restart does not erase earlier buffers on this track.
    func health() -> (running: Bool, quietFor: Double, buffers: Int) {
        lock.withLock {
            let now = uptime()
            return (now - lastBuffer < 1.5, now - lastSound, buffers)
        }
    }

    var everHeard: Bool { lock.withLock { heard } }

    func restarted() {
        lock.withLock {
            lastSound = uptime()
            lastBuffer = 0
            signalSinceRestart = false
        }
    }

    var hasSignal: Bool { lock.withLock { signalSinceRestart } }
}

// MARK: - A source's file

/// A source's file: mono AAC in ADTS, written on a queue of its own as the
/// sound comes, with silence where the source fell behind the clock.
final class Track: @unchecked Sendable {
    let url: URL
    let meter = Meter()
    private let clock: Clock
    private let queue: DispatchQueue
    private var file: AVAudioFile?
    private var format: AVAudioFormat?
    private var converter: AVAudioConverter?
    private var previewConverter: AVAudioConverter?
    private var previewPosition = 0
    private let preview: PreviewMix?
    private var frames: AVAudioFramePosition = 0
    private var broken = false
    private var align = false

    init(url: URL, clock: Clock, preview: PreviewMix?) {
        self.preview = preview
        self.url = url
        self.clock = clock
        queue = DispatchQueue(label: "dev.actaviva.recorder.\(url.deletingPathExtension().lastPathComponent)", qos: .userInitiated)
    }

    /// Takes a mono buffer of the source's, on its audio thread.
    func push(_ buffer: AVAudioPCMBuffer) {
        guard let d = buffer.floatChannelData else { return }
        meter.measure(d[0], Int(buffer.frameLength))
        guard !clock.paused else { return }
        let due = clock.elapsed()
        queue.async { [self] in write(buffer, due: due) }
    }

    // Keep the encoder open across a device restart. Even short gaps matter
    // here, unlike ordinary scheduling jitter between consecutive buffers.
    func restarting() {
        meter.restarted()
        queue.async { [self] in align = true }
    }

    private func write(_ buffer: AVAudioPCMBuffer, due: Double) {
        guard !broken else { return }
        if file == nil, !open(rate: buffer.format.sampleRate) {
            broken = true
            note("\(url.lastPathComponent): can't write AAC at \(Int(buffer.format.sampleRate)) Hz")
            return
        }
        guard let file, let format, let pcm = Self.convert(buffer, to: format, using: &converter), pcm.frameLength > 0 else { return }
        let behind = due * format.sampleRate - Double(pcm.frameLength) - Double(frames)
        if behind > (align ? 0 : format.sampleRate / 4) { silence(AVAudioFramePosition(behind.rounded()), format: format) }
        align = false
        do {
            try file.write(from: pcm)
            // On the file queue, never the Core Audio thread. The two tracks
            // have independent converters and the same recording timeline.
            if let preview, let mono = Self.convert(pcm, to: preview.format, using: &previewConverter) {
                // Keep fractional rates contiguous between buffers. Re-anchor
                // after silence inserted for a device that fell behind.
                let due = Int((Double(frames) * preview.format.sampleRate / format.sampleRate).rounded())
                if abs(due - previewPosition) > 64 { previewPosition = due }
                preview.add(mono, at: previewPosition)
                previewPosition += Int(mono.frameLength)
            }
            frames += AVAudioFramePosition(pcm.frameLength)
        } catch {
            broken = true
            note("\(url.lastPathComponent): write failed: \(error.localizedDescription)")
        }
    }

    private func open(rate: Double) -> Bool {
        guard let f = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false) else { return false }
        for bitrate in [rate >= 32000 ? 64000 : 32000, 0] {
            var settings: [String: Any] = [AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: rate, AVNumberOfChannelsKey: 1]
            if bitrate > 0 { settings[AVEncoderBitRateKey] = bitrate }
            if let opened = try? AVAudioFile(forWriting: url, settings: settings, commonFormat: .pcmFormatFloat32, interleaved: false) {
                file = opened
                format = f
                note("\(url.lastPathComponent): AAC at \(Int(rate)) Hz, \(bitrate > 0 ? "\(bitrate / 1000) kbps" : "default rate")")
                return true
            }
        }
        return false
    }

    /// A buffer in the file's format: the same once a source starts again at
    /// another rate, as after the output device changed.
    private static func convert(_ input: AVAudioPCMBuffer, to format: AVAudioFormat, using converter: inout AVAudioConverter?) -> AVAudioPCMBuffer? {
        let f = input.format
        if f.sampleRate == format.sampleRate, f.channelCount == 1, f.commonFormat == .pcmFormatFloat32, !f.isInterleaved { return input }
        if converter == nil || converter!.inputFormat != f {
            converter = AVAudioConverter(from: f, to: format)
        }
        guard let converter else { return nil }
        let capacity = AVAudioFrameCount(Double(input.frameLength) * format.sampleRate / f.sampleRate) + 64
        guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { return nil }
        var given = false
        var error: NSError?
        let status = converter.convert(to: out, error: &error) { _, outStatus in
            if given {
                outStatus.pointee = .noDataNow
                return nil
            }
            given = true
            outStatus.pointee = .haveData
            return input
        }
        return status == .error ? nil : out
    }

    private func silence(_ count: AVAudioFramePosition, format: AVAudioFormat) {
        let chunk = AVAudioFrameCount(format.sampleRate)
        guard let file, let zeros = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: chunk), let d = zeros.floatChannelData else { return }
        d[0].update(repeating: 0, count: Int(chunk))
        var left = count
        while left > 0 {
            zeros.frameLength = AVAudioFrameCount(min(left, AVAudioFramePosition(chunk)))
            guard (try? file.write(from: zeros)) != nil else { return }
            frames += AVAudioFramePosition(zeros.frameLength)
            left -= AVAudioFramePosition(zeros.frameLength)
        }
    }

    /// Fill a final gap too if the recording ended while a device was down.
    func close(at seconds: Double = 0) -> AVAudioFramePosition {
        queue.sync {
            if !broken, let format {
                let end = AVAudioFramePosition((seconds * format.sampleRate).rounded())
                if end > frames { silence(end - frames, format: format) }
            }
            file = nil
            return frames
        }
    }
}

// MARK: - The sound of other apps

/// A process tap of every other app (or of some processes, for tests),
/// read through a private aggregate device clocked by the output device.
@available(macOS 14.2, *)
final class SystemTap {
    var onAudio: ((AVAudioPCMBuffer) -> Void)?
    var onRateChange: (() -> Void)?
    private(set) var deviceName = ""
    private let only: [pid_t]
    private var unit: AudioUnit?
    private var tap = AudioObjectID(kAudioObjectUnknown)
    private var aggregate = AudioObjectID(kAudioObjectUnknown)
    private var client: AVAudioFormat?
    private var mono: AVAudioFormat?
    private var scratch: AVAudioPCMBuffer?
    private var rateWatch: (device: AudioObjectID, block: AudioObjectPropertyListenerBlock)?

    init(only: [pid_t]) { self.only = only }

    func start() throws {
        stop()
        let desc: CATapDescription
        if only.isEmpty {
            desc = CATapDescription(stereoGlobalTapButExcludeProcesses: CA.process(pid: getpid()).map { [$0] } ?? [])
        } else {
            let processes = only.compactMap { CA.process(pid: $0) }
            guard !processes.isEmpty else { throw RecorderFailure("no sound from those processes yet") }
            desc = CATapDescription(stereoMixdownOfProcesses: processes)
            desc.muteBehavior = .muted
        }
        desc.name = "ActaViva"
        desc.isPrivate = true
        var tapID = AudioObjectID(kAudioObjectUnknown)
        var status = AudioHardwareCreateProcessTap(desc, &tapID)
        guard status == noErr else { throw fail("can't make the tap", status) }
        tap = tapID

        guard let output = CA.defaultOutput(), let outputUID = CA.uid(output) else { throw fail("no output device") }
        deviceName = CA.name(output) ?? ""
        let aggregateDesc: [String: Any] = [
            kAudioAggregateDeviceNameKey: "ActaViva",
            kAudioAggregateDeviceUIDKey: CA.aggregatePrefix + UUID().uuidString,
            kAudioAggregateDeviceMainSubDeviceKey: outputUID,
            kAudioAggregateDeviceIsPrivateKey: true,
            kAudioAggregateDeviceIsStackedKey: false,
            kAudioAggregateDeviceTapAutoStartKey: true,
            kAudioAggregateDeviceSubDeviceListKey: [[kAudioSubDeviceUIDKey: outputUID]],
            kAudioAggregateDeviceTapListKey: [[kAudioSubTapUIDKey: desc.uuid.uuidString, kAudioSubTapDriftCompensationKey: true]],
        ]
        var agg = AudioObjectID(kAudioObjectUnknown)
        status = AudioHardwareCreateAggregateDevice(aggregateDesc as CFDictionary, &agg)
        guard status == noErr else { throw fail("can't make the aggregate device", status) }
        aggregate = agg

        var component = AudioComponentDescription(componentType: kAudioUnitType_Output, componentSubType: kAudioUnitSubType_HALOutput,
                                                  componentManufacturer: kAudioUnitManufacturer_Apple, componentFlags: 0, componentFlagsMask: 0)
        guard let found = AudioComponentFindNext(nil, &component) else { throw fail("no HAL unit") }
        var made: AudioUnit?
        status = AudioComponentInstanceNew(found, &made)
        guard status == noErr, let unit = made else { throw fail("can't make the HAL unit", status) }
        self.unit = unit

        var off: UInt32 = 0, on: UInt32 = 1
        AudioUnitSetProperty(unit, kAudioOutputUnitProperty_EnableIO, kAudioUnitScope_Output, 0, &off, UInt32(MemoryLayout<UInt32>.size))
        AudioUnitSetProperty(unit, kAudioOutputUnitProperty_EnableIO, kAudioUnitScope_Input, 1, &on, UInt32(MemoryLayout<UInt32>.size))
        var device = agg
        status = AudioUnitSetProperty(unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0,
                                      &device, UInt32(MemoryLayout<AudioObjectID>.size))
        guard status == noErr else { throw fail("can't use the aggregate device", status) }

        var hardware = AudioStreamBasicDescription()
        var hardwareSize = UInt32(MemoryLayout<AudioStreamBasicDescription>.size)
        let read = AudioUnitGetProperty(unit, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Input, 1, &hardware, &hardwareSize)
        let rate = read == noErr && hardware.mSampleRate > 0 ? hardware.mSampleRate : (CA.rate(agg) ?? 48_000)
        var asbd = AudioStreamBasicDescription(
            mSampleRate: rate, mFormatID: kAudioFormatLinearPCM,
            mFormatFlags: kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked | kAudioFormatFlagIsNonInterleaved,
            mBytesPerPacket: 4, mFramesPerPacket: 1, mBytesPerFrame: 4, mChannelsPerFrame: 2, mBitsPerChannel: 32, mReserved: 0)
        guard let client = AVAudioFormat(streamDescription: &asbd) else { throw fail("no format") }
        self.client = client
        mono = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false)
        scratch = AVAudioPCMBuffer(pcmFormat: client, frameCapacity: 4096)
        status = AudioUnitSetProperty(unit, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Output, 1,
                                      &asbd, UInt32(MemoryLayout<AudioStreamBasicDescription>.size))
        guard status == noErr else { throw fail("can't set the format", status) }

        // An output device with inputs of its own, as a headset, puts them
        // first among the aggregate's channels: the tap's come after.
        let mics = CA.channels(output, input: true)
        note("system: aggregate has \(CA.channels(agg, input: true)) input channels, the unit \(hardware.mChannelsPerFrame), the output device \(mics)")
        if mics > 0 {
            var map: [Int32] = [Int32(mics), Int32(mics + 1)]
            status = AudioUnitSetProperty(unit, kAudioOutputUnitProperty_ChannelMap, kAudioUnitScope_Output, 1,
                                          &map, UInt32(MemoryLayout<Int32>.size * map.count))
            guard status == noErr else { throw fail("can't select the tap channels", status) }
        }

        var callback = AURenderCallbackStruct(
            inputProc: { ref, flags, timestamp, bus, frames, _ in
                Unmanaged<SystemTap>.fromOpaque(ref).takeUnretainedValue().render(flags, timestamp, bus, frames)
            },
            inputProcRefCon: Unmanaged.passUnretained(self).toOpaque())
        status = AudioUnitSetProperty(unit, kAudioOutputUnitProperty_SetInputCallback, kAudioUnitScope_Global, 0,
                                      &callback, UInt32(MemoryLayout<AURenderCallbackStruct>.size))
        guard status == noErr else { throw fail("can't set the callback", status) }
        status = AudioUnitInitialize(unit)
        guard status == noErr else { throw fail("can't initialize the HAL unit", status) }
        status = AudioOutputUnitStart(unit)
        guard status == noErr else { throw fail("can't start", status) }
        note("system: tap of \(only.isEmpty ? "every other app" : "\(only.count) processes") through \(deviceName) at \(Int(rate)) Hz")

        let was = CA.rate(output) ?? 0
        let block: AudioObjectPropertyListenerBlock = { [weak self] _, _ in
            guard let self, let now = CA.rate(output), now != was else { return }
            note("system: \(deviceName) went from \(Int(was)) to \(Int(now)) Hz")
            self.onRateChange?()
        }
        var addr = CA.address(kAudioDevicePropertyNominalSampleRate)
        if AudioObjectAddPropertyListenerBlock(output, &addr, DispatchQueue.global(qos: .utility), block) == noErr {
            rateWatch = (output, block)
        }
    }

    private func render(_ flags: UnsafeMutablePointer<AudioUnitRenderActionFlags>, _ timestamp: UnsafePointer<AudioTimeStamp>,
                        _ bus: UInt32, _ frames: UInt32) -> OSStatus {
        guard let unit, let client, let mono else { return noErr }
        if scratch == nil || scratch!.frameCapacity < frames { scratch = AVAudioPCMBuffer(pcmFormat: client, frameCapacity: frames) }
        guard let pcm = scratch else { return noErr }
        pcm.frameLength = frames
        let status = AudioUnitRender(unit, flags, timestamp, bus, frames, pcm.mutableAudioBufferList)
        guard status == noErr else { return status }
        guard let out = AVAudioPCMBuffer(pcmFormat: mono, frameCapacity: frames),
              let src = pcm.floatChannelData, let dst = out.floatChannelData?[0] else { return noErr }
        out.frameLength = frames
        let n = Int(frames)
        if pcm.format.channelCount >= 2 {
            for i in 0..<n { dst[i] = (src[0][i] + src[1][i]) * 0.5 }
        } else {
            dst.update(from: src[0], count: n)
        }
        onAudio?(out)
        return noErr
    }

    private func fail(_ message: String, _ status: OSStatus? = nil) -> RecorderFailure {
        stop()
        return RecorderFailure("system: " + message, status)
    }

    func stop() {
        if let (device, block) = rateWatch {
            var addr = CA.address(kAudioDevicePropertyNominalSampleRate)
            AudioObjectRemovePropertyListenerBlock(device, &addr, DispatchQueue.global(qos: .utility), block)
        }
        rateWatch = nil
        if let unit {
            AudioOutputUnitStop(unit)
            AudioUnitUninitialize(unit)
            AudioComponentInstanceDispose(unit)
        }
        unit = nil
        if aggregate != kAudioObjectUnknown { AudioHardwareDestroyAggregateDevice(aggregate) }
        aggregate = AudioObjectID(kAudioObjectUnknown)
        if tap != kAudioObjectUnknown { AudioHardwareDestroyProcessTap(tap) }
        tap = AudioObjectID(kAudioObjectUnknown)
        client = nil
        mono = nil
        scratch = nil
    }

    deinit { stop() }
}

// MARK: - The microphone

/// A microphone through the voice-processing unit, which takes out what the
/// output device plays (it would be in the recording twice: once from the
/// tap, once through the air), or as it is, through AVAudioEngine.
final class Mic {
    var onAudio: ((AVAudioPCMBuffer) -> Void)?
    var onChange: (() -> Void)?
    private(set) var deviceName = ""
    private(set) var echoCancel = false
    private var unit: AudioUnit?
    private var format: AVAudioFormat?
    private var engine: AVAudioEngine?
    private var observer: NSObjectProtocol?
    private let capacity = 16384
    private let scratch: UnsafeMutablePointer<Float>

    init() {
        scratch = UnsafeMutablePointer<Float>.allocate(capacity: capacity)
        scratch.initialize(repeating: 0, count: capacity)
    }

    deinit {
        stop()
        scratch.deallocate()
    }

    func start(device: AudioObjectID, plain: Bool) throws {
        stop()
        deviceName = CA.name(device) ?? ""
        if !plain, let output = CA.defaultOutput() {
            for rate in [48_000.0, 16_000.0] {
                if startVoiceProcessing(input: device, output: output, rate: rate) {
                    echoCancel = true
                    note("mic: \(deviceName), echo cancelled against \(CA.name(output) ?? "the output") at \(Int(rate)) Hz")
                    return
                }
            }
            note("mic: no echo cancellation for \(deviceName), recording it as it is")
        }
        echoCancel = false
        try startPlain(device)
        note("mic: \(deviceName) as it is")
    }

    private func startVoiceProcessing(input: AudioObjectID, output: AudioObjectID, rate: Double) -> Bool {
        var desc = AudioComponentDescription(componentType: kAudioUnitType_Output, componentSubType: kAudioUnitSubType_VoiceProcessingIO,
                                             componentManufacturer: kAudioUnitManufacturer_Apple, componentFlags: 0, componentFlagsMask: 0)
        guard let comp = AudioComponentFindNext(nil, &desc),
              let f = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false) else { return false }
        var made: AudioUnit?
        guard AudioComponentInstanceNew(comp, &made) == noErr, let u = made else { return false }
        func set<T>(_ property: AudioUnitPropertyID, _ scope: AudioUnitScope, _ element: AudioUnitElement, _ value: T) -> Bool {
            var v = value
            let status = AudioUnitSetProperty(u, property, scope, element, &v, UInt32(MemoryLayout<T>.size))
            if status != noErr { note("mic: voice processing property \(property) failed (\(status))") }
            return status == noErr
        }
        var ok = set(kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 1, input)
            && set(kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, output)
        _ = set(kAUVoiceIOProperty_VoiceProcessingEnableAGC, kAudioUnitScope_Global, 0, UInt32(0))
        _ = set(kAUVoiceIOProperty_OtherAudioDuckingConfiguration, kAudioUnitScope_Global, 0,
                AUVoiceIOOtherAudioDuckingConfiguration(mEnableAdvancedDucking: false, mDuckingLevel: .min))
        let asbd = f.streamDescription.pointee
        ok = ok && set(kAudioUnitProperty_StreamFormat, kAudioUnitScope_Output, 1, asbd)
            && set(kAudioUnitProperty_StreamFormat, kAudioUnitScope_Input, 0, asbd)
        ok = ok && set(kAudioOutputUnitProperty_SetInputCallback, kAudioUnitScope_Global, 0,
                       AURenderCallbackStruct(inputProc: { ref, flags, ts, _, frames, _ in
                           Unmanaged<Mic>.fromOpaque(ref).takeUnretainedValue().renderVoice(flags, ts, frames)
                       }, inputProcRefCon: Unmanaged.passUnretained(self).toOpaque()))
        guard ok, AudioUnitInitialize(u) == noErr else {
            AudioComponentInstanceDispose(u)
            return false
        }
        unit = u
        format = f
        let status = AudioOutputUnitStart(u)
        guard status == noErr else {
            note("mic: voice processing didn't start (\(status))")
            stop()
            return false
        }
        return true
    }

    private func renderVoice(_ flags: UnsafeMutablePointer<AudioUnitRenderActionFlags>, _ ts: UnsafePointer<AudioTimeStamp>,
                             _ frames: UInt32) -> OSStatus {
        guard let unit, let format, frames > 0, Int(frames) <= capacity else { return noErr }
        var list = AudioBufferList(mNumberBuffers: 1, mBuffers: AudioBuffer(mNumberChannels: 1, mDataByteSize: frames * 4, mData: scratch))
        let status = AudioUnitRender(unit, flags, ts, 1, frames, &list)
        guard status == noErr, let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames),
              let dst = out.floatChannelData?[0] else { return status }
        out.frameLength = frames
        dst.update(from: scratch, count: Int(frames))
        onAudio?(out)
        return noErr
    }

    private func startPlain(_ device: AudioObjectID) throws {
        let engine = AVAudioEngine()
        if let au = engine.inputNode.audioUnit {
            var id = device
            AudioUnitSetProperty(au, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, &id, UInt32(MemoryLayout<AudioObjectID>.size))
        }
        let input = engine.inputNode
        let inFormat = input.inputFormat(forBus: 0)
        guard inFormat.sampleRate > 0, inFormat.channelCount > 0,
              let mono = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: inFormat.sampleRate, channels: 1, interleaved: false) else {
            throw RecorderFailure("mic: no usable microphone")
        }
        input.installTap(onBus: 0, bufferSize: 4096, format: inFormat) { [weak self] buf, _ in
            guard let self, buf.frameLength > 0, let src = buf.floatChannelData,
                  let out = AVAudioPCMBuffer(pcmFormat: mono, frameCapacity: buf.frameLength), let dst = out.floatChannelData?[0] else { return }
            out.frameLength = buf.frameLength
            let n = Int(buf.frameLength), channels = Int(buf.format.channelCount)
            dst.update(from: src[0], count: n)
            if channels > 1 {
                for c in 1..<channels { for i in 0..<n { dst[i] += src[c][i] } }
                let scale = 1 / Float(channels)
                for i in 0..<n { dst[i] *= scale }
            }
            self.onAudio?(out)
        }
        engine.prepare()
        try engine.start()
        observer = NotificationCenter.default.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: nil) { [weak self] _ in
            note("mic: the audio configuration changed")
            self?.onChange?()
        }
        self.engine = engine
    }

    func stop() {
        if let unit {
            AudioOutputUnitStop(unit)
            AudioUnitUninitialize(unit)
            AudioComponentInstanceDispose(unit)
        }
        unit = nil
        format = nil
        if let observer { NotificationCenter.default.removeObserver(observer) }
        observer = nil
        if let engine {
            engine.inputNode.removeTap(onBus: 0)
            engine.stop()
        }
        engine = nil
    }
}

// MARK: - A session

struct OutputSilence {
    private var since: Double?

    mutating func check(now: Double, active: Bool, quietFor: Double) -> Bool {
        guard active else { since = nil; return false }
        if since == nil { since = now }
        return quietFor >= Session.silentAfter && now - (since ?? now) >= Session.silentAfter
    }
}

enum SystemStatus: Equatable, Sendable {
    case ok
    case quiet
    case failed

    static func evaluate(action: TapRecovery.Action, zeros: Bool) -> SystemStatus {
        if action == .warn { return .failed }
        if zeros { return .quiet }
        return .ok
    }

    var logLabel: String {
        switch self {
        case .ok: return "ok"
        case .quiet: return "quiet"
        case .failed: return "warn"
        }
    }

    var problem: Problem {
        switch self {
        case .ok: return .working
        case .quiet: return .quiet
        case .failed: return .failed
        }
    }
}

/// What one recording records: its two tracks, the sources feeding them,
/// and the watch over devices that come and go. Sources start and stop on
/// the control queue; what State reads is behind the lock.
final class Session: @unchecked Sendable {
    static let silentAfter = 6.0
    let opts: Options
    let clock = Clock()
    let preview: PreviewMix?
    private let folder: URL
    private let micTrack: Track?
    private let systemTrack: Track?
    private let control = DispatchQueue(label: "dev.actaviva.recorder.control")
    private let devices = DispatchQueue(label: "dev.actaviva.recorder.devices")
    private var mic: Mic?
    private var tap: AnyObject?
    private var stopped = false
    private var reopenedForSilence = false
    private var outputSilence = OutputSilence()
    private var recovery = TapRecovery()
    private var previousBuffers = 0
    private var selectedMicPresent = false
    private var loggedSystemSound = false
    private var restart: DispatchWorkItem?
    private var wanted: (mic: Bool, system: Bool) = (false, false)
    private var watch: DispatchSourceTimer?
    private var listeners: [(AudioObjectPropertyAddress, AudioObjectPropertyListenerBlock)] = []

    private struct Flags {
        var micFailed = false, systemFailed = false, micSilent = false
        var systemStatus = SystemStatus.ok
        var micName = "", echo = false, systemName = ""
    }
    private let lock = NSLock()
    private var flags = Flags()
    private func update(_ f: (inout Flags) -> Void) { lock.withLock { f(&flags) } }

    init(opts: Options) {
        self.opts = opts
        folder = URL(fileURLWithPath: opts.folder, isDirectory: true)
        preview = opts.preview ? PreviewMix() : nil
        micTrack = opts.microphone ? Track(url: folder.appendingPathComponent("mic.aac"), clock: clock, preview: preview) : nil
        systemTrack = opts.system ? Track(url: folder.appendingPathComponent("system.aac"), clock: clock, preview: preview) : nil
    }

    func begin() throws {
        guard opts.microphone || opts.system else { throw RecorderError.nothing }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        control.sync {
            note("start: mic=\(opts.microphone) system=\(opts.system) micAccess=\(Permissions.microphone())")
            // VoiceProcessingIO can add two echo-reference inputs to the
            // output. An aggregate started before that change stops calling
            // the HAL unit. Build its channel map only once the mic is up.
            recovery = TapRecovery(output: CA.defaultOutput())
            restartSources(microphone: opts.microphone, system: opts.system)
        }
        let f = lock.withLock { flags }
        guard (opts.system && !f.systemFailed) || (opts.microphone && !f.micFailed) else {
            control.sync { stopSources() }
            throw RecorderError.nothing
        }
        listen()
        let timer = DispatchSource.makeTimerSource(queue: control)
        timer.schedule(deadline: .now() + 0.5, repeating: 0.5)
        timer.setEventHandler { [weak self] in self?.checkSilence() }
        timer.resume()
        watch = timer
    }

    // On the control queue.
    private func startSystem(retrying: Bool = false) {
        guard #available(macOS 14.2, *) else {
            update { $0.systemFailed = true }
            note("system: needs macOS 14.2")
            return
        }
        let t = SystemTap(only: opts.onlyPIDs.map { pid_t($0) })
        let track = systemTrack
        previousBuffers = track?.meter.health().buffers ?? 0
        track?.restarting()
        outputSilence = OutputSilence()
        loggedSystemSound = false
        t.onAudio = { track?.push($0) }
        t.onRateChange = { [weak self] in self?.schedule(system: true) }
        do {
            try t.start()
            tap = t
            note("system: tap started, echo=\(mic?.echoCancel ?? false) access=\(Permissions.system())")
            update { $0.systemFailed = false; $0.systemStatus = .ok; $0.systemName = t.deviceName }
        } catch {
            update { $0.systemFailed = !retrying }
            note(error.localizedDescription)
        }
    }

    // On the control queue.
    private func stopSystem() {
        if #available(macOS 14.2, *) { (tap as? SystemTap)?.stop() }
        tap = nil
    }

    // On the control queue.
    private func startMic() {
        let chosen = opts.microphoneUID.isEmpty ? nil : CA.device(uid: opts.microphoneUID)
        selectedMicPresent = chosen != nil
        if !opts.microphoneUID.isEmpty, chosen == nil { note("mic: \(opts.microphoneUID) is gone, using the default") }
        guard let device = chosen ?? CA.defaultInput() else {
            mic = nil
            update { $0.micFailed = true; $0.echo = false }
            note("mic: no input device")
            return
        }
        let m = mic ?? Mic()
        let track = micTrack
        track?.restarting()
        m.onAudio = { track?.push($0) }
        m.onChange = { [weak self] in self?.schedule(mic: true) }
        do {
            do {
                try m.start(device: device, plain: opts.plain || recovery.plainMic)
            } catch where recovery.plainMic && !opts.plain {
                note("mic: plain input failed, restoring voice processing")
                try m.start(device: device, plain: false)
            }
            mic = m
            update { $0.micFailed = false; $0.micName = m.deviceName; $0.echo = m.echoCancel }
        } catch {
            mic = nil
            update { $0.micFailed = true; $0.echo = false }
            note(error.localizedDescription)
        }
    }

    // On the control queue.
    private func stopSources() {
        stopSystem()
        mic?.stop()
        mic = nil
    }

    private func restartSources(microphone: Bool, system: Bool, retrying: Bool = false) {
        for step in SourceStep.order(microphone: opts.microphone && microphone, system: opts.system,
                                     refreshTap: system, hasMic: mic != nil, hasTap: tap != nil) {
            switch step {
            case .stopTap: stopSystem()
            case .stopMic: mic?.stop()
            case .startMic: startMic()
            case .startTap: startSystem(retrying: retrying)
            }
        }
    }

    /// Starts sources again once the devices settle: a burst of changes,
    /// as when headphones are plugged in, restarts them once.
    private func schedule(mic: Bool = false, system: Bool = false) {
        control.async { [self] in
            guard !stopped else { return }
            wanted.mic = wanted.mic || (mic && opts.microphone)
            wanted.system = wanted.system || (system && opts.system)
            restart?.cancel()
            let work = DispatchWorkItem { [weak self] in
                guard let self, !self.stopped else { return }
                let w = self.wanted
                self.wanted = (false, false)
                let restoreEcho = self.recovery.changeOutput(to: CA.defaultOutput())
                self.restartSources(microphone: w.mic || restoreEcho, system: w.system)
            }
            restart = work
            control.asyncAfter(deadline: .now() + 0.5, execute: work)
        }
    }

    private func listen() {
        let watched: [(AudioObjectPropertySelector, @Sendable () -> Void)] = [
            (kAudioHardwarePropertyDefaultOutputDevice, { [weak self] in
                guard let self else { return }
                note("the output device changed")
                self.schedule(mic: self.lock.withLock { self.flags.echo }, system: true)
            }),
            (kAudioHardwarePropertyDefaultInputDevice, { [weak self] in
                guard let self, self.opts.microphoneUID.isEmpty else { return }
                note("the default microphone changed")
                self.schedule(mic: true)
            }),
            (kAudioHardwarePropertyDevices, { [weak self] in
                guard let self, self.opts.microphone, !self.opts.microphoneUID.isEmpty else { return }
                // Creating a private aggregate also fires this notification.
                // A disconnected USB mic must not start a restart loop.
                self.control.async {
                    guard !self.stopped else { return }
                    let present = CA.device(uid: self.opts.microphoneUID) != nil
                    if present != self.selectedMicPresent { self.schedule(mic: true) }
                }
            }),
        ]
        for (selector, act) in watched {
            var addr = CA.address(selector)
            let block: AudioObjectPropertyListenerBlock = { _, _ in act() }
            if AudioObjectAddPropertyListenerBlock(CA.system, &addr, devices, block) == noErr {
                listeners.append((addr, block))
            }
        }
    }

    // A stream of zeros can be legitimate. Only missing buffers trigger
    // recovery, and the first two retries never touch the microphone.
    private func checkSystem() {
        guard let track = systemTrack, opts.onlyPIDs.isEmpty,
              !lock.withLock({ flags.systemFailed }) else { return }
        let h = track.meter.health()
        let paused = clock.paused
        let active = !paused && CA.otherOutput()
        let buffers = h.buffers - previousBuffers
        previousBuffers = h.buffers
        let action = recovery.check(now: clock.elapsed(), buffers: buffers, paused: paused,
                                    active: active, echo: mic?.echoCancel == true)
        switch action {
        case .rebuild:
            note("system: no buffers during playback, rebuilding the tap")
            restartSources(microphone: false, system: true, retrying: true)
            return
        case .plainMic:
            note("system: still no buffers, retrying with a plain microphone; speaker audio may repeat")
            restartSources(microphone: true, system: true, retrying: true)
            return
        case .none, .warn:
            break
        }
        let zeros = outputSilence.check(now: uptime(), active: active && buffers > 0, quietFor: h.quietFor)
        let status = SystemStatus.evaluate(action: action, zeros: zeros)
        if !loggedSystemSound && h.running && track.meter.hasSignal {
            loggedSystemSound = true
            note("system: signal detected, echo=\(mic?.echoCancel ?? false)")
        }
        if status != lock.withLock({ flags.systemStatus }) {
            note("system: status=\(status.logLabel) otherOutput=\(active) buffers=\(h.running) echo=\(mic?.echoCancel ?? false) quietSeconds=\(Int(h.quietFor))")
            update { $0.systemStatus = status }
        }
    }

    /// A microphone giving nothing but zeros, as one muted or not allowed,
    /// is opened again once; still silent, it says so. On the control queue.
    private func checkSilence() {
        guard !stopped else { return }
        checkSystem()
        guard opts.microphone, let track = micTrack, mic != nil, !clock.paused else { return }
        let h = track.meter.health()
        guard h.running else { return }
        let was = lock.withLock { flags.micSilent }
        if h.quietFor < Self.silentAfter {
            if was {
                note("mic: sound again")
                update { $0.micSilent = false }
            }
            return
        }
        if !reopenedForSilence {
            reopenedForSilence = true
            note("mic: silent for \(Int(h.quietFor)) s, opening it again")
            restartSources(microphone: true, system: false)
            return
        }
        if !was {
            note("mic: still silent")
            update { $0.micSilent = true }
        }
    }

    func state() -> State {
        let f = lock.withLock { flags }
        func source(_ on: Bool, _ track: Track?, _ permission: Permission, _ problem: Problem,
                    _ device: String, _ echo: Bool) -> Source {
            guard on, let track else {
                return Source(on: false, running: false, level: 0, heard: false, device: "", echoCancel: false, problem: .working)
            }
            let m = track.meter.take()
            let resolved: Problem = permission == .denied ? .notAllowed : problem
            return Source(on: true, running: m.running, level: Double(m.level), heard: m.heard, device: device, echoCancel: echo, problem: resolved)
        }
        let micProblem: Problem = f.micFailed ? .failed : f.micSilent ? .silent : .working
        let systemProblem: Problem = f.systemFailed ? .failed : f.systemStatus.problem
        return State(recording: true, paused: clock.paused, seconds: clock.elapsed(),
                     microphone: source(opts.microphone, micTrack, opts.microphone ? Permissions.microphone() : .granted,
                                        micProblem, f.micName, f.echo),
                     system: source(opts.system, systemTrack, opts.system ? Permissions.system() : .granted,
                                    systemProblem, f.systemName, false))
    }

    func finish() -> Result {
        control.sync {
            stopped = true
            clock.setPaused(true)
            restart?.cancel()
            watch?.cancel()
            for (addr, block) in listeners {
                var a = addr
                AudioObjectRemovePropertyListenerBlock(CA.system, &a, devices, block)
            }
            listeners = []
            stopSources()
        }
        let seconds = clock.elapsed()
        func path(_ track: Track?) -> String {
            guard let track, track.close(at: seconds) > 0, FileManager.default.fileExists(atPath: track.url.path) else { return "" }
            return track.url.path
        }
        let micPath = path(micTrack), systemPath = path(systemTrack)
        note("stopped after \(Int(seconds)) s: mic \(micPath.isEmpty ? "-" : "written"), system \(systemPath.isEmpty ? "-" : "written")")
        return Result(seconds: seconds, microphone: micPath, system: systemPath,
                      microphoneHeard: micTrack?.meter.everHeard ?? false, systemHeard: systemTrack?.meter.everHeard ?? false)
    }
}

// MARK: - Meetings

/// The meeting apps that use a microphone now, from the processes Core
/// Audio knows (an app's helpers count as the app).
enum Meetings {
    static let apps: Set<String> = [
        "us.zoom.xos", "com.tencent.meeting", "com.microsoft.teams2", "com.microsoft.teams",
        "com.electron.lark", "com.bytedance.lark", "com.larksuite.larkApp", "com.alibaba.DingTalkMac",
        "com.tencent.WeWorkMac", "Cisco-Systems.Spark", "com.webex.meetingmanager", "com.apple.FaceTime",
    ]

    @MainActor static func now() -> [App] {
        var running: [String: String] = [:]
        for app in NSWorkspace.shared.runningApplications {
            guard let id = app.bundleIdentifier, apps.contains(id) else { continue }
            running[id] = app.localizedName ?? id
        }
        guard !running.isEmpty else { return [] }
        let ids = Set(running.keys)
        var found: [String: String] = [:]
        for process in CA.objects(CA.system, kAudioHardwarePropertyProcessObjectList) {
            guard CA.value(process, kAudioProcessPropertyIsRunningInput, UInt32(0)) ?? 0 != 0,
                  let bundle = CA.string(process, kAudioProcessPropertyBundleID), let app = owner(of: bundle, among: ids) else { continue }
            found[app] = running[app]
        }
        return found.map { App(bundleID: $0.key, name: $0.value) }.sorted { $0.name < $1.name }
    }

    /// The running app a process belongs to: its bundle ID, or a prefix of
    /// it, as us.zoom.xos for us.zoom.xos.helper.
    static func owner(of bundle: String, among running: Set<String>) -> String? {
        var parts = bundle.split(separator: ".").map(String.init)
        while !parts.isEmpty {
            let id = parts.joined(separator: ".")
            if running.contains(id) { return id }
            parts.removeLast()
        }
        return nil
    }
}
