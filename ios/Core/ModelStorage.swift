import CryptoKit
import Foundation

/// No credentials, audio or user data go on these requests. Commit only a
/// complete, verified directory. A killed download loses at most one range.
struct ModelStorage: Sendable {
    let root: URL
    static let local = ModelStorage(root: URL.applicationSupportDirectory.appending(path: "LocalModels"))
    private var fm: FileManager { .default }
    static let chunk: Int64 = 4 * 1024 * 1024

    func directory(_ pack: ModelPack) -> URL { root.appending(path: pack.id) }
    func partial(_ pack: ModelPack) -> URL { root.appending(path: pack.id + ".partial") }

    private func bytes(_ path: URL) -> Int64 {
        (try? fm.attributesOfItem(atPath: path.path)[.size] as? NSNumber)?.int64Value ?? 0
    }
    private func manifest(_ files: [ModelFile]) -> Data {
        Data(files.map(\.object).joined(separator: "\n").utf8)
    }
    func ready(_ pack: ModelPack) -> Bool {
        let dir = directory(pack)
        guard let marker = try? Data(contentsOf: dir.appending(path: "complete")), marker == manifest(pack.files) else { return false }
        return pack.files.allSatisfy { bytes(dir.appending(path: $0.name)) == $0.bytes }
    }
    func received(_ pack: ModelPack) -> Int64 {
        pack.files.reduce(0) { $0 + min($1.bytes, bytes(partial(pack).appending(path: $1.name))) }
    }
    func remove(_ pack: ModelPack) throws {
        for dir in [directory(pack), partial(pack)] where fm.fileExists(atPath: dir.path) { try fm.removeItem(at: dir) }
    }

    static func session(cellular: Bool) -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.allowsCellularAccess = cellular
        config.httpCookieStorage = nil
        config.urlCredentialStorage = nil
        config.urlCache = nil
        config.timeoutIntervalForRequest = 45
        return URLSession(configuration: config)
    }
    func install(_ pack: ModelPack, cellular: Bool, progress: @Sendable (Int64) -> Void) async throws {
        let session = Self.session(cellular: cellular)
        defer { session.invalidateAndCancel() }
        try await install(pack, files: pack.files, fetch: { request in
            let (file, reply) = try await session.download(for: request)
            guard let http = reply as? HTTPURLResponse, http.url?.scheme == "https" else { throw URLError(.badServerResponse) }
            return (file, http)
        }, progress: progress)
    }
    typealias Fetch = @Sendable (URLRequest) async throws -> (URL, HTTPURLResponse)
    func install(_ pack: ModelPack, files: [ModelFile], fetch: Fetch, progress: @Sendable (Int64) -> Void) async throws {
        var parent = root
        try fm.createDirectory(at: parent, withIntermediateDirectories: true)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try parent.setResourceValues(values)
        let tmp = partial(pack)
        var done: Int64 = 0
        for file in files {
            try Task.checkCancellation()
            let path = tmp.appending(path: file.name)
            try fm.createDirectory(at: path.deletingLastPathComponent(), withIntermediateDirectories: true)
            for host in ["huggingface.co", "huggingface.co", "hf-mirror.com"] {
                do {
                    if bytes(path) > file.bytes { try fm.removeItem(at: path) }
                    try await transfer(file, to: path, from: host, fetch: fetch) { progress(done + $0) }
                    guard try valid(path, file) else {
                        try fm.removeItem(at: path)
                        throw URLError(.cannotDecodeContentData)
                    }
                    break
                } catch {
                    try Task.checkCancellation()
                    if host == "hf-mirror.com" || error is CancellationError || (error as? URLError)?.code == .cancelled { throw error }
                }
            }
            done += file.bytes
            progress(done)
        }
        try Task.checkCancellation()
        try manifest(files).write(to: tmp.appending(path: "complete"), options: .atomic)
        let dest = directory(pack)
        if fm.fileExists(atPath: dest.path) { try fm.removeItem(at: dest) }
        try fm.moveItem(at: tmp, to: dest)
    }

    private func transfer(_ file: ModelFile, to path: URL, from host: String, fetch: Fetch, progress: (Int64) -> Void) async throws {
        var start = bytes(path)
        while start < file.bytes {
            try Task.checkCancellation()
            let end = min(start + Self.chunk, file.bytes) - 1
            var request = URLRequest(url: URL(string: "https://" + host + "/" + file.source)!)
            request.setValue("bytes=\(start)-\(end)", forHTTPHeaderField: "Range")
            request.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
            let (part, http) = try await fetch(request)
            defer { try? fm.removeItem(at: part) }
            try Task.checkCancellation()
            if http.statusCode == 200, bytes(part) == file.bytes {
                // Some small Git objects and CDNs ignore Range. Never append a full response.
                if fm.fileExists(atPath: path.path) { try fm.removeItem(at: path) }
                try fm.moveItem(at: part, to: path)
                return
            }
            guard http.statusCode == 206, bytes(part) == end - start + 1,
                  http.value(forHTTPHeaderField: "Content-Range") == "bytes \(start)-\(end)/\(file.bytes)" else {
                throw URLError(.badServerResponse)
            }
            if start == 0 { try Data().write(to: path) }
            let output = try FileHandle(forWritingTo: path)
            defer { try? output.close() }
            guard try output.seekToEnd() == UInt64(start) else { throw CocoaError(.fileWriteUnknown) }
            try output.write(contentsOf: Data(contentsOf: part, options: .mappedIfSafe))
            start = end + 1
            progress(start)
        }
    }
    private func valid(_ path: URL, _ file: ModelFile) throws -> Bool {
        let input = try FileHandle(forReadingFrom: path)
        defer { try? input.close() }
        func digest<H: HashFunction>(_ hash: H, git: Bool = false) throws -> String {
            var h = hash
            if git { h.update(data: Data("blob \(file.bytes)\0".utf8)) }
            while let data = try input.read(upToCount: 1024 * 1024), !data.isEmpty {
                try Task.checkCancellation()
                h.update(data: data)
            }
            return h.finalize().map { String(format: "%02x", $0) }.joined()
        }
        return try file.object == (file.object.count == 64 ? digest(SHA256()) : digest(Insecure.SHA1(), git: true))
    }
}
