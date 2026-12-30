// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Apple",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Apple", type: .dynamic, targets: ["Apple"])],
    dependencies: [],
    targets: [
        .target(name: "Apple"),
    ],
    swiftLanguageModes: [.v5]
)
