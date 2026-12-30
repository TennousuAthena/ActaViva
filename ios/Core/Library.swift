import ActaVivaCore
import Foundation

/// The recording library (Go, cmd/mobile) in the app's process. Its state is
/// global, so there is one. Calls are answered in any order; changes run in the
/// order they were made. Cancelling the task stops the call.
final class Library: @unchecked Sendable {
    static let shared = Library()

    struct Failure: LocalizedError, Sendable {
        let message: String
        var errorDescription: String? { message }
    }

    /// Something shown that changed: a recording, or the library's folders.
    struct Change: Decodable, Sendable {
        let name: String
        let id: String
        var stage: String?
        var value: Double?
    }

    struct Options: Encodable, Sendable {
        var home: String
        var temp: String
        var locale: String
        var zone = TimeZone.current.identifier
        var utcOffset = TimeZone.current.secondsFromGMT() / 60
        var offers: [String] = []
        var secrets: [String: String] = [:]
    }

    /// What only the system can do for the library: sound files, speech
    /// models, the keychain. Throw a `Failure` with one of the codes in
    /// internal/mobile/host.go.
    typealias Host = @Sendable (_ name: String, _ args: Data, _ progress: @escaping @Sendable (Double) -> Void) async throws -> any Encodable & Sendable

    private struct Call {
        let reply: CheckedContinuation<Data, any Error>
        let progress: (@Sendable (Double) -> Void)?
    }

    private let lock = NSLock()
    private var calls: [Int64: Call] = [:]
    private var asked: [Int64: Task<Void, Never>] = [:]
    private var lastID: Int64 = 0
    private var isOpen = false
    private var host: Host?
    private var changed: (@Sendable (Change) -> Void)?

    private init() {}

    /// Opens the library, off the main thread: an update may have to migrate it.
    func open(_ options: Options, host: Host? = nil, changed: @escaping @Sendable (Change) -> Void = { _ in }) async throws {
        let body = try JSONEncoder().encode(options)
        lock.withLock { self.host = host; self.changed = changed }
        try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, any Error>) in
            DispatchQueue.global(qos: .userInitiated).async {
                let error = Self.text(body) { ActaVivaOpen($0) { kind, id, data, size in
                    Library.shared.hear(kind, id, Data(bytes: data!, count: Int(size)))
                } }
                if let error {
                    defer { ActaVivaFree(error) }
                    done.resume(throwing: Failure(message: String(cString: error)))
                } else {
                    self.lock.withLock { self.isOpen = true }
                    done.resume()
                }
            }
        }
    }

    /// Stops what runs and closes the library. The queue goes on next time.
    func close() async {
        await withCheckedContinuation { (done: CheckedContinuation<Void, Never>) in
            DispatchQueue.global(qos: .userInitiated).async {
                ActaVivaClose()
                self.lock.withLock { self.isOpen = false }
                done.resume()
            }
        }
    }

    func call<T: Decodable>(_ method: String, _ args: some Encodable, as type: T.Type = T.self,
                            progress: (@Sendable (Double) -> Void)? = nil) async throws -> T {
        let body = try JSONEncoder().encode(args)
        let id = lock.withLock { lastID += 1; return lastID }
        let raw = try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (reply: CheckedContinuation<Data, any Error>) in
                let ready = lock.withLock {
                    if isOpen { calls[id] = Call(reply: reply, progress: progress) }
                    return isOpen
                }
                guard ready else { return reply.resume(throwing: CancellationError()) }
                Self.text(body) { args in Self.text(Data(method.utf8)) { ActaVivaCall(id, $0, args) } }
                if Task.isCancelled { ActaVivaCancel(id) }
            }
        } onCancel: {
            ActaVivaCancel(id)
        }
        let answer = try JSONDecoder().decode(Answer<T>.self, from: raw)
        if let message = answer.error {
            try Task.checkCancellation()
            throw Failure(message: message)
        }
        guard let data = answer.data else { throw Failure(message: "No data") }
        return data
    }

    private struct Answer<T: Decodable>: Decodable {
        let data: T?
        let error: String?
    }

    /// The kinds of internal/mobile/session.go.
    private func hear(_ kind: Int32, _ id: Int64, _ data: Data) {
        switch kind {
        case 1:
            lock.withLock { calls.removeValue(forKey: id) }?.reply.resume(returning: data)
        case 2:
            if let done = try? JSONDecoder().decode(Double.self, from: data) {
                lock.withLock { calls[id]?.progress }?(done)
            }
        case 3:
            if let change = try? JSONDecoder().decode(Change.self, from: data) { lock.withLock { changed }?(change) }
        case 4:
            ask(id, data)
        case 5:
            lock.withLock { asked[id] }?.cancel()
        default:
            break
        }
    }

    private func ask(_ id: Int64, _ data: Data) {
        lock.withLock {
            let host = self.host
            asked[id] = Task {
                var reply = Data(#"{"error":"unsupported"}"#.utf8)
                do {
                    struct Name: Decodable { let name: String }
                    if let host {
                        let name = try JSONDecoder().decode(Name.self, from: data).name
                        reply = try Self.reply(await host(name, data) { ActaVivaAdvance(id, $0) })
                    }
                } catch is CancellationError {
                    reply = Data(#"{"error":"cancelled"}"#.utf8)
                } catch {
                    reply = (try? JSONEncoder().encode(["error": error.localizedDescription])) ?? reply
                }
                Self.text(reply) { ActaVivaAnswer(id, $0) }
                _ = self.lock.withLock { self.asked.removeValue(forKey: id) }
            }
        }
    }

    private static func reply(_ data: some Encodable) throws -> Data { try JSONEncoder().encode(["data": data]) }

    /// The bytes as a C string. The library copies it before it returns.
    private static func text<R>(_ data: Data, _ body: (UnsafeMutablePointer<CChar>) -> R) -> R {
        var bytes = data.map { CChar(bitPattern: $0) }
        bytes.append(0)
        return bytes.withUnsafeMutableBufferPointer { body($0.baseAddress!) }
    }
}
