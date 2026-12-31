import Foundation
import XCTest
@testable import Speech

// Exact verbatim reference implementation from speech-swift 1318a06
// (Sources/SpeechVAD/Community1Clustering.swift) kept in tests as an oracle
// to verify bit-for-bit identical labels across thousands of inputs.
private enum ReferenceCentroidLinkage {
    private struct Candidate {
        let squaredDistance: Double
        let left: Int
        let right: Int

        static func orderedBefore(_ lhs: Candidate, _ rhs: Candidate) -> Bool {
            if lhs.squaredDistance != rhs.squaredDistance {
                return lhs.squaredDistance < rhs.squaredDistance
            }
            if lhs.left != rhs.left { return lhs.left < rhs.left }
            return lhs.right < rhs.right
        }
    }

    private struct Heap {
        private var storage = [Candidate]()

        mutating func reserveCapacity(_ capacity: Int) {
            storage.reserveCapacity(capacity)
        }

        mutating func push(_ candidate: Candidate) {
            storage.append(candidate)
            var child = storage.count - 1
            while child > 0 {
                let parent = (child - 1) / 2
                guard Candidate.orderedBefore(storage[child], storage[parent]) else { break }
                storage.swapAt(child, parent)
                child = parent
            }
        }

        mutating func pop() -> Candidate? {
            guard !storage.isEmpty else { return nil }
            if storage.count == 1 { return storage.removeLast() }
            let result = storage[0]
            storage[0] = storage.removeLast()
            var parent = 0
            while true {
                let left = parent * 2 + 1
                guard left < storage.count else { break }
                let right = left + 1
                let child: Int
                if right < storage.count, Candidate.orderedBefore(storage[right], storage[left]) {
                    child = right
                } else {
                    child = left
                }
                guard Candidate.orderedBefore(storage[child], storage[parent]) else { break }
                storage.swapAt(parent, child)
                parent = child
            }
            return result
        }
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

    static func labels(_ embeddings: [[Float]], threshold: Float) -> [Int] {
        guard embeddings.count > 1 else { return [0] }

        let count = embeddings.count
        let nodeCount = 2 * count - 1
        let normalized = embeddings.map { embedding -> [Double] in
            var value = embedding.map(Double.init)
            normalize(&value)
            return value
        }
        var sizes = [Int](repeating: 0, count: nodeCount)
        for index in 0..<count { sizes[index] = 1 }
        var maximumSubtreeDistanceSquared = [Double](repeating: 0, count: nodeCount)
        var representative = Array(repeating: 0, count: nodeCount)
        for index in 0..<count { representative[index] = index }
        var active = [Bool](repeating: false, count: nodeCount)
        for index in 0..<count { active[index] = true }

        var distances = [Double](repeating: .infinity, count: nodeCount * nodeCount)
        func distanceIndex(_ left: Int, _ right: Int) -> Int { left * nodeCount + right }
        func setDistance(_ value: Double, _ left: Int, _ right: Int) {
            distances[distanceIndex(left, right)] = value
            distances[distanceIndex(right, left)] = value
        }

        var candidates = Heap()
        candidates.reserveCapacity(count * (count - 1) / 2)
        for left in 0..<(count - 1) {
            for right in (left + 1)..<count {
                let distance = squaredDistance(normalized[left], normalized[right])
                setDistance(distance, left, right)
                candidates.push(.init(squaredDistance: distance, left: left, right: right))
            }
        }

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

        for mergeIndex in 0..<(count - 1) {
            var best: Candidate?
            while let candidate = candidates.pop() {
                if active[candidate.left], active[candidate.right] {
                    best = candidate
                    break
                }
            }
            guard let best else { break }
            let bestLeft = best.left
            let bestRight = best.right

            let merged = count + mergeIndex
            let leftSize = Double(sizes[bestLeft])
            let rightSize = Double(sizes[bestRight])
            let total = leftSize + rightSize
            sizes[merged] = Int(total)
            representative[merged] = representative[bestLeft]
            maximumSubtreeDistanceSquared[merged] = max(
                best.squaredDistance,
                max(
                    maximumSubtreeDistanceSquared[bestLeft],
                    maximumSubtreeDistanceSquared[bestRight]
                )
            )
            if maximumSubtreeDistanceSquared[merged] <= Double(threshold) * Double(threshold) {
                unite(representative[bestLeft], representative[bestRight], &parent)
            }

            for other in 0..<merged where active[other] && other != bestLeft && other != bestRight {
                let leftDistance = distances[distanceIndex(bestLeft, other)]
                let rightDistance = distances[distanceIndex(bestRight, other)]
                let mergedDistance = max(
                    0,
                    leftSize / total * leftDistance
                        + rightSize / total * rightDistance
                        - leftSize * rightSize / (total * total) * best.squaredDistance
                )
                setDistance(mergedDistance, merged, other)
                candidates.push(.init(
                    squaredDistance: mergedDistance,
                    left: min(merged, other),
                    right: max(merged, other)
                ))
            }
            active[bestLeft] = false
            active[bestRight] = false
            active[merged] = true
        }

        var compact = [Int: Int]()
        var labels = [Int](repeating: 0, count: count)
        for index in 0..<count {
            let rep = root(index, &parent)
            if compact[rep] == nil { compact[rep] = compact.count }
            labels[index] = compact[rep]!
        }
        return labels
    }
}

private struct SplitMix64 {
    var state: UInt64
    mutating func next() -> UInt64 {
        state &+= 0x9e37_79b9_7f4a_7c15
        var z = state
        z = (z ^ (z >> 30)) &* 0xbf58_476d_1ce4_e5b9
        z = (z ^ (z >> 27)) &* 0x94d0_49bb_1331_11eb
        return z ^ (z >> 31)
    }
    mutating func nextFloat() -> Float {
        let u = Double(next() >> 11) * (1.0 / Double(1 << 53))
        return Float(u * 2.0 - 1.0)
    }
    mutating func nextInt(_ upper: Int) -> Int {
        Int(next() % UInt64(upper))
    }
}

final class Community1ClusteringTests: XCTestCase {
    private func assertEquivalent(_ embeddings: [[Float]], threshold: Float, label: String, file: StaticString = #filePath, line: UInt = #line) {
        let expected = ReferenceCentroidLinkage.labels(embeddings, threshold: threshold)
        let actual = LocalCommunity1Clustering.centroidLinkageLabels(embeddings, threshold: threshold)
        XCTAssertEqual(actual, expected, "mismatch on \(label) (n=\(embeddings.count), th=\(threshold))", file: file, line: line)
    }

    func testCentroidLinkageEquivalenceAcrossThousandsOfCases() {
        var rng = SplitMix64(state: 0x1318_a06a_c39b_401b)
        var casesChecked = 0
        let thresholds: [Float] = [0.0, 0.25, 0.6, 0.9, 1.2, 1.5, 2.0]

        // 1. Small sizes 1..25 across all edge distributions
        for n in 1...25 {
            // All identical non-zero vectors
            let same = Array(repeating: [Float](repeating: 1.0, count: 8), count: n)
            for th in [Float(0.0), 0.6, 2.0] {
                assertEquivalent(same, threshold: th, label: "all_identical_\(n)")
                casesChecked += 1
            }

            // All zero vectors
            let zeros = Array(repeating: [Float](repeating: 0.0, count: 8), count: n)
            for th in [Float(0.0), 0.6] {
                assertEquivalent(zeros, threshold: th, label: "all_zeros_\(n)")
                casesChecked += 1
            }

            // Mixed zero + unit + negative collinear vectors
            var collinear = [[Float]]()
            for i in 0..<n {
                switch i % 4 {
                case 0: collinear.append([0, 0, 0, 0])
                case 1: collinear.append([Float(i + 1), 0, 0, 0])
                case 2: collinear.append([Float(-(i + 1)), 0, 0, 0])
                default: collinear.append([0, Float(i + 1), 0, 0])
                }
            }
            for th in [Float(0.0), 0.6, 1.0, 1.5] {
                assertEquivalent(collinear, threshold: th, label: "collinear_zero_\(n)")
                casesChecked += 1
            }
        }

        // 2. Classic UPGMC centroid distance inversions (triangle / kite / star
        // configurations where the midpoint of two merged points lies strictly
        // closer to a third point than the merge distance itself).
        for trial in 0..<500 {
            let dim = [2, 3, 4, 8, 32][trial % 5]
            let n = 3 + (trial % 40)
            var vecs = [[Float]]()
            // Build pairs separated by angle ~70-110 deg whose midpoint is near another point.
            let baseAngle = Double(trial) * 0.13
            for i in 0..<n {
                var v = [Float](repeating: 0, count: dim)
                switch i % 5 {
                case 0:
                    v[0] = Float(cos(baseAngle + 0.52))
                    v[1] = Float(sin(baseAngle + 0.52))
                case 1:
                    v[0] = Float(cos(baseAngle - 0.52))
                    v[1] = Float(sin(baseAngle - 0.52))
                case 2:
                    // Lies near the midpoint of 0 and 1, causing strong centroid inversion
                    v[0] = Float(cos(baseAngle))
                    v[1] = Float(sin(baseAngle))
                    if dim > 2 { v[2] = 0.25 + 0.05 * Float(i % 3) }
                case 3:
                    v[0] = Float(cos(baseAngle + 0.50))
                    v[1] = Float(sin(baseAngle + 0.50))
                    if dim > 2 { v[2] = -0.15 }
                default:
                    for k in 0..<dim { v[k] = rng.nextFloat() }
                }
                vecs.append(v)
            }
            let th = thresholds[trial % thresholds.count]
            assertEquivalent(vecs, threshold: th, label: "inversion_\(trial)")
            casesChecked += 1
        }

        // 3. Heavy duplicates & quantized grids (forcing massive exact distance ties)
        for trial in 0..<800 {
            let dim = [4, 8, 16][trial % 3]
            let n = 2 + (trial % 60)
            let vocab = 1 + (trial % 6)
            var pool = [[Float]]()
            for _ in 0..<vocab {
                var v = [Float](repeating: 0, count: dim)
                for k in 0..<dim { v[k] = Float(rng.nextInt(3) - 1) } // {-1, 0, 1}
                pool.append(v)
            }
            var vecs = [[Float]]()
            for _ in 0..<n {
                vecs.append(pool[rng.nextInt(vocab)])
            }
            let th = thresholds[trial % thresholds.count]
            assertEquivalent(vecs, threshold: th, label: "duplicates_\(trial)")
            casesChecked += 1
        }

        // 4. Random embeddings across sizes 2..80 and clustered speaker-like mixtures
        for trial in 0..<1500 {
            let dim = [3, 8, 32, 64][trial % 4]
            let n = 2 + (trial % 75)
            let numCenters = 1 + (trial % 7)
            var centers = [[Float]]()
            for _ in 0..<numCenters {
                centers.append((0..<dim).map { _ in rng.nextFloat() })
            }
            let noise: Float = [0.0, 0.05, 0.25, 0.8][trial % 4]
            var vecs = [[Float]]()
            for _ in 0..<n {
                let c = centers[rng.nextInt(numCenters)]
                vecs.append((0..<dim).map { c[$0] + noise * rng.nextFloat() })
            }
            let th = thresholds[trial % thresholds.count]
            assertEquivalent(vecs, threshold: th, label: "random_\(trial)")
            casesChecked += 1
        }

        // 5. Larger sizes (120..300) in full 256-D speaker embedding space
        for (idx, n) in [120, 180, 250, 300].enumerated() {
            let dim = 256
            let numSpeakers = 2 + idx * 2
            var centers = [[Float]]()
            for _ in 0..<numSpeakers {
                centers.append((0..<dim).map { _ in rng.nextFloat() })
            }
            var vecs = [[Float]]()
            for i in 0..<n {
                if i % 37 == 0 {
                    // Sprinkle occasional duplicates & zero vectors
                    vecs.append(i % 74 == 0 ? [Float](repeating: 0, count: dim) : centers[0])
                } else {
                    let c = centers[i % numSpeakers]
                    vecs.append((0..<dim).map { c[$0] + 0.3 * rng.nextFloat() })
                }
            }
            assertEquivalent(vecs, threshold: 0.6, label: "large256_\(n)")
            casesChecked += 1
        }

        XCTAssertGreaterThanOrEqual(casesChecked, 3000)
    }

    func testExplicitCentroidInversionAndSlotOrderTieBreaking() {
        // Explicit 2D/3D kite & triangle inversion geometries:
        // Points A and B at +/- 60 deg have squared distance = 1.0, midpoint at
        // radius 0.5 along 0 deg; point C near 0 deg has squared distance to
        // A and B > 1.0, but after A & B merge their centroid is strictly closer
        // to C than 1.0 (centroid distance inversion!).
        var inversionObserved = 0
        var rng = SplitMix64(state: 0xdead_beef_cafe_1234)
        for trial in 0..<200 {
            let angle = 0.95 + 0.002 * Double(trial % 50) // ~54..60 deg
            let c: [Float] = [1, 0, 0]
            let a: [Float] = [Float(cos(angle)), Float(sin(angle)), 0]
            let b: [Float] = [Float(cos(angle)), Float(-sin(angle)), 0]
            // Put C at various slot positions (before, between, after A and B)
            // plus duplicates and extra points so merged nodes sit in lower slots
            // than older unmerged nodes (testing nodeId vs slot ordering ties).
            var vecs: [[Float]]
            switch trial % 4 {
            case 0: vecs = [c, a, b, a, b, c]
            case 1: vecs = [a, c, b, c, a, b]
            case 2: vecs = [a, b, c, [Float(cos(angle)), Float(sin(angle)), 0.01], [Float(cos(angle)), Float(-sin(angle)), -0.01], c]
            default:
                vecs = [a, b, c]
                for _ in 0..<(3 + trial % 12) {
                    vecs.append([Float(cos(angle * 0.5)) + 0.2 * rng.nextFloat(), 0.2 * rng.nextFloat(), 0.2 * rng.nextFloat()])
                }
            }
            // Verify inversion actually happens on the canonical (a, b, c) triple:
            // d(a,b)^2 = 4*sin^2(angle); d(mid(a,b), c)^2 = (1 - cos(angle))^2 < d(a,b)^2 for angle in (60 deg? wait:
            // (1-cos)^2 = 4*sin^4(angle/2), while 4*sin^2(angle) = 16*sin^2(a/2)*cos^2(a/2),
            // so for angle < ~104 deg, midpoint of A&B is STRICTLY closer to C than A is to B!
            let dAB = 4 * sin(angle) * sin(angle)
            let dMidC = (1 - cos(angle)) * (1 - cos(angle))
            if dMidC < dAB { inversionObserved += 1 }
            for th in [Float(0.0), 0.5, 0.6, 0.9, 1.0, 1.2, 1.5] {
                assertEquivalent(vecs, threshold: th, label: "explicit_inversion_\(trial)")
            }
        }
        XCTAssertEqual(inversionObserved, 200)
    }
}
