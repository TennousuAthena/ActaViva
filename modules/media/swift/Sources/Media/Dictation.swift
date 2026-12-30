// System recognition is independent of MLX. It consumes only the PCM already
// captured by the recorder, or a prepared file. It never opens an input device.
import AVFoundation
import Foundation
import Speech

public func makeDictation() -> any Dictation { AppleDictation() }

private let inputFormat = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000,
                                        channels: 1, interleaved: true)!

private func audioBuffer(_ data: Data) throws -> AVAudioPCMBuffer {
    let count = AVAudioFrameCount(data.count / 2)
    guard count > 0, data.count % 2 == 0,
          let buffer = AVAudioPCMBuffer(pcmFormat: inputFormat, frameCapacity: count),
          let samples = buffer.int16ChannelData?[0] else { throw MediaError.unreadable }
    buffer.frameLength = count
    data.copyBytes(to: UnsafeMutableRawBufferPointer(start: samples, count: data.count))
    return buffer
}

private final class AppleDictation: Dictation {
    func status(locale: String, prepare: Bool) async throws -> String {
        let language = locale.isEmpty ? Locale.current : Locale(identifier: locale)
        if #available(macOS 26, iOS 26, *) {
            guard let module = await recognizer(language) else { return "unsupported" }
            // AssetInventory can report an installed dictation locale with no
            // usable engine (including Simulator). Do not shadow local ASR.
            if await present(module) { return await acceptsAudio(module) ? "ready" : "unsupported" }
            if prepare, let request = try await AssetInventory.assetInstallationRequest(supporting: [module]) {
                try await request.downloadAndInstall()
                if await present(module) { return await acceptsAudio(module) ? "ready" : "unsupported" }
            }
            switch await AssetInventory.status(forModules: [module]) {
            case .installed: return await acceptsAudio(module) ? "ready" : "unsupported"
            case .unsupported: return "unsupported"
            default: return "download"
            }
        }
        #if os(iOS)
        return "unsupported"
        #else
        guard let engine = SFSpeechRecognizer(locale: language), engine.supportsOnDeviceRecognition else { return "missing" }
        var auth = SFSpeechRecognizer.authorizationStatus()
        if auth == .notDetermined && prepare {
            auth = await withCheckedContinuation { c in SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0) } }
        }
        switch auth {
        case .authorized: return "ready"
        case .notDetermined: return "permission"
        default: return "denied"
        }
        #endif
    }

    func recognize(path: String, locale: String, progress: @escaping @Sendable (Double) throws -> Void) async throws -> [Phrase] {
        let language = locale.isEmpty ? Locale.current : Locale(identifier: locale)
        let file = try AVAudioFile(forReading: URL(fileURLWithPath: path))
        let duration = Double(file.length) / file.processingFormat.sampleRate
        guard duration > 0 else { throw MediaError.noAudio }
        if #available(macOS 26, iOS 26, *) {
            let module = try await installed(language)
            let analyzer = SpeechAnalyzer(modules: [module])
            return try await withTaskCancellationHandler {
                do {
                    try await analyzer.start(inputAudioFile: file, finishAfterFile: true)
                    var lines = [Phrase]()
                    try await collect(module) { phrase in
                        if phrase.final {
                            lines.append(phrase)
                            try progress(min(1, phrase.end / duration))
                        }
                    }
                    try Task.checkCancellation()
                    return lines
                } catch {
                    await analyzer.cancelAndFinishNow()
                    throw error
                }
            } onCancel: { Task { await analyzer.cancelAndFinishNow() } }
        }
        #if os(iOS)
        throw NativeError.unsupported
        #else
        // Older recognizers limit individual requests to about a minute.
        var lines = [Phrase]()
        while file.framePosition < file.length {
            try Task.checkCancellation()
            let offset = Double(file.framePosition) / 16000
            guard let buffer = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: 45 * 16000) else { throw MediaError.unreadable }
            try file.read(into: buffer)
            guard buffer.frameLength > 0 else { throw MediaError.unreadable }
            let session = try LegacySession(language, partial: false)
            defer { session.close() }
            session.request.append(buffer)
            session.request.endAudio()
            for try await phrase in session.results {
                lines.append(Phrase(start: offset + phrase.start, end: offset + phrase.end, text: phrase.text, final: true))
            }
            try progress(Double(file.framePosition) / Double(file.length))
        }
        return lines
        #endif
    }

    func listen(locale: String) async throws -> any DictationStream {
        let language = locale.isEmpty ? Locale.current : Locale(identifier: locale)
        if #available(macOS 26, iOS 26, *) { return try await AppleStream(installed(language)) }
        #if os(iOS)
        throw NativeError.unsupported
        #else
        return try LegacyStream(language)
        #endif
    }
}

// Prefer a model already on disk, including the on-device dictation model
// when the higher quality transcription asset has not been installed.
@available(macOS 26, iOS 26, *)
private func recognizer(_ locale: Locale) async -> (any SpeechModule)? {
    var preferred: SpeechTranscriber?
    if SpeechTranscriber.isAvailable, let lang = await SpeechTranscriber.supportedLocale(equivalentTo: locale) {
        let m = SpeechTranscriber(locale: lang, preset: .timeIndexedProgressiveTranscription)
        if await present(m), await acceptsAudio(m) { return m }
        preferred = m
    }
    if let lang = await DictationTranscriber.supportedLocale(equivalentTo: locale) {
        let m = DictationTranscriber(locale: lang, preset: .progressiveLongDictation)
        if preferred == nil { return m }
        if await present(m), await acceptsAudio(m) { return m }
    }
    return preferred
}

@available(macOS 26, iOS 26, *)
private func acceptsAudio(_ module: any SpeechModule) async -> Bool {
    #if os(iOS)
    return await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [module]) != nil
    #else
    return true
    #endif
}

// AssetInventory can return .supported for a preinstalled system language.
@available(macOS 26, iOS 26, *)
private func present(_ module: any SpeechModule) async -> Bool {
    if let m = module as? SpeechTranscriber, let locale = m.selectedLocales.first,
       await SpeechTranscriber.installedLocales.contains(locale) { return true }
    if let m = module as? DictationTranscriber, let locale = m.selectedLocales.first,
       await DictationTranscriber.installedLocales.contains(locale) { return true }
    return await AssetInventory.status(forModules: [module]) == .installed
}

@available(macOS 26, iOS 26, *)
private func installed(_ language: Locale) async throws -> any SpeechModule {
    guard let module = await recognizer(language),
          await present(module), await acceptsAudio(module) else { throw NativeError.unsupported }
    return module
}

@available(macOS 26, iOS 26, *)
private func collect(_ module: any SpeechModule, _ emit: (Phrase) throws -> Void) async throws {
    func accept(_ result: any SpeechModuleResult, _ text: AttributedString) throws {
        try Task.checkCancellation()
        let range = result.range
        try emit(Phrase(start: range.start.seconds, end: range.end.seconds,
                        text: String(text.characters).trimmingCharacters(in: .whitespacesAndNewlines), final: result.isFinal))
    }
    if let m = module as? SpeechTranscriber {
        for try await r in m.results { try accept(r, r.text) }
    } else if let m = module as? DictationTranscriber {
        for try await r in m.results { try accept(r, r.text) }
    }
}

private final class Captions: @unchecked Sendable {
    private let lock = NSLock()
    private var phrases = [Phrase]()
    private var failure: Error?
    func append(_ phrase: Phrase) {
        lock.withLock {
            if phrases.last?.final == false { phrases.removeLast() }
            phrases.append(phrase)
        }
    }
    func fail(_ error: Error) { lock.withLock { failure = error } }
    func read() throws -> [Phrase] {
        try lock.withLock {
            if let failure { throw failure }
            defer { phrases.removeAll() }
            return phrases
        }
    }
}

@available(macOS 26, iOS 26, *)
private final class AppleStream: DictationStream {
    private let analyzer: SpeechAnalyzer
    private let input: AsyncStream<AnalyzerInput>.Continuation
    private let reader: Task<Void, Never>
    private let captions = Captions()

    init(_ module: any SpeechModule) async throws {
        let pipe = AsyncStream<AnalyzerInput>.makeStream(bufferingPolicy: .bufferingOldest(80))
        input = pipe.continuation
        analyzer = SpeechAnalyzer(modules: [module])
        try await analyzer.prepareToAnalyze(in: inputFormat)
        try await analyzer.start(inputSequence: pipe.stream)
        reader = Task { [captions] in
            do { try await collect(module, captions.append) } catch { captions.fail(error) }
        }
    }
    func feed(pcm: Data) async throws -> [Phrase] {
        try Task.checkCancellation()
        guard case .enqueued = input.yield(AnalyzerInput(buffer: try audioBuffer(pcm))) else { throw MediaError.unreadable }
        return try captions.read()
    }
    #if os(iOS)
    func finish() async throws -> [Phrase] {
        input.finish()
        try await analyzer.finalizeAndFinishThroughEndOfInput()
        await reader.value
        return try captions.read()
    }
    #endif
    func close() {
        input.finish()
        reader.cancel()
        Task { [analyzer] in await analyzer.cancelAndFinishNow() }
    }
}

#if !os(iOS)
// macOS 14 and 15. Never allow Speech to choose a server, even when the
// requested language is supported only by online dictation.
private final class LegacySession {
    let request = SFSpeechAudioBufferRecognitionRequest()
    let results: AsyncThrowingStream<Phrase, Error>
    private let engine: SFSpeechRecognizer
    private let task: SFSpeechRecognitionTask
    init(_ language: Locale, partial: Bool) throws {
        guard SFSpeechRecognizer.authorizationStatus() == .authorized,
              let engine = SFSpeechRecognizer(locale: language), engine.supportsOnDeviceRecognition else { throw NativeError.unsupported }
        self.engine = engine
        request.requiresOnDeviceRecognition = true
        request.shouldReportPartialResults = partial
        request.addsPunctuation = true
        let stream = AsyncThrowingStream<Phrase, Error>.makeStream()
        results = stream.stream
        let out = stream.continuation
        task = engine.recognitionTask(with: request) { result, error in
            if let result {
                let t = result.bestTranscription
                if let first = t.segments.first, let last = t.segments.last {
                    out.yield(Phrase(start: first.timestamp, end: last.timestamp + last.duration,
                                     text: t.formattedString, final: result.isFinal))
                }
                if result.isFinal { out.finish(); return }
            }
            if let e = error as NSError? {
                if e.domain == "kAFAssistantErrorDomain" && e.code == 1110 { out.finish() }
                else { out.finish(throwing: e) }
            }
        }
    }
    func close() { task.cancel() }
}

private final class LegacyStream: DictationStream {
    private let language: Locale
    private let captions = Captions()
    private var session: LegacySession
    private var frames = 0
    private var reader: Task<Void, Never>?
    init(_ language: Locale) throws {
        self.language = language
        session = try LegacySession(language, partial: true)
        read()
    }
    private func read() {
        reader = Task { [session, captions] in
            do { for try await phrase in session.results { captions.append(phrase) } }
            catch { if !Task.isCancelled { captions.fail(error) } }
        }
    }
    func feed(pcm: Data) async throws -> [Phrase] {
        let buffer = try audioBuffer(pcm)
        session.request.append(buffer)
        frames += Int(buffer.frameLength)
        if frames >= 45 * 16000 {
            session.request.endAudio()
            await reader?.value
            try Task.checkCancellation()
            session = try LegacySession(language, partial: true)
            frames = 0
            read()
        }
        return try captions.read()
    }
    func close() { reader?.cancel(); session.close() }
}
#endif
