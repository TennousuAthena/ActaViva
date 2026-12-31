import Darwin
import Foundation
import XCTest
@testable import Speech

// Minimal loopback HTTP/1.1 test server so URLSession exercises real TCP,
// redirects, Range requests, streaming stalls, header inspection, and
// cancellation without any external network dependency.
private final class LocalHTTPServer: @unchecked Sendable {
    struct Request: Sendable {
        let method: String
        let path: String
        let headers: [String: String]
    }

    enum Action: Sendable {
        case response(status: Int, headers: [String: String] = [:], body: Data = Data())
        case redirect(to: String)
        case trickle(status: Int, headers: [String: String] = [:], chunk: Data, count: Int, intervalMs: UInt32)
        case hangAfterHeaders(status: Int, headers: [String: String] = [:])
        case hangBeforeHeaders
    }

    private let fd: Int32
    let port: UInt16
    var baseURL: String { "http://127.0.0.1:\(port)" }

    private let lock = NSLock()
    private var stopped = false
    private var _requests: [Request] = []
    private let handler: @Sendable (Request) -> Action

    var requests: [Request] { lock.withLock { _requests } }

    init(handler: @escaping @Sendable (Request) -> Action) throws {
        self.handler = handler
        let sock = socket(AF_INET, SOCK_STREAM, 0)
        guard sock >= 0 else { throw NSError(domain: "LocalHTTPServer", code: Int(errno)) }
        var yes: Int32 = 1
        setsockopt(sock, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout<Int32>.size))

        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        addr.sin_port = 0

        let bindResult = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(sock, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard bindResult == 0 else {
            Darwin.close(sock)
            throw NSError(domain: "LocalHTTPServer", code: Int(errno))
        }
        guard listen(sock, 32) == 0 else {
            Darwin.close(sock)
            throw NSError(domain: "LocalHTTPServer", code: Int(errno))
        }
        var bound = sockaddr_in()
        var len = socklen_t(MemoryLayout<sockaddr_in>.size)
        withUnsafeMutablePointer(to: &bound) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                _ = getsockname(sock, $0, &len)
            }
        }
        self.fd = sock
        self.port = UInt16(bigEndian: bound.sin_port)

        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            self?.acceptLoop()
        }
    }

    func stop() {
        let already: Bool = lock.withLock {
            let was = stopped
            stopped = true
            return was
        }
        if !already {
            shutdown(fd, SHUT_RDWR)
            Darwin.close(fd)
        }
    }

    deinit { stop() }

    private func isStopped() -> Bool { lock.withLock { stopped } }

    private func acceptLoop() {
        while !isStopped() {
            var clientAddr = sockaddr_in()
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            let client = withUnsafeMutablePointer(to: &clientAddr) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    accept(fd, $0, &len)
                }
            }
            if client < 0 {
                if isStopped() { return }
                continue
            }
            var noSigPipe: Int32 = 1
            setsockopt(client, SOL_SOCKET, SO_NOSIGPIPE, &noSigPipe, socklen_t(MemoryLayout<Int32>.size))
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                self?.serve(client)
            }
        }
    }

    private func serve(_ client: Int32) {
        defer { Darwin.close(client) }
        var buf = [UInt8](repeating: 0, count: 16384)
        var raw = Data()
        while raw.range(of: Data("\r\n\r\n".utf8)) == nil {
            let n = recv(client, &buf, buf.count, 0)
            if n <= 0 { return }
            raw.append(buf, count: n)
            if raw.count > 65536 { return }
        }
        guard let text = String(data: raw, encoding: .utf8) else { return }
        let lines = text.components(separatedBy: "\r\n")
        guard let first = lines.first else { return }
        let parts = first.split(separator: " ")
        guard parts.count >= 2 else { return }
        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            if line.isEmpty { break }
            if let colon = line.firstIndex(of: ":") {
                let k = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
                let v = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
                headers[k] = v
            }
        }
        let req = Request(method: String(parts[0]), path: String(parts[1]), headers: headers)
        lock.withLock { _requests.append(req) }

        switch handler(req) {
        case .response(let status, let hdrs, let body):
            writeHead(client, status: status, headers: hdrs, contentLength: body.count)
            writeAll(client, body)
        case .redirect(let location):
            writeHead(client, status: 302, headers: ["Location": location], contentLength: 0)
        case .trickle(let status, let hdrs, let chunk, let count, let intervalMs):
            writeHead(client, status: status, headers: hdrs, contentLength: chunk.count * count)
            for _ in 0..<count {
                if isStopped() { return }
                if !writeAll(client, chunk) { return }
                usleep(intervalMs * 1000)
            }
        case .hangAfterHeaders(let status, let hdrs):
            writeHead(client, status: status, headers: hdrs, contentLength: 1_048_576)
            for _ in 0..<200 {
                if isStopped() { return }
                usleep(50_000)
            }
        case .hangBeforeHeaders:
            for _ in 0..<200 {
                if isStopped() { return }
                usleep(50_000)
            }
        }
    }

    private func writeHead(_ fd: Int32, status: Int, headers: [String: String], contentLength: Int) {
        let reason: String
        switch status {
        case 200: reason = "OK"
        case 206: reason = "Partial Content"
        case 302: reason = "Found"
        case 404: reason = "Not Found"
        case 503: reason = "Service Unavailable"
        default: reason = "Status"
        }
        var out = "HTTP/1.1 \(status) \(reason)\r\n"
        out += "Connection: close\r\n"
        if headers["Content-Length"] == nil {
            out += "Content-Length: \(contentLength)\r\n"
        }
        for (k, v) in headers {
            out += "\(k): \(v)\r\n"
        }
        out += "\r\n"
        _ = writeAll(fd, Data(out.utf8))
    }

    @discardableResult
    private func writeAll(_ fd: Int32, _ data: Data) -> Bool {
        data.withUnsafeBytes { ptr in
            guard let base = ptr.baseAddress else { return true }
            var sent = 0
            while sent < data.count {
                let n = send(fd, base.advanced(by: sent), data.count - sent, 0)
                if n <= 0 { return false }
                sent += n
            }
            return true
        }
    }
}

final class HubProbeTests: XCTestCase {
    func testCatalogModelsDeclareVerifiedLFSWeightProbes() {
        for model in Catalog.all {
            XCTAssertFalse(model.probe.isEmpty, "\(model.id) missing probe weight file")
            XCTAssertNotEqual(model.probe, "config.json", "\(model.id) must not probe config.json")
            XCTAssertTrue(
                model.probe.hasSuffix(".safetensors") || model.probe.hasSuffix("weights/weight.bin"),
                "\(model.id) probe \(model.probe) should target an LFS weight file"
            )
        }
    }

    func testAutoProbeFollowsRedirectAndPicksOriginWhenWeightSliceArrivesInTime() async throws {
        let payload = Data(repeating: 0x42, count: 262_144)
        let cdn = try LocalHTTPServer { req in
            XCTAssertNil(req.headers["authorization"], "probe redirect must never carry Authorization")
            XCTAssertEqual(req.headers["range"], "bytes=0-262143")
            return .response(
                status: 206,
                headers: ["Content-Range": "bytes 0-262143/27430000"],
                body: payload
            )
        }
        defer { cdn.stop() }

        let origin = try LocalHTTPServer { req in
            XCTAssertNil(req.headers["authorization"], "probe must never carry Authorization")
            if req.path.hasSuffix("/embedding.mlmodelc/weights/weight.bin") {
                return .redirect(to: "\(cdn.baseURL)/lfs/weight.bin")
            }
            return .response(status: 404)
        }
        defer { origin.stop() }

        let policy = HubPolicy(
            probeBytes: 262_144,
            probeTimeout: 2.0,
            stallTimeout: 1.0,
            origin: origin.baseURL,
            mirror: "http://127.0.0.1:9"
        )
        let chosen = try await Downloads.selectSources(hub: .hubAuto, model: Catalog.community1, policy: policy)
        XCTAssertEqual(chosen, [origin.baseURL, "http://127.0.0.1:9"])
        XCTAssertEqual(origin.requests.count, 1)
        XCTAssertEqual(cdn.requests.count, 1)
    }

    func testAutoProbeFallsBackToMirrorWhenConfigFastButRedirectedCDNStalls() async throws {
        // Reproduces the exact direct-China failure: hub replies fast to config.json
        // and redirects the weight file to a CDN that trickles at ~270 B/s or hangs.
        let stalledCDN = try LocalHTTPServer { _ in
            .trickle(
                status: 206,
                headers: ["Content-Range": "bytes 0-65535/27430000"],
                chunk: Data(repeating: 0x01, count: 270),
                count: 50,
                intervalMs: 1000
            )
        }
        defer { stalledCDN.stop() }

        let origin = try LocalHTTPServer { req in
            if req.path.hasSuffix("/config.json") {
                return .response(status: 200, body: Data("{}".utf8))
            }
            if req.path.hasSuffix("/embedding.mlmodelc/weights/weight.bin") {
                return .redirect(to: "\(stalledCDN.baseURL)/cdn/weight.bin")
            }
            return .response(status: 404)
        }
        defer { origin.stop() }

        let mirror = "http://127.0.0.1:19999"
        let policy = HubPolicy(
            probeBytes: 65_536,
            probeTimeout: 0.7,
            stallTimeout: 1.0,
            origin: origin.baseURL,
            mirror: mirror
        )
        let started = Date()
        let chosen = try await Downloads.selectSources(hub: .hubAuto, model: Catalog.community1, policy: policy)
        let elapsed = Date().timeIntervalSince(started)

        XCTAssertEqual(chosen, [mirror, origin.baseURL])
        XCTAssertLessThan(elapsed, 2.0, "probe should time out promptly around probeTimeout")
        XCTAssertEqual(stalledCDN.requests.count, 1, "probe must actually touch redirected LFS CDN")
    }

    func testAutoProbeStopsEarlyOn200OKWithoutBufferingLargeFile() async throws {
        // Server ignores Range and streams 10 MB slowly after the first 64 KiB;
        // probe must succeed immediately once 64 KiB arrives and close the connection.
        let server = try LocalHTTPServer { _ in
            .trickle(
                status: 200,
                chunk: Data(repeating: 0x7A, count: 65_536),
                count: 160,
                intervalMs: 500
            )
        }
        defer { server.stop() }

        let policy = HubPolicy(probeBytes: 65_536, probeTimeout: 2.0, origin: server.baseURL, mirror: "http://127.0.0.1:9")
        let started = Date()
        let ok = try await Downloads.answers(server.baseURL, Catalog.silero, policy: policy)
        let elapsed = Date().timeIntervalSince(started)

        XCTAssertTrue(ok)
        XCTAssertLessThan(elapsed, 1.5, "probe must close right after receiving probeBytes")
    }

    func testAutoProbeFallsBackToTreeLFSForCustomShardedRepo() async throws {
        let shardData = Data(repeating: 0x55, count: 65_536)
        let server = try LocalHTTPServer { req in
            if req.path.hasSuffix("/resolve/main/model.safetensors") {
                return .response(status: 404)
            }
            if req.path.contains("/api/models/custom/Sharded/tree/main") {
                let tree = """
                [{"type":"file","path":"config.json","size":400},
                 {"type":"file","path":"model-00001-of-00002.safetensors","size":50000000,"lfs":{"oid":"abc","size":50000000}}]
                """
                return .response(status: 200, headers: ["Content-Type": "application/json"], body: Data(tree.utf8))
            }
            if req.path.hasSuffix("/resolve/main/model-00001-of-00002.safetensors") {
                return .response(status: 206, headers: ["Content-Range": "bytes 0-65535/50000000"], body: shardData)
            }
            return .response(status: 404)
        }
        defer { server.stop() }

        let custom = Catalog.known("custom/Sharded")
        let policy = HubPolicy(probeBytes: 65_536, probeTimeout: 2.0, origin: server.baseURL, mirror: "http://127.0.0.1:9")
        let ok = try await Downloads.answers(server.baseURL, custom, policy: policy)
        XCTAssertTrue(ok)
        XCTAssertTrue(server.requests.contains { $0.path.hasSuffix("model-00001-of-00002.safetensors") })
    }

    func testExplicitHubSkipsProbeAndNeverSwitches() async throws {
        let probeCalled = LockedBox(false)
        let policy = HubPolicy(origin: "https://custom-hf.example.test", mirror: "https://hf-mirror.com")

        let hf = try await Downloads.selectSources(hub: .hubHuggingFace, model: Catalog.community1, policy: policy) { _, _, _ in
            probeCalled.set(true)
            return false
        }
        XCTAssertEqual(hf, ["https://custom-hf.example.test"])
        XCTAssertFalse(probeCalled.get())

        let mirror = try await Downloads.selectSources(hub: .hubMirror, model: Catalog.community1, policy: policy) { _, _, _ in
            probeCalled.set(true)
            return true
        }
        XCTAssertEqual(mirror, ["https://hf-mirror.com"])
        XCTAssertFalse(probeCalled.get())
    }

    func testMidDownloadStallSwitchesOnceToHealthyFallbackPreservingProgress() async throws {
        let policy = HubPolicy(probeBytes: 65_536, probeTimeout: 0.5, stallTimeout: 0.25,
                               origin: "https://origin.test", mirror: "https://mirror.test")
        let visited = LockedBox<[String]>([])
        let seenRetryDelays = LockedBox<[String: [Int]?]>([:])
        let resumedFraction = LockedBox<Double>(0)

        let stop = StopBox()
        try await Downloads.fetchAcrossSources(
            model: Catalog.community1,
            sources: [policy.origin, policy.mirror],
            policy: policy,
            stop: stop,
            setHub: { _ in },
            probe: { hub, _, _ in hub == policy.mirror },
            download: { source, retryDelays, onProgress in
                visited.mutate { $0.append(source) }
                seenRetryDelays.mutate { $0[source] = retryDelays }
                if source == policy.origin {
                    // Simulate 35% downloaded, then stalling forever.
                    onProgress(0.35)
                    resumedFraction.set(0.35)
                    try await Task.sleep(nanoseconds: 10_000_000_000)
                } else {
                    // Fallback resumes from partial state and finishes cleanly even if slow.
                    let start = resumedFraction.get()
                    onProgress(start)
                    try await Task.sleep(nanoseconds: 350_000_000) // longer than stallTimeout -> must NOT switch back!
                    onProgress(1.0)
                }
            },
            onProgress: { _ in }
        )

        XCTAssertEqual(visited.get(), [policy.origin, policy.mirror])
        XCTAssertEqual(seenRetryDelays.get()[policy.origin] ?? nil, [2, 5])
        XCTAssertNil(seenRetryDelays.get()[policy.mirror] ?? nil, "final source keeps default resilient retry ladder")
    }

    func testBothSourcesSlowNeverPingPongsAndCompletes() async throws {
        let policy = HubPolicy(probeBytes: 65_536, probeTimeout: 0.2, stallTimeout: 0.2,
                               origin: "https://origin.test", mirror: "https://mirror.test")
        let visited = LockedBox<[String]>([])
        let probeCount = LockedBox(0)

        let stop = StopBox()
        try await Downloads.fetchAcrossSources(
            model: Catalog.community1,
            sources: [policy.mirror, policy.origin],
            policy: policy,
            stop: stop,
            setHub: { _ in },
            probe: { _, _, _ in
                probeCount.mutate { $0 += 1 }
                return false // fallback is also slow/unreachable
            },
            download: { source, _, onProgress in
                visited.mutate { $0.append(source) }
                onProgress(0.2)
                // Slower than stallTimeout, but still finishes if not aborted!
                try await Task.sleep(nanoseconds: 450_000_000)
                onProgress(1.0)
            },
            onProgress: { _ in }
        )

        XCTAssertEqual(visited.get(), [policy.mirror], "must not abandon working slow source when fallback also fails probe")
        XCTAssertEqual(probeCount.get(), 1, "must probe fallback at most once without ping-ponging")
    }

    func testCancelDuringProbeAndDownloadStopsImmediatelyWithoutFallback() async throws {
        // 1. Cancel during hung probe
        let hung = try LocalHTTPServer { _ in .hangBeforeHeaders }
        defer { hung.stop() }
        let probePolicy = HubPolicy(probeBytes: 65_536, probeTimeout: 8.0, origin: hung.baseURL, mirror: "http://127.0.0.1:9")
        let probeTask = Task {
            try await Downloads.selectSources(hub: .hubAuto, model: Catalog.community1, policy: probePolicy)
        }
        try await Task.sleep(nanoseconds: 120_000_000)
        let cancelStart = Date()
        probeTask.cancel()
        do {
            _ = try await probeTask.value
            XCTFail("expected CancellationError during probe")
        } catch is CancellationError {
            XCTAssertLessThan(Date().timeIntervalSince(cancelStart), 0.5)
        }

        // 2. Cancel during primary download must NOT fall over to secondary
        let visited = LockedBox<[String]>([])
        let dlPolicy = HubPolicy(probeTimeout: 0.5, stallTimeout: 0.2,
                                 origin: "https://origin.test", mirror: "https://mirror.test")
        let dlTask = Task {
            try await Downloads.fetchAcrossSources(
                model: Catalog.community1,
                sources: [dlPolicy.origin, dlPolicy.mirror],
                policy: dlPolicy,
                stop: StopBox(),
                setHub: { _ in },
                probe: { _, _, _ in true },
                download: { source, _, _ in
                    visited.mutate { $0.append(source) }
                    try await Task.sleep(nanoseconds: 10_000_000_000)
                },
                onProgress: { _ in }
            )
        }
        try await Task.sleep(nanoseconds: 80_000_000)
        let dlCancelStart = Date()
        dlTask.cancel()
        do {
            try await dlTask.value
            XCTFail("expected CancellationError during download")
        } catch is CancellationError {
            XCTAssertLessThan(Date().timeIntervalSince(dlCancelStart), 0.5)
            XCTAssertEqual(visited.get(), [dlPolicy.origin], "cancelled download must never try fallback source")
        }
    }

    func testTokenNeverLeaksToMirrorAndRestoresForOrigin() {
        let origEndpoint = getenv("HF_ENDPOINT").map { String(cString: $0) }
        let origHF = getenv("HF_TOKEN").map { String(cString: $0) }
        let origHub = getenv("HUGGING_FACE_HUB_TOKEN").map { String(cString: $0) }
        defer {
            if let v = origEndpoint { setenv("HF_ENDPOINT", v, 1) } else { unsetenv("HF_ENDPOINT") }
            if let v = origHF { setenv("HF_TOKEN", v, 1) } else { unsetenv("HF_TOKEN") }
            if let v = origHub { setenv("HUGGING_FACE_HUB_TOKEN", v, 1) } else { unsetenv("HUGGING_FACE_HUB_TOKEN") }
        }

        Downloads.applyHubEnv("https://hf-mirror.com", hfToken: "hf_dummy_secret", hubToken: "hf_dummy_hub")
        XCTAssertEqual(getenv("HF_ENDPOINT").map { String(cString: $0) }, "https://hf-mirror.com")
        XCTAssertNil(getenv("HF_TOKEN"), "mirror must never receive HF_TOKEN")
        XCTAssertNil(getenv("HUGGING_FACE_HUB_TOKEN"), "mirror must never receive HUGGING_FACE_HUB_TOKEN")

        Downloads.applyHubEnv("https://huggingface.co", hfToken: "hf_dummy_secret", hubToken: "hf_dummy_hub")
        XCTAssertEqual(getenv("HF_ENDPOINT").map { String(cString: $0) }, "https://huggingface.co")
        XCTAssertEqual(getenv("HF_TOKEN").map { String(cString: $0) }, "hf_dummy_secret")
        XCTAssertEqual(getenv("HUGGING_FACE_HUB_TOKEN").map { String(cString: $0) }, "hf_dummy_hub")

        // Custom endpoint preserves token; trailing-slash mirror still strips token.
        Downloads.applyHubEnv("https://hf-mirror.com/", hfToken: "hf_dummy_secret", hubToken: nil)
        XCTAssertNil(getenv("HF_TOKEN"))
        Downloads.applyHubEnv("https://custom.endpoint.local", hfToken: "hf_dummy_secret", hubToken: nil)
        XCTAssertEqual(getenv("HF_ENDPOINT").map { String(cString: $0) }, "https://custom.endpoint.local")
        XCTAssertEqual(getenv("HF_TOKEN").map { String(cString: $0) }, "hf_dummy_secret")
    }

    func testAutoProbeRejectsTruncatedWeightResponse() async throws {
        let server = try LocalHTTPServer { _ in
            // Claims 27 MB total, sends only 2 KiB and closes -> must NOT count as healthy.
            .response(
                status: 206,
                headers: ["Content-Range": "bytes 0-65535/27430000"],
                body: Data(repeating: 0x11, count: 2048)
            )
        }
        defer { server.stop() }
        let policy = HubPolicy(probeBytes: 65_536, probeTimeout: 1.5, origin: server.baseURL, mirror: "http://127.0.0.1:9")
        let ok = try await Downloads.answers(server.baseURL, Catalog.community1, policy: policy)
        XCTAssertFalse(ok)
    }

    func testPrimaryProgressDuringFallbackProbeKeepsPrimaryRunning() async throws {
        let policy = HubPolicy(probeBytes: 65_536, probeTimeout: 0.5, stallTimeout: 0.18,
                               origin: "https://origin.test", mirror: "https://mirror.test")
        let visited = LockedBox<[String]>([])
        try await Downloads.fetchAcrossSources(
            model: Catalog.community1,
            sources: [policy.origin, policy.mirror],
            policy: policy,
            stop: StopBox(),
            setHub: { _ in },
            probe: { _, _, _ in
                // Probe takes 250 ms; during this window primary wakes up and finishes.
                try await Task.sleep(nanoseconds: 250_000_000)
                return true
            },
            download: { source, _, onProgress in
                visited.mutate { $0.append(source) }
                onProgress(0.3)
                try await Task.sleep(nanoseconds: 260_000_000)
                onProgress(0.7)
                try await Task.sleep(nanoseconds: 100_000_000)
                onProgress(1.0)
            },
            onProgress: { _ in }
        )
        XCTAssertEqual(visited.get(), [policy.origin], "primary resumed during fallback probe and must not be aborted")
    }

    func testSingleExplicitSourceNeverAbortsOnSlowTransfer() async throws {
        let policy = HubPolicy(probeTimeout: 0.2, stallTimeout: 0.15,
                               origin: "https://origin.test", mirror: "https://mirror.test")
        let probeCalled = LockedBox(false)
        let seenRetryDelays = LockedBox<[Int]?>([123])
        try await Downloads.fetchAcrossSources(
            model: Catalog.community1,
            sources: [policy.origin],
            policy: policy,
            stop: StopBox(),
            setHub: { _ in },
            probe: { _, _, _ in
                probeCalled.set(true)
                return true
            },
            download: { _, retryDelays, onProgress in
                seenRetryDelays.set(retryDelays)
                try await Task.sleep(nanoseconds: 350_000_000) // > stallTimeout
                onProgress(1.0)
            },
            onProgress: { _ in }
        )
        XCTAssertFalse(probeCalled.get())
        XCTAssertNil(seenRetryDelays.get(), "explicit source must keep default retry ladder")
    }
}

private final class LockedBox<T>: @unchecked Sendable {
    private let lock = NSLock()
    private var value: T
    init(_ value: T) { self.value = value }
    func get() -> T { lock.withLock { value } }
    func set(_ newValue: T) { lock.withLock { value = newValue } }
    func mutate(_ body: (inout T) -> Void) { lock.withLock { body(&value) } }
}
