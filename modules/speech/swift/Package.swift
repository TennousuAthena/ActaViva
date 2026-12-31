// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Speech",
    // speech-swift's own minimum.
    platforms: [.macOS("15.0")],
    products: [.library(name: "Speech", type: .dynamic, targets: ["Speech"])],
    dependencies: [
        // speech-swift (Apache-2.0) at the commit the speech CLI on this Mac
        // was built from (~/.agents/tools/speech-swift), and MLX at the
        // version that build resolved.
        .package(url: "https://github.com/soniqo/speech-swift", revision: "1318a06ac39b401b565f8877d48408e49c8f0c41"),
        .package(url: "https://github.com/ml-explore/mlx-swift", exact: "0.31.6"),
    ],
    targets: [
        .target(name: "Speech", dependencies: [
            .product(name: "AudioCommon", package: "speech-swift"),
            .product(name: "SpeechVAD", package: "speech-swift"),
            .product(name: "Qwen3ASR", package: "speech-swift"),
            .product(name: "MLX", package: "mlx-swift"),
        ]),
        .testTarget(name: "SpeechTests", dependencies: ["Speech"]),
    ],
    swiftLanguageModes: [.v5]
)
