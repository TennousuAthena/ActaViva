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
}
