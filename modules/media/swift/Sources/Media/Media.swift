// Reads sound with AVAssetReader and writes AAC with AVAssetWriter.

import AVFoundation
import Foundation

public func makeMedia() throws -> any Media { SystemMedia() }

final class SystemMedia: Media, @unchecked Sendable {
    func probe(path: String) async throws -> Info {
        let asset = open(path)
        let tracks: [AVAssetTrack]
        do { tracks = try await asset.loadTracks(withMediaType: .audio) } catch { throw MediaError.unreadable }
        var created = 0.0
        if let item = try? await asset.load(.creationDate), let date = try? await item.load(.dateValue) {
            created = date.timeIntervalSince1970
        }
        if tracks.isEmpty { return Info(audio: false, seconds: 0, created: created) }
        // A file the system opens may still have sound it can't decode.
        let source = try await Source(path, rate: 16000)
        guard try source.next() != nil else { return Info(audio: false, seconds: 0, created: created) }
        source.cancel()
        return Info(audio: true, seconds: source.seconds, created: created)
    }

    func wav(src: String, dst: String, rate: Int, from: Double, seconds: Double) async throws {
        let source = try await Source(src, rate: Double(rate), from: from, seconds: seconds)
        try await finishing(dst) {
            let out = try WAVFile(dst, rate: rate)
            while let samples = try source.next() {
                try Task.checkCancellation()
                try out.write(samples)
            }
            try out.close()
        }
    }

    func m4A(srcs: [String], dst: String, kbps: Int) async throws {
        var rate = 0.0
        for s in srcs { rate = max(rate, try await Source.nativeRate(s)) }
        // AAC-LC takes so many bits a second for a rate, and no more.
        let (outRate, bits): (Double, Int) = switch rate {
        case ...16000: (16000, min(kbps, 32))
        case ...24000: (24000, min(kbps, 48))
        case 44100: (44100, kbps)
        default: (48000, kbps)
        }
        var sources: [Source] = []
        for s in srcs { sources.append(try await Source(s, rate: outRate)) }
        try await finishing(dst) {
            let out = try AACFile(dst, rate: outRate, bits: bits * 1000)
            if sources.count == 1 {
                while let samples = try sources[0].next() { try await out.write(samples) }
            } else {
                let mix = Mix(sources)
                var limiter = Limiter(rate: outRate, limit: 0.97)
                while let samples = try mix.next() { try await out.write(limiter.pass(samples)) }
                try await out.write(limiter.rest())
            }
            try await out.close()
        }
    }

    /// Leaves no half-written file behind.
    private func finishing(_ dst: String, _ work: () async throws -> Void) async throws {
        try? FileManager.default.removeItem(atPath: dst)
        do { try await work() } catch {
            try? FileManager.default.removeItem(atPath: dst)
            throw error
        }
    }
}

private func open(_ path: String) -> AVURLAsset {
    // ADTS and MP3 files don't say how long they are: have them read for it.
    AVURLAsset(url: URL(fileURLWithPath: path), options: [AVURLAssetPreferPreciseDurationAndTimingKey: true])
}

// MARK: - Reading

/// A file's sound, mono at a rate, piece by piece.
final class Source: @unchecked Sendable {
    let seconds: Double
    private let reader: AVAssetReader
    private let output: AVAssetReaderAudioMixOutput

    static func tracks(_ asset: AVURLAsset) async throws -> [AVAssetTrack] {
        let all: [AVAssetTrack]
        do { all = try await asset.loadTracks(withMediaType: .audio) } catch { throw MediaError.unreadable }
        // A film's other languages are tracks turned off.
        var on: [AVAssetTrack] = []
        for t in all where (try? await t.load(.isEnabled)) ?? true { on.append(t) }
        let used = on.isEmpty ? all : on
        if used.isEmpty { throw MediaError.noAudio }
        return used
    }

    /// The highest rate among a file's sound tracks.
    static func nativeRate(_ path: String) async throws -> Double {
        var rate = 0.0
        for t in try await tracks(open(path)) {
            for d in (try? await t.load(.formatDescriptions)) ?? [] {
                rate = max(rate, d.audioStreamBasicDescription?.mSampleRate ?? 0)
            }
        }
        return rate > 0 ? rate : 48000
    }

    init(_ path: String, rate: Double, from: Double = 0, seconds: Double = 0) async throws {
        let asset = open(path)
        let tracks = try await Source.tracks(asset)
        self.seconds = ((try? await asset.load(.duration)) ?? .zero).seconds
        do { reader = try AVAssetReader(asset: asset) } catch { throw MediaError.unreadable }
        output = AVAssetReaderAudioMixOutput(audioTracks: tracks, audioSettings: [
            AVFormatIDKey: kAudioFormatLinearPCM, AVSampleRateKey: rate, AVNumberOfChannelsKey: 2,
            AVLinearPCMBitDepthKey: 32, AVLinearPCMIsFloatKey: true, AVLinearPCMIsBigEndianKey: false,
            AVLinearPCMIsNonInterleaved: false,
        ])
        output.alwaysCopiesSampleData = false
        guard reader.canAdd(output) else { throw MediaError.unreadable }
        reader.add(output)
        if from > 0 || seconds > 0 {
            let scale: CMTimeScale = 48000
            reader.timeRange = CMTimeRange(start: CMTime(seconds: from, preferredTimescale: scale),
                                           duration: seconds > 0 ? CMTime(seconds: seconds, preferredTimescale: scale) : .positiveInfinity)
        }
        guard reader.startReading() else { throw MediaError.unreadable }
    }

    func cancel() { reader.cancelReading() }

    /// The next piece, nil at the end.
    func next() throws -> [Float]? {
        while true {
            try Task.checkCancellation()
            guard let buffer = output.copyNextSampleBuffer() else {
                if reader.status == .failed { throw MediaError.unreadable }
                return nil
            }
            guard let block = CMSampleBufferGetDataBuffer(buffer) else { continue }
            let bytes = CMBlockBufferGetDataLength(block)
            var stereo = [Float](repeating: 0, count: bytes / 4)
            guard CMBlockBufferCopyDataBytes(block, atOffset: 0, dataLength: stereo.count * 4, destination: &stereo) == noErr
            else { throw MediaError.unreadable }
            if stereo.isEmpty { continue }
            return (0..<stereo.count / 2).map { (stereo[2 * $0] + stereo[2 * $0 + 1]) / 2 }
        }
    }
}

/// Several sounds added up from their starts, as long as the longest.
final class Mix {
    private let sources: [Source]
    private var held: [[Float]]
    private var done: [Bool]

    init(_ sources: [Source]) {
        self.sources = sources
        held = sources.map { _ in [] }
        done = sources.map { _ in false }
    }

    func next() throws -> [Float]? {
        for i in sources.indices where held[i].isEmpty && !done[i] {
            if let more = try sources[i].next() { held[i] = more } else { done[i] = true }
        }
        let going = sources.indices.filter { !held[$0].isEmpty }
        guard let n = going.map({ held[$0].count }).min() else { return nil }
        var out = [Float](repeating: 0, count: n)
        for i in going {
            for k in 0..<n { out[k] += held[i][k] }
            held[i].removeFirst(n)
        }
        return out
    }
}

/// Keeps a sound under a limit: 5 ms ahead of a peak it turns down in a
/// straight line, and comes back up over about 50 ms. The sound isn't moved.
struct Limiter {
    private let limit: Float, ahead: Int, release: Float
    private var wait: [Float] = []        // samples not out yet
    private var need: [Float] = []        // the gain each of them needs
    private var recent: [Float]           // the last `ahead` gains, averaged for the ramp
    private var sum: Float
    private var at = 0
    private var env: Float = 1

    init(rate: Double, limit: Float) {
        self.limit = limit
        ahead = max(1, Int(rate * 0.005))
        release = 1 / Float(rate * 0.05)
        recent = [Float](repeating: 1, count: ahead)
        sum = Float(ahead)
    }

    mutating func pass(_ samples: [Float]) -> [Float] {
        wait += samples
        need += samples.map { abs($0) > limit ? limit / abs($0) : 1 }
        return out(wait.count - ahead)
    }

    mutating func rest() -> [Float] {
        need += [Float](repeating: 1, count: ahead)
        return out(wait.count)
    }

    private mutating func out(_ n: Int) -> [Float] {
        if n <= 0 { return [] }
        // The least gain needed from here to `ahead` on, then its average
        // over the last `ahead`: down to it by the time the peak is out.
        var low = [Float](repeating: 1, count: n)
        var queue: [Int] = [], head = 0
        for j in 0..<min(need.count, n + ahead) {
            while queue.count > head, need[queue[queue.count - 1]] >= need[j] { queue.removeLast() }
            queue.append(j)
            let i = j - ahead + 1
            if i >= 0 && i < n {
                while queue[head] < i { head += 1 }
                low[i] = need[queue[head]]
            }
        }
        var result = [Float](repeating: 0, count: n)
        for i in 0..<n {
            env = min(low[i], env + release)
            sum += env - recent[at]
            recent[at] = env
            at = (at + 1) % ahead
            result[i] = max(-limit, min(limit, wait[i] * min(1, sum / Float(ahead))))
        }
        wait.removeFirst(n)
        need.removeFirst(min(n, need.count))
        return result
    }
}

// MARK: - Writing

/// A mono 16-bit PCM WAV with the plain 44-byte header.
final class WAVFile {
    private let file: FileHandle
    private let rate: Int
    private var bytes = 0

    init(_ path: String, rate: Int) throws {
        guard FileManager.default.createFile(atPath: path, contents: nil), let f = FileHandle(forWritingAtPath: path)
        else { throw MediaError.write }
        file = f
        self.rate = rate
        try put(header())
    }

    func write(_ samples: [Float]) throws {
        let pcm = samples.map { Int16(max(-32768, min(32767, ($0 * 32768).rounded()))).littleEndian }
        try put(pcm.withUnsafeBytes { Data($0) })
        bytes += pcm.count * 2
    }

    func close() throws {
        do {
            try file.seek(toOffset: 0)
            try file.write(contentsOf: header())
            try file.close()
        } catch { throw MediaError.write }
    }

    private func put(_ d: Data) throws {
        do { try file.write(contentsOf: d) } catch { throw MediaError.write }
    }

    private func header() -> Data {
        var d = Data()
        func u32(_ v: Int) { withUnsafeBytes(of: UInt32(clamping: v).littleEndian) { d.append(contentsOf: $0) } }
        func u16(_ v: Int) { withUnsafeBytes(of: UInt16(v).littleEndian) { d.append(contentsOf: $0) } }
        d.append(contentsOf: "RIFF".utf8); u32(36 + bytes); d.append(contentsOf: "WAVEfmt ".utf8)
        u32(16); u16(1); u16(1); u32(rate); u32(2 * rate); u16(2); u16(16)
        d.append(contentsOf: "data".utf8); u32(bytes)
        return d
    }
}

/// A mono AAC file in an MP4 container, its index first.
final class AACFile {
    private let writer: AVAssetWriter
    private let input: AVAssetWriterInput
    private let format: CMAudioFormatDescription
    private let rate: Double
    private var frames: Int64 = 0

    init(_ path: String, rate: Double, bits: Int) throws {
        self.rate = rate
        do { writer = try AVAssetWriter(outputURL: URL(fileURLWithPath: path), fileType: .m4a) } catch { throw MediaError.write }
        writer.shouldOptimizeForNetworkUse = true
        input = AVAssetWriterInput(mediaType: .audio, outputSettings: [
            AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: rate, AVNumberOfChannelsKey: 1, AVEncoderBitRateKey: bits,
        ])
        input.expectsMediaDataInRealTime = false
        var pcm = AudioStreamBasicDescription(
            mSampleRate: rate, mFormatID: kAudioFormatLinearPCM, mFormatFlags: kAudioFormatFlagsNativeFloatPacked,
            mBytesPerPacket: 4, mFramesPerPacket: 1, mBytesPerFrame: 4, mChannelsPerFrame: 1, mBitsPerChannel: 32, mReserved: 0)
        var made: CMAudioFormatDescription?
        CMAudioFormatDescriptionCreate(allocator: nil, asbd: &pcm, layoutSize: 0, layout: nil, magicCookieSize: 0,
                                       magicCookie: nil, extensions: nil, formatDescriptionOut: &made)
        guard let made, writer.canAdd(input) else { throw MediaError.write }
        format = made
        writer.add(input)
        guard writer.startWriting() else { throw MediaError.write }
        writer.startSession(atSourceTime: .zero)
    }

    func write(_ samples: [Float]) async throws {
        if samples.isEmpty { return }
        while !input.isReadyForMoreMediaData {
            if writer.status != .writing { throw MediaError.write }
            try await Task.sleep(nanoseconds: 2_000_000)
        }
        let size = samples.count * 4
        var block: CMBlockBuffer?
        var sample: CMSampleBuffer?
        guard CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: size, blockAllocator: nil,
                                                 customBlockSource: nil, offsetToData: 0, dataLength: size, flags: 0,
                                                 blockBufferOut: &block) == noErr, let block,
              samples.withUnsafeBytes({ CMBlockBufferReplaceDataBytes(with: $0.baseAddress!, blockBuffer: block,
                                                                      offsetIntoDestination: 0, dataLength: size) }) == noErr,
              CMAudioSampleBufferCreateReadyWithPacketDescriptions(
                allocator: nil, dataBuffer: block, formatDescription: format, sampleCount: samples.count,
                presentationTimeStamp: CMTime(value: frames, timescale: CMTimeScale(rate)), packetDescriptions: nil,
                sampleBufferOut: &sample) == noErr, let sample,
              input.append(sample)
        else { throw MediaError.write }
        frames += Int64(samples.count)
    }

    func close() async throws {
        input.markAsFinished()
        await writer.finishWriting()
        guard writer.status == .completed else { throw MediaError.write }
    }
}
