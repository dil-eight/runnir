# Building and testing

Requirements: macOS 15 or newer, Xcode 27 or newer for the current checked-in project settings, Swift 6, Go 1.27+ (Xcode builds and bundles the helper; CGO is disabled). The app targets macOS 15+ for modern SwiftUI and Observation APIs and the grpc-swift 2 client (see [ADR 0004](../architecture/ipc.md)).

Core checks (from `core/`): `go test ./...`, `go vet ./...`, `go build ./...`.
Run `go run ./cmd/runnir version` for product/IPC version metadata.
`runnir rpc` and `runnir serve` are desktop IPC; `runnir mcp` is the MCP server for the values of local runs. See [Core gRPC API](../architecture/grpc-api.md) and [MCP](../architecture/mcp.md).

Build:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' build
```

Run unit tests:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' test -only-testing:RunnirTests
```

A build made without a tag is Runnir Dev (`com.runnir.app.dev`, B47): its own app beside an installed release, with its own data, sign-in and Core. Xcode signs a Debug build only ad hoc, by the linker, with the identifier `Runnir`: Keychain asks for the login password again after every build, and macOS refuses notifications to it. With a code signing identity in your keychain, write its SHA-1 to `~/.config/runnir/dev-signing-identity` (never into the repository); the scheme's build post-action then signs each dev build with it (`scripts/sign-dev-build.sh`), and both go away:

```bash
security find-identity -v -p codesigning
mkdir -p ~/.config/runnir && echo SHA-1 > ~/.config/runnir/dev-signing-identity
```

With a Developer ID identity and the Developer ID provisioning profile of `com.runnir.app.dev` saved as `~/.config/runnir/dev.provisionprofile`, the build also embeds the profile and keeps its Keychain items in the data protection keychain, so Keychain asks for no password at all.

Without an identity, sign a Debug build ad hoc with its bundle identifier to try notifications:

```bash
codesign --force --sign - --identifier com.runnir.app.dev path/to/Runnir.app
```

Run static analyzer:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' analyze
```
