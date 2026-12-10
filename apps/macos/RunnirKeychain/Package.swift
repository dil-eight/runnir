// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "RunnirKeychain",
    platforms: [.macOS(.v14)],
    targets: [
        .target(name: "KeychainHelper"),
        .executableTarget(name: "RunnirKeychain", dependencies: ["KeychainHelper"]),
        .testTarget(name: "KeychainHelperTests", dependencies: ["KeychainHelper"]),
    ]
)
