import Foundation

// Run the actual desktop module on the same synthetic input as the phone.
@main struct Desktop {
    static func main() async throws {
        let folder = URL(filePath: CommandLine.arguments[1])
        let src = folder.appending(path: "tone.wav").path
        let wave = folder.appending(path: "desktop.wav").path
        let aac = folder.appending(path: "desktop.m4a").path
        let media = try makeMedia()
        let source = try await media.probe(path: src)
        try await media.wav(src: src, dst: wave, rate: 16000, from: 0.25, seconds: 1.5)
        try await media.m4A(srcs: [src], dst: aac, kbps: 64)
        let result = try await media.probe(path: aac)
        precondition(source.audio && result.audio)
        try JSONEncoder().encode([source.seconds, source.created, result.seconds]).write(to: folder.appending(path: "desktop.json"))
    }
}
