// swift-tools-version:5.9
// Native macOS picker for cliptui: a floating, blurred panel over the
// same history the Go daemon records. All data handling goes through the
// `cliptui` binary's subcommands (list, pin, delete, config, run-action);
// this package is only the UI. Build with ./build.sh.
import PackageDescription

let package = Package(
    name: "CliptuiPanel",
    platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(name: "CliptuiPanel", path: "Sources/CliptuiPanel")
    ]
)
