// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Applescript",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Applescript", type: .dynamic, targets: ["Applescript"])],
    dependencies: [],
    targets: [
        .target(name: "Applescript"),
    ],
    swiftLanguageModes: [.v5]
)
