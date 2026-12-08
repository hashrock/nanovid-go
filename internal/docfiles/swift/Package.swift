// swift-tools-version: 6.0
import PackageDescription

// iOS だけ。macOS では MyGo のダイアログがそのままファイルを開けるので要らない。
let package = Package(
    name: "Docfiles",
    platforms: [.iOS(.v17)],
    products: [.library(name: "Docfiles", type: .dynamic, targets: ["Docfiles"])],
    dependencies: [],
    targets: [
        .target(name: "Docfiles"),
    ],
    swiftLanguageModes: [.v5]
)
