// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Media",
    platforms: [.macOS(.v14)],
    products: [.library(name: "Media", type: .dynamic, targets: ["Media"])],
    dependencies: [],
    targets: [
        .target(name: "Media"),
    ],
    swiftLanguageModes: [.v5]
)
