// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "Toroid",
    platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(
            name: "ToroidApp",
            dependencies: ["ToroidCore"],
            path: "Sources/ToroidApp"
        ),
        .target(name: "ToroidCore", path: "Sources/ToroidCore"),
    ]
)
