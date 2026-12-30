import CryptoKit
import Foundation

// Offline fixture for resumable ranges. Never actually send a request.
@main enum Downloads {
    // Optional local integration run. Copy only catalogued, verified public
    // model files, never metadata, user samples or voiceprints.
    static func stage(_ cache: URL, _ destination: URL) async throws {
        let storage = ModelStorage(root: destination)
        for pack in ModelPack.allCases {
            let sources: [String: URL] = Dictionary(uniqueKeysWithValues: pack.files.compactMap { file in
                let repository = String(file.source.split(separator: "/").prefix(2).joined(separator: "/"))
                let paths = ["models/" + repository, repository.replacingOccurrences(of: "/", with: "_")]
                return paths.map { cache.appending(path: $0).appending(path: file.name) }
                    .first(where: { FileManager.default.fileExists(atPath: $0.path) }).map { (file.source, $0) }
            })
            guard sources.count == pack.files.count else { continue }
            try await storage.install(pack, files: pack.files, fetch: { request in
                guard let url = request.url, let local = sources[String(url.path.dropFirst())] else { throw URLError(.badURL) }
                let tmp = destination.appending(path: UUID().uuidString)
                try FileManager.default.copyItem(at: local, to: tmp)
                return (tmp, HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil, headerFields: nil)!)
            }, progress: { _ in })
            precondition(storage.ready(pack))
            print("PASS verified public model", pack.id)
        }
    }

    static func main() async throws {
        if CommandLine.arguments.count == 3 {
            try await stage(URL(filePath: CommandLine.arguments[1]), URL(filePath: CommandLine.arguments[2]))
            return
        }
        let root = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let storage = ModelStorage(root: root)
        let test = ModelStorage.session(cellular: false)
        precondition(!test.configuration.allowsCellularAccess && test.configuration.urlCredentialStorage == nil)
        test.invalidateAndCancel()
        precondition(ModelPack.recognition.bytes == 945583332 && ModelPack.voice.bytes == 13339594 && ModelPack.separation.bytes == 33699183)
        let chunk = Int(ModelStorage.chunk)
        let data = Data(repeating: 17, count: chunk) + Data([33])
        let hash = SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
        let file = ModelFile(name: "weights/data", bytes: Int64(data.count), object: hash, source: "test")
        @Sendable func reply(_ request: URLRequest, _ start: Int, _ end: Int, _ bytes: Data) throws -> (URL, HTTPURLResponse) {
            let path = root.appending(path: UUID().uuidString)
            try bytes.write(to: path)
            let range = "bytes \(start)-\(end)/\(data.count)"
            return (path, HTTPURLResponse(url: request.url!, statusCode: 206, httpVersion: nil, headerFields: ["Content-Range": range])!)
        }
        do {
            try await storage.install(.recognition, files: [file], fetch: { request in
                if request.value(forHTTPHeaderField: "Range") != "bytes=0-\(chunk-1)" { throw CancellationError() }
                return try reply(request, 0, chunk-1, data.prefix(chunk))
            }, progress: { _ in })
            preconditionFailure("canceled download became usable")
        } catch is CancellationError {}
        precondition(!storage.ready(.recognition))
        try await storage.install(.recognition, files: [file], fetch: { request in
            precondition(request.value(forHTTPHeaderField: "Range") == "bytes=\(chunk)-\(chunk)")
            precondition(request.value(forHTTPHeaderField: "Authorization") == nil)
            if request.url?.host != "hf-mirror.com" { throw URLError(.timedOut) }
            return try reply(request, chunk, chunk, data.suffix(1))
        }, progress: { _ in })
        let result = try Data(contentsOf: storage.directory(.recognition).appending(path: file.name))
        precondition(result == data)
        try storage.remove(.recognition)
        for invalidRange in [false, true] {
            do {
                try await storage.install(.recognition, files: [file], fetch: { request in
                    if invalidRange { return try reply(request, 1, chunk-1, data.prefix(chunk)) }
                    let path = root.appending(path: UUID().uuidString)
                    try Data(repeating: 0, count: data.count).write(to: path)
                    return (path, HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!)
                }, progress: { _ in })
                preconditionFailure("bad data became usable")
            } catch is URLError {}
            precondition(!FileManager.default.fileExists(atPath: storage.directory(.recognition).path))
            try storage.remove(.recognition)
        }
        print("PASS download size, Wi-Fi, cancel, resume, mirror, checksum, bad range and removal")
    }
}
