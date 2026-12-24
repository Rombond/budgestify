// swift-tools-version: 6.2
// Development tools only, never linked into the app. `make generate-ios` runs them.
import PackageDescription

let package = Package(
    name: "Tools",
    platforms: [.macOS(.v15)],
    dependencies: [
        .package(url: "https://github.com/apple/swift-openapi-generator", exact: "1.14.4"),
        .package(url: "https://github.com/jpsim/Yams", "4.0.0"..<"7.0.0"),
    ],
    targets: [
        .executableTarget(name: "prepare-spec", dependencies: ["Yams"]),
        .executableTarget(name: "string-catalog"),
    ]
)
