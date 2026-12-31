// Copyright (c) speech-swift contributors (https://github.com/soniqo/speech-swift)
// Licensed under the Apache License, Version 2.0 (see licenses/Apache-2.0.txt).
//
// Vendored from speech-swift commit 1318a06ac39b401b565f8877d48408e49c8f0c41
// (Sources/SpeechVAD/Community1DiarizationPipeline.swift and DiarizationHelpers.swift (compactSpeakerIdsAndEmbeddings)).
//
// Upstream status: checked soniqo/speech-swift main at f614927b on 2026-12-31;
// Sources/SpeechVAD/Community1CoreML.swift is still at its initial commit
// a6ed5a5a and retains Core ML MLMultiArray inputs/outputs across iterations.
// Remove this local copy once upstream fixes the autoreleasepool retention.
//
// ActaViva changes:
// - Renamed types with a Local prefix and internal visibility so they coexist
//   with SpeechVAD and compile under iOS CheckImplementationOnly.
// - Calls AudioFileLoader.resample directly and inlines the 25-line
//   compactSpeakerIdsAndEmbeddings helper from DiarizationHelpers.swift.
// - No algorithmic or parameter changes.
#if canImport(CoreML)
#if os(iOS)
@_implementationOnly import AudioCommon
@_implementationOnly import SpeechVAD
#else
import AudioCommon
import SpeechVAD
#endif
import CoreML
import Foundation

/// Native Apple runtime for pyannote `speaker-diarization-community-1`.
///
/// The published bundle contains Core ML segmentation and masked WeSpeaker
/// stages plus the PLDA tensors required by native VBx clustering. Unlike the
/// lightweight ``PyannoteDiarizationPipeline``, this class reproduces the full
/// Community-1 host pipeline: 1-second sliding chunks, hard powerset decoding,
/// overlap-aware embeddings, speaker counting, VBx, constrained assignment,
/// and overlap-add timeline reconstruction.
///
/// - Important: This class is not thread-safe. Create one instance per
///   concurrent diarization stream.
final class LocalCommunity1DiarizationPipeline {
    static let defaultModelId = "aufklarer/Pyannote-Community-1-CoreML"

    private let models: LocalCommunity1CoreMLModels
    private let plda: LocalCommunity1PLDA
    let config: LocalCommunity1Config

    private init(
        models: LocalCommunity1CoreMLModels,
        plda: LocalCommunity1PLDA,
        config: LocalCommunity1Config
    ) {
        self.models = models
        self.plda = plda
        self.config = config
    }

    /// Download and load the complete Community-1 Core ML bundle.
    static func fromPretrained(
        modelId: String = defaultModelId,
        cacheDir: URL? = nil,
        offlineMode: Bool = false,
        config: LocalCommunity1Config = .default,
        computeUnits: MLComputeUnits = .cpuAndNeuralEngine,
        downloadOptions: DownloadOptions = .init(),
        progressHandler: ((Double, String) -> Void)? = nil
    ) async throws -> LocalCommunity1DiarizationPipeline {
        progressHandler?(0, "Downloading Community-1 bundle...")
        let directory = try cacheDir ?? HuggingFaceDownloader.getCacheDirectory(for: modelId)
        try await HuggingFaceDownloader.downloadWeights(
            modelId: modelId,
            to: directory,
            additionalFiles: [
                "segmentation.mlmodelc/**",
                "embedding.mlmodelc/**",
                "plda.safetensors",
                "config.json",
            ],
            offlineMode: offlineMode,
            downloadOptions: downloadOptions,
            progressHandler: { progress in
                progressHandler?(progress * 0.75, "Downloading Community-1 bundle...")
            }
        )
        return try fromLocal(
            directory: directory,
            config: config,
            computeUnits: computeUnits,
            progressHandler: { progress, message in
                progressHandler?(0.75 + progress * 0.25, message)
            }
        )
    }

    /// Load a previously downloaded or locally exported Community-1 bundle.
    static func fromLocal(
        directory: URL,
        config: LocalCommunity1Config = .default,
        computeUnits: MLComputeUnits = .cpuAndNeuralEngine,
        progressHandler: ((Double, String) -> Void)? = nil
    ) throws -> LocalCommunity1DiarizationPipeline {
        progressHandler?(0, "Validating Community-1 bundle...")
        let manifest = try LocalCommunity1BundleManifest.load(from: directory)

        let pldaURL = directory.appendingPathComponent(manifest.plda.weights)
        guard FileManager.default.fileExists(atPath: pldaURL.path) else {
            throw LocalCommunity1Error.invalidBundle("missing PLDA weights at \(pldaURL.path)")
        }
        let plda = try LocalCommunity1PLDA.load(from: pldaURL)
        progressHandler?(0.25, "Loading Community-1 Core ML models...")
        let models = try LocalCommunity1CoreMLModels(
            directory: directory,
            manifest: manifest,
            computeUnits: computeUnits
        )
        _ = progressHandler?(1, "Ready")
        return LocalCommunity1DiarizationPipeline(models: models, plda: plda, config: config)
    }

    /// Run both fixed-shape Core ML graphs once to populate their execution caches.
    func prewarm() throws {
        let silence = [Float](repeating: 0, count: LocalCommunity1Config.chunkSamples)
        let segmentation = try models.segment(waveform: silence)
        _ = try models.embed(waveform: silence, masks: segmentation)
    }

    func diarize(
        audio: [Float],
        sampleRate: Int,
        speakerBounds: LocalCommunity1SpeakerBounds = .inferred
    ) throws -> DiarizationResult {
        try diarize(
            audio: audio,
            sampleRate: sampleRate,
            speakerBounds: speakerBounds,
            progressHandler: nil
        )
    }

    /// Diarize complete audio with stage progress and cooperative cancellation.
    ///
    /// The progress callback returns `true` to continue or `false` to stop. A
    /// cancelled run returns an empty result, matching the other diarizers.
    func diarize(
        audio: [Float],
        sampleRate: Int,
        speakerBounds: LocalCommunity1SpeakerBounds = .inferred,
        progressHandler: ((Float, String) -> Bool)?
    ) throws -> DiarizationResult {
        let empty = DiarizationResult(segments: [], numSpeakers: 0, speakerEmbeddings: [])
        guard !audio.isEmpty else { return empty }
        let samples = AudioFileLoader.resample(
            audio, from: sampleRate, to: LocalCommunity1Config.sampleRate
        )
        guard !samples.isEmpty else { return empty }

        let starts = Self.chunkStarts(sampleCount: samples.count)
        let totalWork = max(1, starts.count * 2 + 1)
        var completed = 0
        var segmentations = [[[Float]]]()
        segmentations.reserveCapacity(starts.count)

        for (index, start) in starts.enumerated() {
            if progressHandler?(
                Float(completed) / Float(totalWork),
                "Community-1 segmentation \(index + 1)/\(starts.count)"
            ) == false { return empty }
            let waveform = Self.chunk(samples, start: start)
            segmentations.append(try models.segment(waveform: waveform))
            completed += 1
        }

        let count = Self.speakerCount(segmentations)
        guard count.max() ?? 0 > 0 else { return empty }

        var embeddings = [[[Float]]]()
        embeddings.reserveCapacity(starts.count)
        for (index, start) in starts.enumerated() {
            if progressHandler?(
                Float(completed) / Float(totalWork),
                "Community-1 embeddings \(index + 1)/\(starts.count)"
            ) == false { return empty }
            let waveform = Self.chunk(samples, start: start)
            embeddings.append(try models.embed(
                waveform: waveform,
                masks: segmentations[index]
            ))
            completed += 1
        }

        if progressHandler?(
            Float(completed) / Float(totalWork), "Community-1 VBx clustering"
        ) == false { return empty }
        let clustered = try LocalCommunity1Clustering.cluster(
            embeddings: embeddings,
            segmentations: segmentations,
            plda: plda,
            config: config,
            bounds: speakerBounds
        )
        guard !clustered.centroids.isEmpty else { return empty }

        // Local speakers with no active frame are never allowed to contribute
        // to reconstruction, even if constrained assignment gave them a slot.
        var hardClusters = clustered.hardClusters
        for chunk in segmentations.indices {
            for speaker in 0..<LocalCommunity1Config.localSpeakers
            where segmentations[chunk].allSatisfy({ $0[speaker] == 0 }) {
                hardClusters[chunk][speaker] = -2
            }
        }

        let binary = Self.reconstruct(
            segmentations: segmentations,
            hardClusters: hardClusters,
            speakerCount: count,
            clusterCount: clustered.centroids.count
        )
        let rawSegments = Self.toSegments(binary)
        let compacted = Self.compactSpeakerIdsAndEmbeddings(
            rawSegments,
            speakerEmbeddings: clustered.centroids,
            missingEmbeddingDimension: LocalCommunity1Config.embeddingDimension
        )
        _ = progressHandler?(1, "Ready")
        return DiarizationResult(
            segments: compacted.segments,
            numSpeakers: compacted.speakerEmbeddings.count,
            speakerEmbeddings: compacted.speakerEmbeddings
        )
    }

    /// Start sample for every official 10-second / 1-second sliding chunk.
    static func chunkStarts(sampleCount: Int) -> [Int] {
        guard sampleCount > 0 else { return [] }
        let window = LocalCommunity1Config.chunkSamples
        let step = Int(LocalCommunity1Config.chunkStep * Float(LocalCommunity1Config.sampleRate))
        let complete = sampleCount >= window ? (sampleCount - window) / step + 1 : 0
        var starts = (0..<complete).map { $0 * step }
        let hasLast = sampleCount < window || (sampleCount - window) % step > 0
        if hasLast { starts.append(complete * step) }
        return starts
    }

    private static func chunk(_ samples: [Float], start: Int) -> [Float] {
        var result = [Float](repeating: 0, count: LocalCommunity1Config.chunkSamples)
        guard start < samples.count else { return result }
        let count = min(LocalCommunity1Config.chunkSamples, samples.count - start)
        result.replaceSubrange(0..<count, with: samples[start..<(start + count)])
        return result
    }

    /// pyannote's overlap-averaged instantaneous speaker count.
    static func speakerCount(_ segmentations: [[[Float]]]) -> [Int] {
        guard !segmentations.isEmpty else { return [] }
        let outputFrames = aggregateFrameCount(chunkCount: segmentations.count)
        var totals = [Double](repeating: 0, count: outputFrames)
        var contributors = [Int](repeating: 0, count: outputFrames)
        for chunk in segmentations.indices {
            let start = closestFrame(
                Double(chunk) * Double(LocalCommunity1Config.chunkStep)
                    + Double(LocalCommunity1Config.frameDuration) / 2
            )
            for frame in 0..<LocalCommunity1Config.framesPerChunk {
                let output = start + frame
                guard output >= 0, output < outputFrames else { continue }
                totals[output] += Double(segmentations[chunk][frame].reduce(0, +))
                contributors[output] += 1
            }
        }
        return totals.indices.map { frame in
            guard contributors[frame] > 0 else { return 0 }
            return Int((totals[frame] / Double(contributors[frame])).rounded(.toNearestOrEven))
        }
    }

    static func reconstruct(
        segmentations: [[[Float]]],
        hardClusters: [[Int]],
        speakerCount: [Int],
        clusterCount: Int
    ) -> [[Float]] {
        let maximumCount = speakerCount.max() ?? 0
        let outputSpeakers = max(clusterCount, maximumCount)
        var activations = Array(
            repeating: [Double](repeating: 0, count: outputSpeakers),
            count: speakerCount.count
        )
        for chunk in segmentations.indices {
            let start = closestFrame(
                Double(chunk) * Double(LocalCommunity1Config.chunkStep)
                    + Double(LocalCommunity1Config.frameDuration) / 2
            )
            for frame in 0..<LocalCommunity1Config.framesPerChunk {
                let output = start + frame
                guard output >= 0, output < speakerCount.count else { continue }
                var chunkActivations = [Double](
                    repeating: -.infinity, count: outputSpeakers
                )
                for localSpeaker in 0..<LocalCommunity1Config.localSpeakers {
                    let cluster = hardClusters[chunk][localSpeaker]
                    guard cluster >= 0, cluster < outputSpeakers else { continue }
                    let value = Double(segmentations[chunk][frame][localSpeaker])
                    chunkActivations[cluster] = max(chunkActivations[cluster], value)
                }
                for cluster in 0..<outputSpeakers where chunkActivations[cluster].isFinite {
                    // First take the maximum across local tracks assigned to
                    // this cluster, then sum overlapping chunk activations.
                    activations[output][cluster] += chunkActivations[cluster]
                }
            }
        }

        var binary = Array(
            repeating: [Float](repeating: 0, count: outputSpeakers),
            count: speakerCount.count
        )
        for frame in speakerCount.indices {
            let ordered = activations[frame].indices.sorted {
                if activations[frame][$0] == activations[frame][$1] { return $0 < $1 }
                return activations[frame][$0] > activations[frame][$1]
            }
            for speaker in ordered.prefix(min(speakerCount[frame], outputSpeakers)) {
                binary[frame][speaker] = 1
            }
        }
        return binary
    }

    /// Convert frame-center state transitions with pyannote's strict 0.5 rules.
    static func toSegments(_ binary: [[Float]]) -> [DiarizedSegment] {
        guard let speakerCount = binary.first?.count,
              speakerCount > 0,
              !binary.isEmpty else { return [] }
        let firstTimestamp = LocalCommunity1Config.frameDuration / 2
        func timestamp(_ frame: Int) -> Float {
            firstTimestamp + Float(frame) * LocalCommunity1Config.frameStep
        }

        var segments = [DiarizedSegment]()
        for speaker in 0..<speakerCount {
            var start = firstTimestamp
            var active = binary[0][speaker] > 0.5
            for frame in 1..<binary.count {
                let time = timestamp(frame)
                if active, binary[frame][speaker] < 0.5 {
                    if time > start {
                        segments.append(DiarizedSegment(
                            startTime: start, endTime: time, speakerId: speaker
                        ))
                    }
                    start = time
                    active = false
                } else if !active, binary[frame][speaker] > 0.5 {
                    start = time
                    active = true
                }
            }
            if active {
                let end = timestamp(binary.count - 1)
                if end > start {
                    segments.append(DiarizedSegment(
                        startTime: start, endTime: end, speakerId: speaker
                    ))
                }
            }
        }
        return segments.sorted {
            if $0.startTime == $1.startTime { return $0.speakerId < $1.speakerId }
            return $0.startTime < $1.startTime
        }
    }

    private static func aggregateFrameCount(chunkCount: Int) -> Int {
        let end = Double(LocalCommunity1Config.chunkDuration)
            + Double(chunkCount - 1) * Double(LocalCommunity1Config.chunkStep)
        return closestFrame(end + Double(LocalCommunity1Config.frameDuration) / 2) + 1
    }

    private static func closestFrame(_ time: Double) -> Int {
        let centered = (time - Double(LocalCommunity1Config.frameDuration) / 2)
            / Double(LocalCommunity1Config.frameStep)
        return Int(centered.rounded(.toNearestOrEven))
    }

    // From speech-swift Sources/SpeechVAD/DiarizationHelpers.swift (1318a06).
    private static func compactSpeakerIdsAndEmbeddings(
        _ segments: [DiarizedSegment],
        speakerEmbeddings: [[Float]],
        missingEmbeddingDimension: Int = 256
    ) -> (segments: [DiarizedSegment], speakerEmbeddings: [[Float]]) {
        let usedIds = Set(segments.map(\.speakerId)).sorted()
        let idMap = Dictionary(uniqueKeysWithValues: usedIds.enumerated().map { ($1, $0) })
        let compacted = segments.map {
            DiarizedSegment(
                startTime: $0.startTime,
                endTime: $0.endTime,
                speakerId: idMap[$0.speakerId] ?? $0.speakerId
            )
        }
        let dimension = speakerEmbeddings.first(where: { !$0.isEmpty })?.count
            ?? missingEmbeddingDimension
        let zeroEmbedding = [Float](repeating: 0, count: max(0, dimension))
        let compactedEmbeddings = usedIds.map { speakerId in
            speakerEmbeddings.indices.contains(speakerId)
                ? speakerEmbeddings[speakerId]
                : zeroEmbedding
        }
        return (compacted, compactedEmbeddings)
    }
}
#endif
