import XCTest
@testable import Recorder

final class TapRecoveryTests: XCTestCase {
    private var watch = TapRecovery(output: 1)
    private func tick(_ now: Double, buffers: Int = 0, paused: Bool = false, active: Bool = true,
                      echo: Bool = true) -> TapRecovery.Action {
        watch.check(now: now, buffers: buffers, paused: paused, active: active, echo: echo)
    }

    func testNoFirstBufferAndMidSessionLoss() {
        XCTAssertEqual(tick(0), .none)
        XCTAssertEqual(tick(1), .none)
        XCTAssertEqual(tick(1.5), .rebuild)
        XCTAssertEqual(tick(2, buffers: 8), .none)
        XCTAssertEqual(tick(90), .none)
        XCTAssertEqual(tick(91.5), .rebuild)
    }

    func testSilentBuffersAndIdleOutputDoNotRestart() {
        let meter = Meter()
        var zero: Float = 0
        for i in 0..<40 {
            meter.measure(&zero, 1)
            XCTAssertEqual(meter.take().level, 0)
            XCTAssertEqual(meter.health().buffers, i + 1)
            XCTAssertEqual(tick(Double(i), buffers: meter.health().buffers - i), .none)
            meter.restarted()
            XCTAssertEqual(meter.health().buffers, i + 1)
        }
        XCTAssertFalse(meter.everHeard)
        XCTAssertEqual(tick(39.5, active: false), .none)
        XCTAssertEqual(tick(40), .none)
        XCTAssertEqual(tick(41.5), .rebuild)
    }

    func testRecoveryBudgetAndNewOutput() {
        for (i, action) in [TapRecovery.Action.rebuild, .rebuild, .plainMic].enumerated() {
            XCTAssertEqual(tick(Double(i * 2)), .none)
            XCTAssertEqual(tick(Double(i * 2) + 1.5), action)
        }
        XCTAssertTrue(watch.plainMic)
        XCTAssertEqual(tick(6, echo: false), .none)
        XCTAssertEqual(tick(8, echo: false), .warn)
        XCTAssertEqual(tick(40, echo: false), .warn)
        XCTAssertEqual(tick(41, buffers: 8, echo: false), .none)
        XCTAssertFalse(watch.changeOutput(to: 1))
        XCTAssertTrue(watch.plainMic)
        XCTAssertTrue(watch.changeOutput(to: 2))
        XCTAssertFalse(watch.plainMic)
        XCTAssertEqual(tick(42), .none)
        XCTAssertEqual(tick(44), .rebuild)
    }

    func testNoMicFallbackWithoutEcho() {
        for i in 0...2 {
            XCTAssertEqual(tick(Double(i * 2), echo: false), .none)
            XCTAssertEqual(tick(Double(i * 2) + 1.5, echo: false), i < 2 ? .rebuild : .warn)
        }
        XCTAssertFalse(watch.plainMic)
    }

    func testPauseAndResume() {
        XCTAssertEqual(tick(0), .none)
        XCTAssertEqual(tick(1, paused: true), .none)
        XCTAssertEqual(tick(180, paused: true), .none)
        XCTAssertEqual(tick(181), .none)
        XCTAssertEqual(tick(182), .none)
        XCTAssertEqual(tick(183), .rebuild)
    }

    func testStartAndDeviceChanges() {
        XCTAssertEqual(SourceStep.order(microphone: true, system: true, refreshTap: true, hasMic: false, hasTap: false),
                       [.startMic, .startTap])
        // Changing the mic alone, or both routes when a headset comes or goes.
        for changeOutput in [false, true] {
            XCTAssertEqual(SourceStep.order(microphone: true, system: true, refreshTap: changeOutput, hasMic: true, hasTap: true),
                           [.stopTap, .stopMic, .startMic, .startTap])
        }
        // A tap stall, sample rate change or new output with a plain microphone.
        XCTAssertEqual(SourceStep.order(microphone: false, system: true, refreshTap: true, hasMic: true, hasTap: true),
                       [.stopTap, .startTap])
        XCTAssertEqual(SourceStep.order(microphone: true, system: false, refreshTap: true, hasMic: true, hasTap: false),
                       [.stopMic, .startMic])
        XCTAssertEqual(SourceStep.order(microphone: false, system: true, refreshTap: true, hasMic: false, hasTap: false),
                       [.startTap])
    }
}
