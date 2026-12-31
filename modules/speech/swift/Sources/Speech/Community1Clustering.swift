// Copyright (c) speech-swift contributors (https://github.com/soniqo/speech-swift)
// Licensed under the Apache License, Version 2.0 (see licenses/Apache-2.0.txt).
//
// Vendored from speech-swift commit 1318a06ac39b401b565f8877d48408e49c8f0c41
// (Sources/SpeechVAD/Community1Clustering.swift).
//
// Upstream status: checked soniqo/speech-swift main at f614927b on 2026-12-31;
// Sources/SpeechVAD/Community1CoreML.swift is still at its initial commit
// a6ed5a5a and retains Core ML MLMultiArray inputs/outputs across iterations.
// Remove this local copy once upstream fixes the autoreleasepool retention.
//
// ActaViva changes:
// - Renamed types with a Local prefix and internal visibility so they coexist
//   with SpeechVAD and compile under iOS CheckImplementationOnly.
// - Replaced the (2N-1)x(2N-1) distance matrix and O(N^2) candidate heap in
//   centroidLinkageLabels with a compressed upper-triangular matrix over N
//   reused active slots and per-slot right-only nearest-neighbor tracking,
//   preserving exact Double arithmetic, Lance-Williams operand order, and
//   (distance, minNodeID, maxNodeID) tie-breaking.
// - No algorithmic or parameter changes.
#if canImport(CoreML)
import Foundation

/// Exported x-vector and PLDA transforms used by Community-1's VBx stage.
struct LocalCommunity1PLDA {
    let xvectorMean1: [Float]
    let xvectorMean2: [Float]
    /// Row-major `[256, 128]` matrix.
    let xvectorLDA: [Float]
    let pldaMean: [Float]
    /// Row-major `[128, 128]` matrix.
    let pldaTransform: [Float]
    let phi: [Float]

    static func load(from url: URL) throws -> LocalCommunity1PLDA {
        let data: Data
        do {
            data = try Data(contentsOf: url, options: .mappedIfSafe)
        } catch {
            throw LocalCommunity1Error.invalidBundle(
                "could not load \(url.lastPathComponent): \(error.localizedDescription)"
            )
        }

        guard data.count >= 8 else {
            throw LocalCommunity1Error.invalidBundle("PLDA safetensors header is truncated")
        }
        let headerLength = data.prefix(8).enumerated().reduce(UInt64(0)) { result, pair in
            result | UInt64(pair.element) << UInt64(pair.offset * 8)
        }
        guard headerLength <= UInt64(data.count - 8),
              headerLength <= UInt64(Int.max) else {
            throw LocalCommunity1Error.invalidBundle("PLDA safetensors header length is invalid")
        }
        let headerEnd = 8 + Int(headerLength)
        let headerObject: [String: Any]
        do {
            guard let object = try JSONSerialization.jsonObject(
                with: data[8..<headerEnd]
            ) as? [String: Any] else {
                throw LocalCommunity1Error.invalidBundle("PLDA safetensors header is not an object")
            }
            headerObject = object
        } catch let error as LocalCommunity1Error {
            throw error
        } catch {
            throw LocalCommunity1Error.invalidBundle(
                "could not decode PLDA safetensors header: \(error.localizedDescription)"
            )
        }

        func tensor(_ key: String, shape: [Int]) throws -> [Float] {
            guard let descriptor = headerObject[key] as? [String: Any] else {
                throw LocalCommunity1Error.invalidBundle("PLDA weights are missing '\(key)'")
            }
            guard descriptor["dtype"] as? String == "F32",
                  let storedShape = descriptor["shape"] as? [Int],
                  let offsets = descriptor["data_offsets"] as? [Int],
                  offsets.count == 2 else {
                throw LocalCommunity1Error.invalidBundle("PLDA tensor '\(key)' metadata is invalid")
            }
            guard storedShape == shape else {
                throw LocalCommunity1Error.invalidBundle(
                    "PLDA tensor '\(key)' has shape \(storedShape), expected \(shape)"
                )
            }
            let elementCount = shape.reduce(1, *)
            let byteCount = elementCount * MemoryLayout<UInt32>.size
            guard offsets[0] >= 0,
                  offsets[1] - offsets[0] == byteCount,
                  headerEnd + offsets[1] <= data.count else {
                throw LocalCommunity1Error.invalidBundle("PLDA tensor '\(key)' data range is invalid")
            }
            return data.withUnsafeBytes { rawBuffer in
                let bytes = rawBuffer.bindMemory(to: UInt8.self)
                let start = headerEnd + offsets[0]
                return (0..<elementCount).map { index in
                    let position = start + index * 4
                    let bits = UInt32(bytes[position])
                        | UInt32(bytes[position + 1]) << 8
                        | UInt32(bytes[position + 2]) << 16
                        | UInt32(bytes[position + 3]) << 24
                    return Float(bitPattern: bits)
                }
            }
        }

        return try LocalCommunity1PLDA(
            xvectorMean1: tensor("xvector.mean1", shape: [256]),
            xvectorMean2: tensor("xvector.mean2", shape: [128]),
            xvectorLDA: tensor("xvector.lda", shape: [256, 128]),
            pldaMean: tensor("plda.mean", shape: [128]),
            pldaTransform: tensor("plda.transform", shape: [128, 128]),
            phi: tensor("plda.phi", shape: [128])
        )
    }

    /// Center, normalize, apply LDA, and project into diagonal PLDA space.
    func transform(_ embeddings: [[Float]]) -> [[Double]] {
        let inputDimension = LocalCommunity1Config.embeddingDimension
        let outputDimension = LocalCommunity1Config.pldaDimension
        let firstScale = sqrt(Double(inputDimension))
        let secondScale = sqrt(Double(outputDimension))

        return embeddings.map { embedding in
            var centered = [Double](repeating: 0, count: inputDimension)
            for index in 0..<inputDimension {
                centered[index] = Double(embedding[index] - xvectorMean1[index])
            }
            Self.normalize(&centered)

            var xvector = [Double](repeating: 0, count: outputDimension)
            for output in 0..<outputDimension {
                var sum = 0.0
                for input in 0..<inputDimension {
                    sum += firstScale * centered[input]
                        * Double(xvectorLDA[input * outputDimension + output])
                }
                xvector[output] = sum - Double(xvectorMean2[output])
            }
            Self.normalize(&xvector)
            for index in xvector.indices {
                xvector[index] *= secondScale
            }

            var projected = [Double](repeating: 0, count: outputDimension)
            for output in 0..<outputDimension {
                var sum = 0.0
                let row = output * outputDimension
                for input in 0..<outputDimension {
                    sum += (xvector[input] - Double(pldaMean[input]))
                        * Double(pldaTransform[row + input])
                }
                projected[output] = sum
            }
            return projected
        }
    }

    private static func normalize(_ vector: inout [Double]) {
        let norm = sqrt(vector.reduce(0) { $0 + $1 * $1 })
        guard norm > 0 else { return }
        for index in vector.indices {
            vector[index] /= norm
        }
    }
}

struct Community1ClusterResult {
    let hardClusters: [[Int]]
    let centroids: [[Float]]
}

/// Native host implementation of Community-1's AHC initialization and VBx loop.
enum LocalCommunity1Clustering {
    static func cluster(
        embeddings: [[[Float]]],
        segmentations: [[[Float]]],
        plda: LocalCommunity1PLDA,
        config: LocalCommunity1Config,
        bounds: LocalCommunity1SpeakerBounds
    ) throws -> Community1ClusterResult {
        guard embeddings.count == segmentations.count else {
            throw LocalCommunity1Error.inference(
                stage: "clustering", reason: "embedding and segmentation chunk counts differ"
            )
        }
        try validate(bounds)

        var trainEmbeddings = [[Float]]()
        for chunk in embeddings.indices {
            for speaker in 0..<LocalCommunity1Config.localSpeakers {
                var cleanFrames = 0
                for frame in 0..<LocalCommunity1Config.framesPerChunk {
                    if segmentations[chunk][frame].reduce(0, +) == 1,
                       segmentations[chunk][frame][speaker] > 0 {
                        cleanFrames += 1
                    }
                }
                let activeEnough = Float(cleanFrames)
                    >= config.minimumActiveRatio * Float(LocalCommunity1Config.framesPerChunk)
                let valid = embeddings[chunk][speaker].allSatisfy(\.isFinite)
                if activeEnough, valid {
                    trainEmbeddings.append(embeddings[chunk][speaker])
                }
            }
        }

        guard !trainEmbeddings.isEmpty else {
            return Community1ClusterResult(
                hardClusters: Array(
                    repeating: [Int](repeating: -2, count: LocalCommunity1Config.localSpeakers),
                    count: embeddings.count
                ),
                centroids: []
            )
        }

        let centroids: [[Float]]
        if trainEmbeddings.count < 2 {
            centroids = [trainEmbeddings[0]]
        } else {
            let initial = centroidLinkageLabels(
                trainEmbeddings, threshold: config.clusteringThreshold
            )
            let features = plda.transform(trainEmbeddings)
            let (responsibilities, priors) = vbx(
                initialLabels: initial,
                features: features,
                phi: plda.phi.map(Double.init),
                config: config
            )

            let kept = priors.indices.filter { priors[$0] > Double(config.speakerPriorCutoff) }
            let retained = kept.isEmpty ? [priors.indices.max(by: { priors[$0] < priors[$1] })!] : kept
            centroids = weightedCentroids(
                embeddings: trainEmbeddings,
                responsibilities: responsibilities,
                retained: retained
            )
        }

        let requestedCount = resolvedCount(
            automatic: centroids.count,
            available: trainEmbeddings.count,
            bounds: bounds
        )
        let finalCentroids: [[Float]]
        if requestedCount != centroids.count {
            finalCentroids = kMeansCentroids(trainEmbeddings, count: requestedCount)
        } else {
            finalCentroids = centroids
        }

        let hard = assign(
            embeddings: embeddings,
            segmentations: segmentations,
            centroids: finalCentroids,
            constrained: requestedCount == centroids.count
        )
        return Community1ClusterResult(hardClusters: hard, centroids: finalCentroids)
    }

    private static func validate(_ bounds: LocalCommunity1SpeakerBounds) throws {
        if let exact = bounds.exact, exact < 1 {
            throw LocalCommunity1Error.invalidSpeakerBounds("exact must be at least one")
        }
        guard bounds.minimum >= 1 else {
            throw LocalCommunity1Error.invalidSpeakerBounds("minimum must be at least one")
        }
        if let maximum = bounds.maximum, maximum < bounds.minimum {
            throw LocalCommunity1Error.invalidSpeakerBounds("maximum must not be below minimum")
        }
    }

    private static func resolvedCount(
        automatic: Int,
        available: Int,
        bounds: LocalCommunity1SpeakerBounds
    ) -> Int {
        if let exact = bounds.exact {
            return max(1, min(available, exact))
        }
        let maximum = min(available, bounds.maximum ?? available)
        return max(1, min(maximum, max(bounds.minimum, automatic)))
    }

    /// SciPy-compatible centroid linkage cut over L2-normalized embeddings.
    static func centroidLinkageLabels(
        _ embeddings: [[Float]], threshold: Float
    ) -> [Int] {
        guard embeddings.count > 1 else { return [0] }

        let count = embeddings.count
        let dim = embeddings[0].count

        // Strict total order on unordered active pairs matching the reference
        // heap's (squaredDistance, minNodeID, maxNodeID) tie-breaking.
        @inline(__always)
        func pairBetter(
            _ d1: Double, _ a1: Int, _ b1: Int,
            _ d2: Double, _ a2: Int, _ b2: Int
        ) -> Bool {
            if d1 != d2 { return d1 < d2 }
            if a1 != a2 { return a1 < a2 }
            return b1 < b2
        }

        // Compressed upper-triangular matrix over N active slots (N*(N-1)/2
        // Doubles, 8x smaller than (2N-1)^2). For slot i < slot j:
        //   index = rowBase[i] + j
        var rowBase = [Int](repeating: 0, count: count)
        for i in 0..<count {
            rowBase[i] = i * count - (i * (i + 1)) / 2 - i - 1
        }
        var distances = [Double](repeating: 0, count: count * (count - 1) / 2)

        // Per-slot right-only nearest neighbor: for each active slot s,
        // nnSlot[s] is the active slot t > s minimizing the global pair key
        // (distance, min(nodeId[s], nodeId[t]), max(nodeId[s], nodeId[t])).
        var nnSlot = [Int](repeating: -1, count: count)
        var nnDist = [Double](repeating: .infinity, count: count)

        // Initialize normalized vectors in a flat contiguous buffer (released
        // before the merge loop) and populate initial upper-triangle distances
        // plus each slot's right-only nearest neighbor in one pass.
        do {
            var flat = [Double](repeating: 0, count: count * dim)
            flat.withUnsafeMutableBufferPointer { dst in
                guard let dstBase = dst.baseAddress else { return }
                for i in 0..<count {
                    let src = embeddings[i]
                    let off = i * dim
                    var normSq = 0.0
                    for k in 0..<dim {
                        let v = Double(src[k])
                        dstBase[off + k] = v
                        normSq += v * v
                    }
                    let norm = sqrt(normSq)
                    if norm > 0 {
                        for k in 0..<dim {
                            dstBase[off + k] /= norm
                        }
                    }
                }
            }
            flat.withUnsafeBufferPointer { buf in
                distances.withUnsafeMutableBufferPointer { distBuf in
                    guard let base = buf.baseAddress, let dBase = distBuf.baseAddress else { return }
                    for left in 0..<(count - 1) {
                        let leftOff = left * dim
                        let rBase = rowBase[left]
                        var bestRight = left + 1
                        var bestDist = Double.infinity
                        for right in (left + 1)..<count {
                            let rightOff = right * dim
                            var sum = 0.0
                            for k in 0..<dim {
                                let diff = base[leftOff + k] - base[rightOff + k]
                                sum += diff * diff
                            }
                            dBase[rBase + right] = sum
                            // Initially nodeId[s] == s and left < right, so ties
                            // always prefer the smaller `right` visited first.
                            if sum < bestDist {
                                bestDist = sum
                                bestRight = right
                            }
                        }
                        nnSlot[left] = bestRight
                        nnDist[left] = bestDist
                    }
                }
            }
        }

        var nodeId = Array(0..<count)
        var sizes = [Int](repeating: 1, count: count)
        var maximumSubtreeDistanceSquared = [Double](repeating: 0, count: count)
        var representative = Array(0..<count)
        var activeSlots = Array(0..<count)
        var slotPos = Array(0..<count)
        var dirtySlots = [Int]()
        dirtySlots.reserveCapacity(64)

        var parent = Array(0..<count)
        func root(_ value: Int, _ parent: inout [Int]) -> Int {
            var current = value
            while parent[current] != current { current = parent[current] }
            var node = value
            while parent[node] != node {
                let next = parent[node]
                parent[node] = current
                node = next
            }
            return current
        }
        func unite(_ left: Int, _ right: Int, _ parent: inout [Int]) {
            let a = root(left, &parent)
            let b = root(right, &parent)
            if a != b { parent[b] = a }
        }

        let thresholdSquared = Double(threshold) * Double(threshold)

        distances.withUnsafeMutableBufferPointer { distBuf in
            guard let dBase = distBuf.baseAddress else { return }

            for mergeIndex in 0..<(count - 1) {
                // Global minimum active pair is guaranteed to be (s, nnSlot[s])
                // for some active slot s (with s < nnSlot[s]).
                var keepSlot = -1
                var dropSlot = -1
                var bestDistSq = Double.infinity
                var bestMinNode = Int.max
                var bestMaxNode = Int.max

                let activeCount = activeSlots.count
                for idx in 0..<(activeCount - 1) {
                    let s = activeSlots[idx]
                    let t = nnSlot[s]
                    if t < 0 { continue }
                    let d = nnDist[s]
                    if d > bestDistSq { continue }
                    let ns = nodeId[s]
                    let nt = nodeId[t]
                    let mn = ns < nt ? ns : nt
                    let mx = ns < nt ? nt : ns
                    if keepSlot < 0 || pairBetter(d, mn, mx, bestDistSq, bestMinNode, bestMaxNode) {
                        keepSlot = s
                        dropSlot = t
                        bestDistSq = d
                        bestMinNode = mn
                        bestMaxNode = mx
                    }
                }
                guard keepSlot >= 0 else { break }

                // Preserve exact left/right orientation by original node ID so
                // representative selection and Lance-Williams operand order
                // match the reference bit-for-bit.
                let leftSlot: Int
                let rightSlot: Int
                if nodeId[keepSlot] < nodeId[dropSlot] {
                    leftSlot = keepSlot
                    rightSlot = dropSlot
                } else {
                    leftSlot = dropSlot
                    rightSlot = keepSlot
                }

                let merged = count + mergeIndex
                let leftSize = Double(sizes[leftSlot])
                let rightSize = Double(sizes[rightSlot])
                let total = leftSize + rightSize
                let mergedRep = representative[leftSlot]
                let mergedMaxDistSq = max(
                    bestDistSq,
                    max(
                        maximumSubtreeDistanceSquared[leftSlot],
                        maximumSubtreeDistanceSquared[rightSlot]
                    )
                )
                if mergedMaxDistSq <= thresholdSquared {
                    unite(representative[leftSlot], representative[rightSlot], &parent)
                }

                // Deactivate dropSlot from the sorted activeSlots list.
                let dropPos = slotPos[dropSlot]
                activeSlots.remove(at: dropPos)
                for p in dropPos..<activeSlots.count {
                    slotPos[activeSlots[p]] = p
                }
                slotPos[dropSlot] = -1
                nnSlot[dropSlot] = -1
                nnDist[dropSlot] = .infinity

                // Reuse keepSlot for the merged cluster.
                nodeId[keepSlot] = merged
                sizes[keepSlot] = Int(total)
                representative[keepSlot] = mergedRep
                maximumSubtreeDistanceSquared[keepSlot] = mergedMaxDistSq

                var keepBestSlot = -1
                var keepBestDist = Double.infinity
                var keepBestMin = Int.max
                var keepBestMax = Int.max
                dirtySlots.removeAll(keepingCapacity: true)

                let leftRow = rowBase[leftSlot]
                let rightRow = rowBase[rightSlot]
                let keepRow = rowBase[keepSlot]
                let leftRatio = leftSize / total
                let rightRatio = rightSize / total
                let crossTerm = leftSize * rightSize / (total * total) * bestDistSq

                for otherSlot in activeSlots where otherSlot != keepSlot {
                    let leftDistance = leftSlot < otherSlot
                        ? dBase[leftRow + otherSlot]
                        : dBase[rowBase[otherSlot] + leftSlot]
                    let rightDistance = rightSlot < otherSlot
                        ? dBase[rightRow + otherSlot]
                        : dBase[rowBase[otherSlot] + rightSlot]
                    // Lance-Williams update for UPGMC (centroid linkage),
                    // preserving exact Double arithmetic and operand order.
                    let mergedDistance = max(
                        0,
                        leftRatio * leftDistance
                            + rightRatio * rightDistance
                            - crossTerm
                    )

                    if keepSlot < otherSlot {
                        dBase[keepRow + otherSlot] = mergedDistance
                        let otherNode = nodeId[otherSlot]
                        let candMin = otherNode < merged ? otherNode : merged
                        let candMax = otherNode < merged ? merged : otherNode
                        if keepBestSlot < 0
                            || pairBetter(mergedDistance, candMin, candMax, keepBestDist, keepBestMin, keepBestMax) {
                            keepBestSlot = otherSlot
                            keepBestDist = mergedDistance
                            keepBestMin = candMin
                            keepBestMax = candMax
                        }
                        if otherSlot < dropSlot, nnSlot[otherSlot] == dropSlot {
                            dirtySlots.append(otherSlot)
                        }
                    } else {
                        dBase[rowBase[otherSlot] + keepSlot] = mergedDistance
                        let curNN = nnSlot[otherSlot]
                        if curNN == keepSlot || curNN == dropSlot {
                            dirtySlots.append(otherSlot)
                        } else if curNN >= 0 {
                            let otherNode = nodeId[otherSlot]
                            let curNode = nodeId[curNN]
                            let curMin = otherNode < curNode ? otherNode : curNode
                            let curMax = otherNode < curNode ? curNode : otherNode
                            let candMin = otherNode < merged ? otherNode : merged
                            let candMax = otherNode < merged ? merged : otherNode
                            if pairBetter(mergedDistance, candMin, candMax, nnDist[otherSlot], curMin, curMax) {
                                nnSlot[otherSlot] = keepSlot
                                nnDist[otherSlot] = mergedDistance
                            }
                        }
                    }
                }

                nnSlot[keepSlot] = keepBestSlot
                nnDist[keepSlot] = keepBestDist

                for dirty in dirtySlots {
                    let pos = slotPos[dirty]
                    let rBase = rowBase[dirty]
                    let dirtyNode = nodeId[dirty]
                    var bestT = -1
                    var bestD = Double.infinity
                    var bestMn = Int.max
                    var bestMx = Int.max
                    if pos >= 0, pos + 1 < activeSlots.count {
                        for idx in (pos + 1)..<activeSlots.count {
                            let t = activeSlots[idx]
                            let d = dBase[rBase + t]
                            if d > bestD { continue }
                            let tn = nodeId[t]
                            let mn = dirtyNode < tn ? dirtyNode : tn
                            let mx = dirtyNode < tn ? tn : dirtyNode
                            if bestT < 0 || pairBetter(d, mn, mx, bestD, bestMn, bestMx) {
                                bestT = t
                                bestD = d
                                bestMn = mn
                                bestMx = mx
                            }
                        }
                    }
                    nnSlot[dirty] = bestT
                    nnDist[dirty] = bestD
                }
            }
        }

        var compact = [Int: Int]()
        var labels = [Int](repeating: 0, count: count)
        for index in 0..<count {
            let representative = root(index, &parent)
            if compact[representative] == nil {
                compact[representative] = compact.count
            }
            labels[index] = compact[representative]!
        }
        return labels
    }

    static func vbx(
        initialLabels: [Int],
        features: [[Double]],
        phi: [Double],
        config: LocalCommunity1Config
    ) -> (responsibilities: [[Double]], priors: [Double]) {
        let frames = features.count
        let dimension = phi.count
        let speakers = (initialLabels.max() ?? 0) + 1
        var gamma = Array(
            repeating: [Double](repeating: 0, count: speakers), count: frames
        )
        for frame in 0..<frames {
            let logits = (0..<speakers).map {
                $0 == initialLabels[frame] ? Double(config.initialSmoothing) : 0
            }
            gamma[frame] = softmax(logits)
        }
        var priors = [Double](repeating: 1 / Double(speakers), count: speakers)
        let fa = Double(config.fa)
        let fb = Double(config.fb)
        let ratio = fa / fb
        let sqrtPhi = phi.map(sqrt)
        let logConstant = Double(dimension) * log(2 * Double.pi)
        let rho = features.map { feature in
            zip(feature, sqrtPhi).map(*)
        }
        let frameConstant = features.map { feature in
            -0.5 * (feature.reduce(0) { $0 + $1 * $1 } + logConstant)
        }

        var previousELBO: Double?
        for _ in 0..<config.maxIterations {
            var speakerMass = [Double](repeating: 0, count: speakers)
            for frame in 0..<frames {
                for speaker in 0..<speakers {
                    speakerMass[speaker] += gamma[frame][speaker]
                }
            }

            var inverseL = Array(
                repeating: [Double](repeating: 0, count: dimension), count: speakers
            )
            var alpha = inverseL
            for speaker in 0..<speakers {
                for dim in 0..<dimension {
                    inverseL[speaker][dim] = 1 / (1 + ratio * speakerMass[speaker] * phi[dim])
                    var weighted = 0.0
                    for frame in 0..<frames {
                        weighted += gamma[frame][speaker] * rho[frame][dim]
                    }
                    alpha[speaker][dim] = ratio * inverseL[speaker][dim] * weighted
                }
            }

            var logProbability = Array(
                repeating: [Double](repeating: 0, count: speakers), count: frames
            )
            var logMarginal = [Double](repeating: 0, count: frames)
            for frame in 0..<frames {
                for speaker in 0..<speakers {
                    var first = 0.0
                    var second = 0.0
                    for dim in 0..<dimension {
                        first += rho[frame][dim] * alpha[speaker][dim]
                        second += (inverseL[speaker][dim]
                            + alpha[speaker][dim] * alpha[speaker][dim]) * phi[dim]
                    }
                    logProbability[frame][speaker] = fa
                        * (first - 0.5 * second + frameConstant[frame])
                        + log(priors[speaker] + 1e-8)
                }
                logMarginal[frame] = logSumExp(logProbability[frame])
                for speaker in 0..<speakers {
                    gamma[frame][speaker] = exp(
                        logProbability[frame][speaker] - logMarginal[frame]
                    )
                }
            }

            priors = [Double](repeating: 0, count: speakers)
            for frame in 0..<frames {
                for speaker in 0..<speakers {
                    priors[speaker] += gamma[frame][speaker]
                }
            }
            let priorTotal = priors.reduce(0, +)
            for speaker in priors.indices { priors[speaker] /= priorTotal }

            var regularization = 0.0
            for speaker in 0..<speakers {
                for dim in 0..<dimension {
                    regularization += log(inverseL[speaker][dim])
                        - inverseL[speaker][dim]
                        - alpha[speaker][dim] * alpha[speaker][dim] + 1
                }
            }
            let elbo = logMarginal.reduce(0, +) + fb * 0.5 * regularization
            if let previousELBO,
               elbo - previousELBO < Double(config.convergenceEpsilon) {
                break
            }
            previousELBO = elbo
        }
        return (gamma, priors)
    }

    private static func weightedCentroids(
        embeddings: [[Float]],
        responsibilities: [[Double]],
        retained: [Int]
    ) -> [[Float]] {
        retained.map { speaker in
            var centroid = [Double](repeating: 0, count: LocalCommunity1Config.embeddingDimension)
            var total = 0.0
            for frame in embeddings.indices {
                let weight = responsibilities[frame][speaker]
                total += weight
                for dimension in 0..<LocalCommunity1Config.embeddingDimension {
                    centroid[dimension] += weight * Double(embeddings[frame][dimension])
                }
            }
            return centroid.map { Float($0 / max(total, 1e-12)) }
        }
    }

    private static func assign(
        embeddings: [[[Float]]],
        segmentations: [[[Float]]],
        centroids: [[Float]],
        constrained: Bool
    ) -> [[Int]] {
        guard !centroids.isEmpty else {
            return Array(
                repeating: [Int](repeating: -2, count: LocalCommunity1Config.localSpeakers),
                count: embeddings.count
            )
        }

        return embeddings.indices.map { chunk in
            var scores = Array(
                repeating: [Double](repeating: 0, count: centroids.count),
                count: LocalCommunity1Config.localSpeakers
            )
            for speaker in 0..<LocalCommunity1Config.localSpeakers {
                for cluster in centroids.indices {
                    scores[speaker][cluster] = 2 - cosineDistance(
                        embeddings[chunk][speaker], centroids[cluster]
                    )
                }
            }
            let finiteMinimum = scores.flatMap { $0 }.filter(\.isFinite).min() ?? -1
            for speaker in 0..<LocalCommunity1Config.localSpeakers {
                if segmentations[chunk].allSatisfy({ $0[speaker] == 0 }) {
                    scores[speaker] = [Double](
                        repeating: finiteMinimum - 1, count: centroids.count
                    )
                }
                for cluster in centroids.indices where !scores[speaker][cluster].isFinite {
                    scores[speaker][cluster] = finiteMinimum
                }
            }
            if constrained {
                return constrainedArgmax(scores)
            }
            return scores.map { row in
                row.indices.max(by: { row[$0] < row[$1] }) ?? 0
            }
        }
    }

    /// Exact maximum-weight assignment for three local speakers.
    static func constrainedArgmax(_ scores: [[Double]]) -> [Int] {
        let speakers = scores.count
        let clusters = scores.first?.count ?? 0
        guard speakers > 0, clusters > 0 else { return [Int](repeating: -2, count: speakers) }
        let assignmentCount = min(speakers, clusters)
        var bestScore = -Double.infinity
        var best = [Int](repeating: -2, count: speakers)

        func search(
            speaker: Int,
            assigned: Int,
            used: Set<Int>,
            currentScore: Double,
            current: [Int]
        ) {
            if speaker == speakers {
                guard assigned == assignmentCount else { return }
                if currentScore > bestScore {
                    bestScore = currentScore
                    best = current
                }
                return
            }

            let remainingSpeakers = speakers - speaker
            if assigned + remainingSpeakers > assignmentCount {
                search(
                    speaker: speaker + 1,
                    assigned: assigned,
                    used: used,
                    currentScore: currentScore,
                    current: current
                )
            }
            guard assigned < assignmentCount else { return }
            for cluster in 0..<clusters where !used.contains(cluster) {
                var next = current
                next[speaker] = cluster
                var nextUsed = used
                nextUsed.insert(cluster)
                search(
                    speaker: speaker + 1,
                    assigned: assigned + 1,
                    used: nextUsed,
                    currentScore: currentScore + scores[speaker][cluster],
                    current: next
                )
            }
        }
        search(
            speaker: 0,
            assigned: 0,
            used: [],
            currentScore: 0,
            current: [Int](repeating: -2, count: speakers)
        )
        return best
    }

    private static func kMeansCentroids(_ embeddings: [[Float]], count: Int) -> [[Float]] {
        let normalized = embeddings.map { embedding -> [Double] in
            var value = embedding.map(Double.init)
            normalize(&value)
            return value
        }
        var centers = [normalized[0]]
        while centers.count < count {
            let next = normalized.indices.max { left, right in
                nearestSquaredDistance(normalized[left], centers)
                    < nearestSquaredDistance(normalized[right], centers)
            }!
            centers.append(normalized[next])
        }

        var labels = [Int](repeating: 0, count: embeddings.count)
        for _ in 0..<100 {
            let nextLabels = normalized.map { point in
                centers.indices.min(by: {
                    squaredDistance(point, centers[$0]) < squaredDistance(point, centers[$1])
                })!
            }
            if nextLabels == labels { break }
            labels = nextLabels
            for cluster in 0..<count {
                let members = normalized.indices.filter { labels[$0] == cluster }
                guard !members.isEmpty else { continue }
                for dimension in centers[cluster].indices {
                    centers[cluster][dimension] = members.reduce(0) {
                        $0 + normalized[$1][dimension]
                    } / Double(members.count)
                }
            }
        }

        return (0..<count).map { cluster in
            let members = embeddings.indices.filter { labels[$0] == cluster }
            guard !members.isEmpty else { return embeddings[cluster % embeddings.count] }
            return (0..<LocalCommunity1Config.embeddingDimension).map { dimension in
                members.reduce(Float(0)) { $0 + embeddings[$1][dimension] }
                    / Float(members.count)
            }
        }
    }

    private static func softmax(_ values: [Double]) -> [Double] {
        let maximum = values.max() ?? 0
        let exponentials = values.map { exp($0 - maximum) }
        let total = exponentials.reduce(0, +)
        return exponentials.map { $0 / total }
    }

    private static func logSumExp(_ values: [Double]) -> Double {
        let maximum = values.max() ?? 0
        return maximum + log(values.reduce(0) { $0 + exp($1 - maximum) })
    }

    private static func normalize(_ vector: inout [Double]) {
        let norm = sqrt(vector.reduce(0) { $0 + $1 * $1 })
        guard norm > 0 else { return }
        for index in vector.indices { vector[index] /= norm }
    }

    private static func squaredDistance(_ left: [Double], _ right: [Double]) -> Double {
        zip(left, right).reduce(0) { result, pair in
            let difference = pair.0 - pair.1
            return result + difference * difference
        }
    }

    private static func nearestSquaredDistance(
        _ point: [Double], _ centers: [[Double]]
    ) -> Double {
        centers.map { squaredDistance(point, $0) }.min() ?? .infinity
    }

    private static func cosineDistance(_ left: [Float], _ right: [Float]) -> Double {
        var dot = 0.0
        var leftNorm = 0.0
        var rightNorm = 0.0
        for index in 0..<min(left.count, right.count) {
            let a = Double(left[index])
            let b = Double(right[index])
            dot += a * b
            leftNorm += a * a
            rightNorm += b * b
        }
        let denominator = sqrt(leftNorm * rightNorm)
        guard denominator > 0 else { return .nan }
        return 1 - dot / denominator
    }
}
#endif
