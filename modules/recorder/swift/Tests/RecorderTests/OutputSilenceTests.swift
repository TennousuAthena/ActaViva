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
}
