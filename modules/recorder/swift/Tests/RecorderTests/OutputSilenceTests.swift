import XCTest
@testable import Recorder

final class OutputSilenceTests: XCTestCase {
    func testOnlySustainedOutputAndZeros() {
        var watch = OutputSilence()
        XCTAssertFalse(watch.check(now: 60, active: false, quietFor: 60))
        XCTAssertFalse(watch.check(now: 61, active: true, quietFor: 61))
        XCTAssertFalse(watch.check(now: 66, active: true, quietFor: 66))
        XCTAssertTrue(watch.check(now: 67, active: true, quietFor: 67))
        XCTAssertFalse(watch.check(now: 68, active: true, quietFor: 0))
        XCTAssertFalse(watch.check(now: 73, active: true, quietFor: 5))
        XCTAssertTrue(watch.check(now: 74, active: true, quietFor: 6))
        XCTAssertFalse(watch.check(now: 75, active: false, quietFor: 7))
        XCTAssertFalse(watch.check(now: 130, active: true, quietFor: 62))
    }

    private func evaluateSystem(
        recovery: inout TapRecovery,
        silence: inout OutputSilence,
        now: Double,
        buffers: Int,
        paused: Bool = false,
        otherOutput: Bool = true,
        quietFor: Double,
        echo: Bool = false
    ) -> SystemStatus {
        let active = !paused && otherOutput
        let action = recovery.check(now: now, buffers: buffers, paused: paused, active: active, echo: echo)
        let zeros = silence.check(now: now, active: active && buffers > 0, quietFor: quietFor)
        return SystemStatus.evaluate(action: action, zeros: zeros)
    }

    func testQuietDistinguishedFromFailureAndRecovers() {
        var recovery = TapRecovery(output: 1)
        var silence = OutputSilence()

        // 1. Sustained zero buffers while capture works -> .quiet (NOT .failed),
        // then sound returns -> .ok immediately.
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 10, buffers: 4, quietFor: 10), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 15.5, buffers: 4, quietFor: 15.5), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 16, buffers: 4, quietFor: 16), .quiet)
        XCTAssertEqual(SystemStatus.quiet.problem, .quiet)
        XCTAssertEqual(SystemStatus.quiet.logLabel, "quiet")
        // Sound returns -> immediately back to .ok.
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 16.5, buffers: 4, quietFor: 0), .ok)

        // 2. Paused clears .quiet and never reports quiet.
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 20, buffers: 4, quietFor: 3.5), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 22.5, buffers: 4, quietFor: 6.0), .quiet)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 23, buffers: 4, paused: true, quietFor: 6.5), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 40, buffers: 4, paused: true, quietFor: 23.5), .ok)
    }

    func testTapWarnReportsFailedRecoversOnBuffersAndClearsWhenPaused() {
        var recovery = TapRecovery(output: 1)
        var silence = OutputSilence()

        // Exhaust the 2 rebuild retries without echo fallback -> .warn -> .failed.
        for i in 0..<2 {
            let t = Double(i * 2)
            _ = recovery.check(now: t, buffers: 0, paused: false, active: true, echo: false)
            XCTAssertEqual(recovery.check(now: t + 1.5, buffers: 0, paused: false, active: true, echo: false), .rebuild)
        }
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 10, buffers: 0, quietFor: 10), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 11.5, buffers: 0, quietFor: 11.5), .failed)
        XCTAssertEqual(SystemStatus.failed.problem, .failed)
        XCTAssertEqual(SystemStatus.failed.logLabel, "warn")

        // While paused, .failed is not shown.
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 12, buffers: 0, paused: true, quietFor: 12), .ok)

        // Resuming with still no buffers returns to .failed after timeout.
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 13, buffers: 0, quietFor: 13), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 14.5, buffers: 0, quietFor: 14.5), .failed)

        // Once buffers arrive again with audible sound, status recovers to .ok.
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 15, buffers: 8, quietFor: 0), .ok)

        // If recovered buffers stay silent for 6s, transitions to .quiet (not .failed).
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 16, buffers: 8, quietFor: 1), .ok)
        XCTAssertEqual(evaluateSystem(recovery: &recovery, silence: &silence, now: 22, buffers: 8, quietFor: 7), .quiet)
    }
}
