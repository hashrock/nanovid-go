// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Macav",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Macav", type: .dynamic, targets: ["Macav"])],
    dependencies: [],
    targets: [
        .target(name: "Macav"),
    ],
    swiftLanguageModes: [.v5]
)
