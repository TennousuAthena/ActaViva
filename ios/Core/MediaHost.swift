import Foundation

// Compile the desktop Media.swift directly, without its MyGo transport.
public protocol Media: Sendable {
    func probe(path: String) async throws -> Info
    func wav(src: String, dst: String, rate: Int, from: Double, seconds: Double) async throws
    func m4A(srcs: [String], dst: String, kbps: Int) async throws
}

public struct Info: Encodable, Sendable {
    let audio: Bool
    let seconds, created: Double
    // The desktop decoder presents enabled tracks as one mixed input.
    let tracks: Int

    init(audio: Bool, seconds: Double, created: Double) {
        self.audio = audio
        self.seconds = seconds
        self.created = created
        tracks = audio ? 1 : 0
    }
}

enum MediaError: String, Error {
    case unreadable, noAudio = "no_audio", write
}

enum MediaHost {
    private struct Request<Args: Decodable>: Decodable { let args: Args }
    private struct Probe: Decodable { let path: String }
    private struct Wave: Decodable { let source, target: String; let rate: Int; let from, seconds: Double }
    private struct AAC: Decodable { let sources: [String]; let target: String; let kbps: Int }
    private struct Save: Decodable { let secrets: [String: String] }

    private static func args<T: Decodable>(_ type: T.Type, _ data: Data) throws -> T {
        try JSONDecoder().decode(Request<T>.self, from: data).args
    }

    static let handle: Library.Host = { name, data, _ in
        let media = try makeMedia()
        do {
            try Task.checkCancellation()
            switch name {
            case "media.probe": return try await media.probe(path: args(Probe.self, data).path)
            case "media.wav":
                let a = try args(Wave.self, data)
                try await media.wav(src: a.source, dst: a.target, rate: a.rate, from: a.from, seconds: a.seconds)
            case "media.m4a":
                let a = try args(AAC.self, data)
                try await media.m4A(srcs: a.sources, dst: a.target, kbps: a.kbps)
            case "secrets.save": try Keychain.save(args(Save.self, data).secrets)
            default: throw Library.Failure(message: "unsupported")
            }
            return true
        } catch let error as MediaError {
            try Task.checkCancellation()
            throw Library.Failure(message: error.rawValue)
        }
    }
}
