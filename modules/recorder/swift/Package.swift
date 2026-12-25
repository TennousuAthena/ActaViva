// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Recorder",
    platforms: [.macOS(.v14)],
    products: [.library(name: "Recorder", type: .dynamic, targets: ["Recorder"])],
    dependencies: [],
    targets: [
        .target(name: "Recorder"),
    ],
    swiftLanguageModes: [.v5]
)
