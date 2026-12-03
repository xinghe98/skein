// swift-tools-version: 5.10
import PackageDescription

let package = Package(
    name: "SkeinIOS",
    defaultLocalization: "en",
    platforms: [
        .iOS(.v17)
    ],
    products: [
        .library(
            name: "SkeinIOS",
            targets: ["SkeinIOS"]
        )
    ],
    targets: [
        .target(
            name: "SkeinIOS",
            path: "Sources/SkeinIOS",
            resources: [
                .process("Resources")
            ]
        ),
        .testTarget(
            name: "SkeinIOSTests",
            dependencies: ["SkeinIOS"],
            path: "Tests/SkeinIOSTests"
        )
    ]
)
