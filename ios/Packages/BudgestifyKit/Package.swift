// swift-tools-version: 6.4
import PackageDescription

/// As the app's targets do ("approachable concurrency").
let concurrency: [SwiftSetting] = [
    .enableUpcomingFeature("NonisolatedNonsendingByDefault"), .enableUpcomingFeature("InferIsolatedConformances"),
]

let package = Package(
    name: "BudgestifyKit",
    platforms: [.iOS(.v27), .macOS(.v27)],
    products: [
        .library(name: "BudgestifyKit", targets: ["BudgestifyValues", "BudgestifyAPI", "BudgestifyCore"])
    ],
    dependencies: [
        .package(url: "https://github.com/apple/swift-openapi-runtime", from: "1.13.4"),
        .package(url: "https://github.com/apple/swift-openapi-urlsession", from: "1.4.0"),
    ],
    targets: [
        // Money and civil dates: the only place that does arithmetic on amounts (ADR 0001).
        .target(name: "BudgestifyValues"),
        // Generated from api/openapi.yaml by `make generate-ios`: never edit it by hand.
        .target(
            name: "BudgestifyAPI",
            dependencies: ["BudgestifyValues", .product(name: "OpenAPIRuntime", package: "swift-openapi-runtime")]
        ),
        // The session, the calls to the server, the last known answers and the entries waiting to be sent.
        .target(
            name: "BudgestifyCore",
            dependencies: [
                "BudgestifyAPI",
                "BudgestifyValues",
                .product(name: "OpenAPIRuntime", package: "swift-openapi-runtime"),
                .product(name: "OpenAPIURLSession", package: "swift-openapi-urlsession"),
            ],
            swiftSettings: concurrency
        ),
        .testTarget(name: "BudgestifyValuesTests", dependencies: ["BudgestifyValues"]),
        .testTarget(
            name: "BudgestifyCoreTests",
            dependencies: ["BudgestifyCore", .product(name: "OpenAPIRuntime", package: "swift-openapi-runtime")],
            swiftSettings: concurrency
        ),
    ]
)
