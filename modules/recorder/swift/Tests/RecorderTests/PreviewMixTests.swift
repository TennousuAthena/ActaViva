import AVFoundation
import XCTest
@testable import Recorder

final class PreviewMixTests: XCTestCase {
    private func buffer(_ rate: Double, frames: Int, level: Float) -> AVAudioPCMBuffer {
        let f = AVAudioFormat(standardFormatWithSampleRate: rate, channels: 1)!
        let b = AVAudioPCMBuffer(pcmFormat: f, frameCapacity: AVAudioFrameCount(frames))!
        b.frameLength = b.frameCapacity
        b.floatChannelData![0].update(repeating: level, count: frames)
        return b
    }

    private func samples(_ data: Data) -> [Int16] {
        data.withUnsafeBytes { $0.bindMemory(to: Int16.self).map { Int16(littleEndian: $0) } }
    }

    func testMixAndPause() throws {
        let mix = try XCTUnwrap(PreviewMix())
        mix.add(buffer(16000, frames: 8, level: 0.5), at: 0)
        mix.add(buffer(16000, frames: 4, level: 0.8), at: 4)
        XCTAssertTrue(mix.read(elapsed: 0.1).isEmpty)
        let pcm = samples(mix.read(elapsed: 0.1, flush: true))
        XCTAssertEqual(pcm.count, 1600)
        XCTAssertEqual(pcm[0], 16383)
        XCTAssertEqual(pcm[4], Int16.max)
        XCTAssertTrue(pcm.dropFirst(8).allSatisfy { $0 == 0 })
        XCTAssertTrue(mix.read(elapsed: 0.1, flush: true).isEmpty)
        mix.add(buffer(16000, frames: 1600, level: -0.5), at: 1600)
        XCTAssertEqual(samples(mix.read(elapsed: 0.4)).first, -16383)
    }

    func testLateTrackAndBufferWrap() throws {
        let mix = try XCTUnwrap(PreviewMix())
        mix.add(buffer(16000, frames: 1600, level: 0.5), at: 0)
        mix.add(buffer(16000, frames: 1600, level: -0.5), at: 160000)
        mix.add(buffer(16000, frames: 1600, level: 0.5), at: 0)
        let pcm = samples(mix.read(elapsed: 10.3))
        XCTAssertEqual(pcm.count, 64000)
        XCTAssertTrue(pcm.dropLast(1600).allSatisfy { $0 == 0 })
        XCTAssertTrue(pcm.suffix(1600).allSatisfy { $0 == -16383 })
    }

    func testWritingAACAndMixingDifferentRates() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: folder) }
        let mix = try XCTUnwrap(PreviewMix())
        let clock = Clock()
        for rate in [44100, 48000] {
            let url = folder.appendingPathComponent("\(rate).aac")
            let track = Track(url: url, clock: clock, preview: mix)
            let pcm = buffer(Double(rate), frames: rate / 100, level: 0.25)
            clock.setPaused(true)
            track.push(pcm)
            clock.setPaused(false)
            for _ in 0..<100 { track.push(pcm) }
            XCTAssertEqual(track.close(), Int64(rate))
            XCTAssertGreaterThan(try Data(contentsOf: url).count, 0)
        }
        let result = samples(mix.read(elapsed: 1.2))
        XCTAssertEqual(result.count, 16000)
        // Resamplers have a short lead-in and tail.
        XCTAssertTrue(result[160..<15840].allSatisfy { abs(Int($0) - 16383) < 100 })
    }

    func testRestartFillsOnlyMissingAudioAndPadsTheEnd() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: folder) }
        var now = 0.0
        let clock = Clock { now }
        let mix = try XCTUnwrap(PreviewMix())
        let track = Track(url: folder.appendingPathComponent("system.aac"), clock: clock, preview: mix)
        let pcm = buffer(16000, frames: 1600, level: 0.5)
        now = 0.1
        track.push(pcm)
        clock.setPaused(true)
        now += 60
        track.push(pcm)
        clock.setPaused(false)
        track.restarting()
        now += 0.2 // 100 ms lost during the restart, then 100 ms of sound.
        track.push(pcm)
        now += 0.1
        XCTAssertEqual(track.close(at: clock.elapsed()), 6400)
        let data = samples(mix.read(elapsed: 0.4, flush: true))
        XCTAssertEqual(data.count, 6400)
        XCTAssertEqual(data[800], 16383)
        XCTAssertEqual(data[2400], 0)
        XCTAssertEqual(data[4000], 16383)
        XCTAssertEqual(data[5600], 0)
    }

    func testLateTapAndRestartStayAlignedInAAC() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        var now = 0.0
        let clock = Clock { now }
        let mic = Track(url: dir.appendingPathComponent("mic.aac"), clock: clock, preview: nil)
        let tap = Track(url: dir.appendingPathComponent("system.aac"), clock: clock, preview: nil)
        mic.restarting()
        tap.restarting()
        for i in 0..<400 {
            if i == 100 {
                clock.setPaused(true)
                now += 2
                clock.setPaused(false)
            }
            now += 0.01
            let pcm = buffer(48000, frames: 480, level: 0)
            if i == 50 || i == 350 { pcm.floatChannelData![0][0] = 0.9 }
            mic.push(pcm)
            if i == 310 { tap.restarting() }
            if i >= 17 && !(110..<310).contains(i) { tap.push(pcm) }
        }
        func peaks(_ track: Track) throws -> [Int] {
            XCTAssertEqual(track.close(at: clock.elapsed()), 192000)
            let file = try AVAudioFile(forReading: track.url)
            let pcm = try XCTUnwrap(AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: 4096))
            var samples = [Float]()
            while file.framePosition < file.length {
                let remaining = file.length - file.framePosition
                try file.read(into: pcm, frameCount: min(4096, AVAudioFrameCount(remaining)))
                guard pcm.frameLength > 0 else { break }
                samples.append(contentsOf: UnsafeBufferPointer(start: pcm.floatChannelData![0], count: Int(pcm.frameLength)))
            }
            XCTAssertEqual(Int64(samples.count), file.length)
            return try [24000, 168000].map { position in
                try XCTUnwrap(samples[position..<(position + 4096)].firstIndex { abs($0) > 0.1 })
            }
        }
        let reference = try peaks(mic)
        XCTAssertEqual(try peaks(tap), reference)
    }
}
