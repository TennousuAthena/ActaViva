// Copyright (c) speech-swift contributors (https://github.com/soniqo/speech-swift)
// Licensed under the Apache License, Version 2.0 (see licenses/Apache-2.0.txt).
//
// Vendored from speech-swift commit 1318a06ac39b401b565f8877d48408e49c8f0c41
// (Sources/SpeechVAD/Community1Configuration.swift).
//
// Upstream status: checked soniqo/speech-swift main at f614927b on 2026-12-31;
// Sources/SpeechVAD/Community1CoreML.swift is still at its initial commit
// a6ed5a5a and retains Core ML MLMultiArray inputs/outputs across iterations.
// Remove this local copy once upstream fixes the autoreleasepool retention.
//
// ActaViva changes:
// - Renamed types with a Local prefix and internal visibility so they coexist
//   with SpeechVAD and compile under iOS CheckImplementationOnly.
// - No algorithmic or parameter changes.
#if canImport(CoreML)
import Foundation

/// Runtime settings encoded by the published Community-1 Core ML bundle.
///
/// Community-1 is a complete diarization pipeline rather than a single neural
/// network. The segmentation and masked speaker-embedding stages run through
/// Core ML; PLDA, VBx clustering, and timeline reconstruction run as native
/// Swift host code.
struct LocalCommunity1Config: Sendable {
    static let sampleRate = 16_000
    static let chunkSamples = 160_000
    static let chunkDuration: Float = 10.0
    static let chunkStep: Float = 1.0
    static let framesPerChunk = 589
    static let localSpeakers = 3
    static let embeddingDimension = 256
    static let pldaDimension = 128

    /// Receptive-field geometry reported by the original PyanNet model.
    static let frameDuration: Float = 0.0619375
    static let frameStep: Float = 0.016875

    /// Euclidean cut applied to centroid linkage over L2-normalized embeddings.
    var clusteringThreshold: Float
    /// VBx sufficient-statistics scale.
    var fa: Float
    /// VBx speaker regularization coefficient.
    var fb: Float
    /// Initial posterior smoothing applied to the AHC labels.
    var initialSmoothing: Float
    /// Maximum VBx iterations.
    var maxIterations: Int
    /// VBx convergence threshold.
    var convergenceEpsilon: Float
    /// Minimum ratio of clean, single-speaker frames used to train clustering.
    var minimumActiveRatio: Float
    /// Speaker-prior cutoff below which a VBx component is discarded.
    var speakerPriorCutoff: Float

    init(
        clusteringThreshold: Float = 0.6,
        fa: Float = 0.07,
        fb: Float = 0.8,
        initialSmoothing: Float = 7.0,
        maxIterations: Int = 20,
        convergenceEpsilon: Float = 1e-4,
        minimumActiveRatio: Float = 0.2,
        speakerPriorCutoff: Float = 1e-7
    ) {
        self.clusteringThreshold = clusteringThreshold
        self.fa = fa
        self.fb = fb
        self.initialSmoothing = initialSmoothing
        self.maxIterations = maxIterations
        self.convergenceEpsilon = convergenceEpsilon
        self.minimumActiveRatio = minimumActiveRatio
        self.speakerPriorCutoff = speakerPriorCutoff
    }

    static let `default` = LocalCommunity1Config()
}

/// Optional bounds for Community-1 speaker-count inference.
struct LocalCommunity1SpeakerBounds: Sendable {
    var exact: Int?
    var minimum: Int
    var maximum: Int?

    init(exact: Int? = nil, minimum: Int = 1, maximum: Int? = nil) {
        self.exact = exact
        self.minimum = minimum
        self.maximum = maximum
    }

    static let inferred = LocalCommunity1SpeakerBounds()
}

struct LocalCommunity1BundleManifest: Decodable {
    struct Segmentation: Decodable {
        let model: String
        let inputName: String
        let outputName: String

        enum CodingKeys: String, CodingKey {
            case model
            case inputName = "input_name"
            case outputName = "output_name"
        }
    }

    struct Embedding: Decodable {
        let model: String
        let waveformInputName: String
        let weightsInputName: String
        let outputName: String

        enum CodingKeys: String, CodingKey {
            case model
            case waveformInputName = "waveform_input_name"
            case weightsInputName = "weights_input_name"
            case outputName = "output_name"
        }
    }

    struct PLDA: Decodable {
        let dimension: Int
        let weights: String
    }

    let modelType: String
    let sampleRate: Int
    let segmentation: Segmentation
    let embedding: Embedding
    let plda: PLDA

    enum CodingKeys: String, CodingKey {
        case modelType = "model_type"
        case sampleRate = "sample_rate"
        case segmentation
        case embedding
        case plda
    }

    static func load(from directory: URL) throws -> LocalCommunity1BundleManifest {
        let url = directory.appendingPathComponent("config.json")
        do {
            let manifest = try JSONDecoder().decode(
                LocalCommunity1BundleManifest.self,
                from: Data(contentsOf: url)
            )
            guard manifest.modelType == "pyannote-community-1-coreml" else {
                throw LocalCommunity1Error.invalidBundle(
                    "config.json has model_type '\(manifest.modelType)'"
                )
            }
            guard manifest.sampleRate == LocalCommunity1Config.sampleRate else {
                throw LocalCommunity1Error.invalidBundle(
                    "expected \(LocalCommunity1Config.sampleRate) Hz, got \(manifest.sampleRate) Hz"
                )
            }
            guard manifest.plda.dimension == LocalCommunity1Config.pldaDimension else {
                throw LocalCommunity1Error.invalidBundle(
                    "expected \(LocalCommunity1Config.pldaDimension)-dimensional PLDA"
                )
            }
            return manifest
        } catch let error as LocalCommunity1Error {
            throw error
        } catch {
            throw LocalCommunity1Error.invalidBundle(
                "could not decode \(url.path): \(error.localizedDescription)"
            )
        }
    }
}

/// Errors raised by the Community-1 native runtime.
enum LocalCommunity1Error: Error, LocalizedError {
    case invalidBundle(String)
    case invalidSpeakerBounds(String)
    case inference(stage: String, reason: String)

    var errorDescription: String? {
        switch self {
        case .invalidBundle(let reason):
            return "Invalid Community-1 bundle: \(reason)"
        case .invalidSpeakerBounds(let reason):
            return "Invalid Community-1 speaker bounds: \(reason)"
        case .inference(let stage, let reason):
            return "Community-1 \(stage) inference failed: \(reason)"
        }
    }
}
#endif
