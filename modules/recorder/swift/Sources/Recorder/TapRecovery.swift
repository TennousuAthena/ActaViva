/// Changing the mic can remove or add echo-reference inputs. Tear down
/// the old aggregate first and always build the new one last.
enum SourceStep {
    case stopTap, stopMic, startMic, startTap

    static func order(microphone: Bool, system: Bool, refreshTap: Bool, hasMic: Bool, hasTap: Bool) -> [SourceStep] {
        let rebuild = system && (refreshTap || microphone)
        var steps: [SourceStep] = []
        if rebuild && hasTap { steps.append(.stopTap) }
        if microphone && hasMic { steps.append(.stopMic) }
        if microphone { steps.append(.startMic) }
        if rebuild { steps.append(.startTap) }
        return steps
    }
}

/// A global tap may wait for another app to start playing. Only count time
/// when buffers are expected. A silent buffer is still a working callback.
struct TapRecovery {
    enum Action { case none, rebuild, plainMic, warn }
    static let timeout = 1.5
    private var waitingSince: Double?
    private var attempts = 0
    private var output: UInt32?
    private(set) var plainMic = false

    init(output: UInt32? = nil) { self.output = output }

    /// A different output gets a fresh retry budget. Return whether a mic
    /// switched to plain input should try voice processing again.
    mutating func changeOutput(to next: UInt32?) -> Bool {
        guard next != output else { return false }
        let restore = plainMic
        self = TapRecovery(output: next)
        return restore
    }

    mutating func check(now: Double, buffers: Int, paused: Bool, active: Bool, echo: Bool) -> Action {
        guard !paused, active, buffers == 0 else {
            waitingSince = nil
            return .none
        }
        guard let since = waitingSince else {
            waitingSince = now
            return .none
        }
        guard now - since >= Self.timeout else { return .none }
        if attempts < 2 {
            attempts += 1
            waitingSince = nil
            return .rebuild
        }
        if echo && !plainMic {
            plainMic = true
            waitingSince = nil
            return .plainMic
        }
        return .warn
    }
}
