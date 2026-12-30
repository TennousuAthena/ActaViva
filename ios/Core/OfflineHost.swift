import AVFoundation
import Foundation
import os
#if canImport(ActaVivaSpeech)
import ActaVivaSpeech
#endif

struct LocalRoute: Sendable, Equatable {
    enum Source: Sendable { case tiny, system, recognition }
    let source: Source
    let locale, language: String
    var usesSystemLanguage: Bool { source == .system && Self.automatic(language) }

    static func automatic(_ language: String) -> Bool { language.isEmpty || language == "auto" }

    static func choose(locale: String, language: String, system: Bool, downloaded: Bool,
                       tinySelected: Bool = false, tinyReady: Bool = false) -> Self? {
        if tinySelected {
            if tinyReady {
                return .init(source: .tiny, locale: locale, language: language)
            }
            if system {
                let automatic = Self.automatic(language)
                return .init(source: .system, locale: automatic ? "" : locale, language: language)
            }
            return nil
        }
        let automatic = Self.automatic(language)
        if system && (!automatic || !downloaded) {
            return .init(source: .system, locale: automatic ? "" : locale, language: language)
        }
        return downloaded ? .init(source: .recognition, locale: locale, language: language) : nil
    }
}

enum OfflineHost {
    static let storage = ModelStorage.local
    static func installed(_ locale: String) async -> Bool {
        guard #available(iOS 26, *) else { return false }
        return (try? await makeDictation().status(locale: locale, prepare: false)) == "ready"
    }
    private struct Request: Decodable {
        struct Arguments: Decodable {
            let feature, locale, language, path, engine: String?
            let speakers: Int?
        }
        let args: Arguments
    }
    struct Transcript: Encodable, Sendable {
        let segments: [Phrase]
        let model: String
        let seconds: Double
    }
    static let handle: Library.Host = { method, data, progress in
        let args = try JSONDecoder().decode(Request.self, from: data).args
        let locale = args.locale ?? ""
        do {
            try Task.checkCancellation()
            switch method {
            case "speech.ready":
                if args.feature == "transcribe" {
                    if storage.ready(.recognition) { return true }
                    return await installed(locale)
                }
                guard let feature = ModelPack(rawValue: args.feature ?? "") else { return false }
                return storage.ready(feature)
            case "system.status": return await installed(locale) ? "ready" : "missing"
            default: break
            }
            guard let path = args.path else { throw NativeError.unsupported }
            let url = URL(filePath: path)
            switch method {
            case "system.recognize":
                return try await makeDictation().recognize(path: path, locale: locale) { fraction in
                    try Task.checkCancellation()
                    progress(fraction)
                }
            case "speech.transcribe":
                return try await transcribe(url: url, language: args.language ?? "", progress: progress)
            #if canImport(ActaVivaSpeech)
            case "speech.embed" where args.engine == "coreml" && storage.ready(.voice):
                return try await LocalEngine.shared.embed(directory: storage.directory(.voice), samples: samples(url))
            case "speech.diarize" where storage.ready(.separation):
                return try await LocalEngine.shared.diarize(directory: storage.directory(.separation), samples: samples(url),
                                                            speakers: args.speakers ?? 0, progress: progress)
            #endif
            default: throw NativeError.unsupported
            }
        } catch {
            try Task.checkCancellation()
            throw Library.Failure(message: "model")
        }
    }

    static func unload() async {
        #if canImport(ActaVivaSpeech)
        await LocalEngine.shared.unload()
        #endif
    }

    static func recognize(_ audio: [Float], language: String) async throws -> String {
        #if canImport(ActaVivaSpeech)
        guard storage.ready(.recognition) else { throw NativeError.unsupported }
        let hint = LocalRoute.automatic(language) ? nil : language
        return try await LocalEngine.shared.recognize(directory: storage.directory(.recognition), samples: audio, language: hint)
        #else
        throw NativeError.unsupported
        #endif
    }

    static func file(_ url: URL) throws -> AVAudioFile {
        let file = try AVAudioFile(forReading: url, commonFormat: .pcmFormatFloat32, interleaved: false)
        guard file.processingFormat.channelCount == 1, file.processingFormat.sampleRate == 16000, file.length > 0 else { throw MediaError.unreadable }
        return file
    }
    static func read(_ file: AVAudioFile, limit: Int) throws -> [Float] {
        let count = min(Int(file.length - file.framePosition), limit)
        guard count > 0, let buffer = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: AVAudioFrameCount(count)) else {
            throw MediaError.unreadable
        }
        try file.read(into: buffer)
        guard buffer.frameLength > 0, let samples = buffer.floatChannelData?[0] else { throw MediaError.unreadable }
        return Array(UnsafeBufferPointer(start: samples, count: Int(buffer.frameLength)))
    }
    // Community-1 needs a single timeline to cluster speakers. Skip this
    // optional stage under memory pressure instead of keeping a partial map.
    private static func samples(_ url: URL) throws -> [Float] {
        let input = try file(url)
        var available = UInt64(os_proc_available_memory())
        #if targetEnvironment(simulator)
        // Simulator processes do not have an iOS jetsam limit. Keep a
        // conservative ceiling for test clips if the system reports zero.
        if available == 0 { available = 768 * 1024 * 1024 }
        #endif
        guard input.length <= 16000 * 60 * 60 * 6, UInt64(input.length) * 12 + 160_000_000 < available else {
            throw NativeError.unsupported
        }
        return try read(input, limit: Int(input.length))
    }
    typealias Decode = @Sendable ([Float], String) async throws -> String
    static func transcribe(url: URL, language: String, progress: @Sendable (Double) -> Void,
                           decode: Decode = recognize) async throws -> Transcript {
        let input = try file(url)
        var phrases: [Phrase] = []
        while input.framePosition < input.length {
            try Task.checkCancellation()
            let start = input.framePosition
            var audio = try read(input, limit: 16000 * 12)
            if input.framePosition < input.length {
                let cut = pause(in: audio)
                input.framePosition = start + Int64(cut)
                audio.removeLast(audio.count - cut)
            }
            if audio.contains(where: { abs($0) > 0.0005 }) {
                let text = try await decode(audio, language).trimmingCharacters(in: .whitespacesAndNewlines)
                if !text.isEmpty {
                    phrases.append(Phrase(start: Double(start) / 16000, end: Double(input.framePosition) / 16000, text: text, final: true))
                }
            }
            progress(Double(input.framePosition) / Double(input.length))
        }
        try Task.checkCancellation()
        return Transcript(segments: phrases, model: "Qwen3-ASR 0.6B Core ML", seconds: Double(input.length) / 16000)
    }

    // Cut near the quietest 100 ms in the last third of a bounded window.
    // Both the saved file and the live reader consume each frame only once.
    static func pause(in samples: [Float]) -> Int {
        var best = samples.count, lowest: Float = .infinity
        for end in stride(from: samples.count, through: max(1600, samples.count * 2 / 3), by: -800) {
            let energy = samples[(end - 1600)..<end].reduce(Float(0)) { $0 + abs($1) }
            if energy < lowest { lowest = energy; best = end - 800 }
        }
        return best
    }
}
