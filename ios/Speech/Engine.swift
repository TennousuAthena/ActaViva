// Only Core ML inference, including the encoder, mel and prefill path. The
// same package also contains the desktop MLX engine, which needs a GPU.
import Foundation
@_implementationOnly import Qwen3ASR
@_implementationOnly import SpeechVAD
@_implementationOnly import AudioCommon

public struct Diarization: Encodable, Sendable {
    struct Turn: Encodable, Sendable {
        let start, end, duration: Double
        let speaker: Int
    }
    let segments: [Turn]
    let num_speakers: Int
    let speaker_embeddings: [[Float]]?
}

public actor LocalEngine {
    public static let shared = LocalEngine()
    private var loading: Task<CoreMLASRModel, Error>?
    private var expiry: Task<Void, Never>?
    private var revision = 0
    private var foregroundGPU = false
    private var voice: WeSpeakerModel?

    public func unload() {
        expiry?.cancel()
        loading?.cancel()
        loading = nil
        voice = nil
        foregroundGPU = false
        revision += 1
    }

    public func recognize(directory: URL, samples: [Float], language: String?, compareGPU: Bool = false) async throws -> String {
        guard !samples.isEmpty, samples.count <= 30 * 16000 else { throw CocoaError(.fileReadCorruptFile) }
        try Task.checkCancellation()
        if foregroundGPU != compareGPU { unload(); foregroundGPU = compareGPU }
        expiry?.cancel()
        let version = revision
        let job = loading ?? Task {
            try await CoreMLASRModel.fromPretrained(encoderComputeUnits: compareGPU ? .cpuAndGPU : .cpuAndNeuralEngine,
                                                     decoderComputeUnits: compareGPU ? .cpuAndGPU : .cpuAndNeuralEngine,
                                                     cacheDir: directory, offlineMode: true)
        }
        loading = job
        defer {
            if version == revision {
                expiry?.cancel()
                expiry = Task {
                    do { try await Task.sleep(for: .seconds(30)) } catch { return }
                    if !Task.isCancelled { unload() }
                }
            }
        }
        let model: CoreMLASRModel
        do { model = try await job.value }
        catch { if version == revision { loading = nil }; throw error }
        guard version == revision else { throw CancellationError() }
        try Task.checkCancellation()
        return try model.transcribeWithoutMLX(audio: samples, language: language, maxTokens: min(448, 40 + samples.count / 1000))
    }

    public func embed(directory: URL, samples: [Float]) async throws -> [Double] {
        let version = revision
        if voice == nil {
            let model = try await WeSpeakerModel.fromPretrained(engine: .coreml, cacheDir: directory, offlineMode: true)
            guard version == revision else { throw CancellationError() }
            voice = model
        }
        try Task.checkCancellation()
        let values = voice?.embed(audio: samples, sampleRate: 16000) ?? []
        guard values.count == 256, values.allSatisfy(\.isFinite), values.contains(where: { $0 != 0 }) else {
            throw CocoaError(.fileReadCorruptFile)
        }
        return values.map(Double.init)
    }

    public func diarize(directory: URL, samples: [Float], speakers: Int,
                        progress: @escaping @Sendable (Double) -> Void) throws -> Diarization {
        try Task.checkCancellation()
        let model = try LocalCommunity1DiarizationPipeline.fromLocal(directory: directory, computeUnits: .cpuAndNeuralEngine)
        let bounds = LocalCommunity1SpeakerBounds(exact: speakers > 0 ? speakers : nil, minimum: 1, maximum: nil)
        let result = try model.diarize(audio: samples, sampleRate: 16000, speakerBounds: bounds) { fraction, _ in
            progress(Double(fraction))
            return !Task.isCancelled
        }
        try Task.checkCancellation()
        func rounded(_ x: Float) -> Double { (Double(x) * 1000).rounded() / 1000 }
        let turns = result.segments.map { Diarization.Turn(start: rounded($0.startTime), end: rounded($0.endTime),
                                                            duration: rounded($0.duration), speaker: $0.speakerId) }
        return Diarization(segments: turns, num_speakers: result.numSpeakers,
                           speaker_embeddings: result.speakerEmbeddings.isEmpty ? nil : result.speakerEmbeddings)
    }
}
