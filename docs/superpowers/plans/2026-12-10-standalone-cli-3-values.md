# Runnir CLI, Part 3: Saved Values, The Keychain Helper And More Token Sources — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Without Runnir.app, `runnir values list|set`, `runnir local start` and `runnir mcp --standalone` read and save the same values of local runs as the app, in the same Keychain items; the CLI takes the app's GitHub sign-in as a token source; Enterprise servers work standalone.

**Architecture:** A small Swift tool in a bundle of its own, `RunnirKeychain.app`, reads and writes generic passwords in a Keychain access group the app shares with it. It answers one JSON request per run on stdin and stdout, only to a parent signed by its own team. The Core gets a `keychain` client for it and a `valuesets` package that computes what `runnir_list_value_sets` shows, as the app's Secrets and Variables pane does; `headless.App` answers `RunValues`, `List` and `Set` through them. The app moves its values and sign-ins into the shared group.

**Tech Stack:** Go (the version in `core/go.mod`), `CGO_ENABLED=0`, standard library only; Swift 6 with Foundation and Security for the helper, as a Swift package (`swift build`, `swift test`); the app's Swift 6 code.

**Spec:** [2026-12-08-standalone-cli-design.md](../specs/2026-12-08-standalone-cli-design.md), pull request 3 of its four. Parts 1 and 2 are merged ([part 1](2026-12-08-standalone-cli-1-commands.md), [part 2](2026-12-09-standalone-cli-2-local-runs.md)).

## Decisions This Plan Adds To The Spec

Task 10 writes them into the spec and ADR 0009.

| Question | Decision |
| --- | --- |
| How the helper is built | A Swift package, `apps/macos/RunnirKeychain` (library `KeychainHelper`, executable `RunnirKeychain`), not a target of `Runnir.xcodeproj`. `scripts/build-keychain-helper.sh` builds it and assembles the bundle (`Info.plist`, the profile, the signature). `swift test` runs its tests. The Xcode project stays as it is |
| What the helper does | Only generic passwords of its own build's services (`com.runnir.app.run-values.*` and `com.runnir.app.github`, with `.dev` or `.local` for those builds) in the shared group. Five requests: `hello`, `accounts`, `read`, `write`, `delete`. The naming of services and accounts is the Core's; the helper checks only the prefix |
| The parent check | The parent's pid (`getppid`), not an audit token: a pipe gives no audit token of the other end. The helper refuses a parent that is `launchd` (pid 1, the parent went away) and checks `getppid()` again after the signature check. The parent must be signed by the helper's own team, which the helper reads from its own signature, never from the repository |
| The shared group | `<team>.com.runnir.shared`, `.dev` and `.local` for those builds. The team is read at run time from the program's own application identifier, never written into the repository. Task 1 checks that the existing Developer ID profiles allow it (their `keychain-access-groups` is `<team>.*`); only if not are they issued again |
| What moves into the shared group | The values of local runs and the sign-ins (github.com and Enterprise). Items in the app's old group are left where they are and not read: the user saves values and signs in again (AGENTS.md: no migrations before v1.0.0). Builds without a profile (ad hoc, CI) keep the file-based keychain and share nothing |
| Value sets without the app | `core/internal/valuesets`: the rules of `WorkspaceValuesModel.rebuild()` (saved, from the Repository, missing, not needed; stale environments) in Go. The app keeps its Swift model for the window. One JSON fixture, `contracts/fixtures/value-sets.json`, is checked by a Go test and a Swift test, so the two cannot drift |
| Saving without the app | `runnir values set` asks in the terminal with the names (never a value) and the set; `--yes` answers yes. `runnir mcp --standalone --allow-values` saves without asking; without it the standalone MCP server refuses. The background Core refuses: nobody can be asked |
| The app's sign-in as a token source | Last, after `gh`. Only an access token that has not expired; the CLI never renews one, because renewing rotates the refresh token the app holds. An expired one is skipped with a sentence: open Runnir to renew it |
| Enterprise servers standalone | The server is the host of the working tree's `origin` when it is not github.com. Its token: `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`, `gh auth token --hostname HOST`, then the app's sign-in for that server. Its API URL and id come from the app's `github-servers.json` in the data folder when the app added the server, otherwise `https://HOST/api/v3` and an id derived from the host |
| A CLI that is not signed by the team | The helper refuses it, and `doctor` says so. A dev build of `runnir` is signed with the developer's identity by `scripts/sign-binary.sh` to use saved values |
| Linux, Windows, unsigned macOS builds | No helper: `values list` shows the names the workflows read without saved values, `values set` is refused with a sentence that names `--secret-file`, `--var-file`, `--secret` and `--var` |

## Global Constraints

- Pure Go, no new modules. `CGO_ENABLED=0 go build ./...` must pass for `darwin`, `linux` and `windows` (`GOOS=windows go vet ./...` before pushing; tests that start a helper carry `//go:build !windows`).
- The helper uses Foundation and Security only; no package dependencies.
- A value of a secret is never written to a log, a diagnostics line, an error message, a test's failure message or a file. Tool log lines and the helper's diagnostics name values only by name.
- The CLI never stores a GitHub token and never prints one. The background Core gets none and reads none from the helper.
- Never write the Apple Team ID, a certificate SHA-1 or the team's name into repository files: scripts read them from `APPLE_TEAM_ID`, the profile or the signature; tests use made-up values.
- Creating App IDs and profiles in the Apple Developer portal is the user's step (Task 1). Ask before doing any of it for them.
- Exit codes: 0 success, 1 a refusal or failure, 2 wrong arguments.
- No backward compatibility before v1.0.0 (AGENTS.md): the proto, the bridge, Keychain items and file formats change in place, without migrations.
- In the app: Runnir's own dialogs and dropdowns only (`DropdownTests`); this plan adds no new UI.
- From `core/`: `go test ./...`, `go vet ./...`, `go build ./...` before every commit that touches Go. From `apps/macos/RunnirKeychain`: `swift test` before every commit that touches the helper. For app tasks, from the repository root: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/cli3 build` and the same with `test -only-testing:RunnirTests`. Never build into the folder of a running Runnir Dev. Sign a build with `scripts/sign-dev-build.sh` before launching it.
- Commits: signed, subject prefixes `Core:`, `App:`, `Contracts:`, `Docs:`, `Scripts:`, no AI attribution lines anywhere.
- Branch `dilbarov/cli-values`. One pull request for this plan; review fixes go into it.

## File Structure

| File | Responsibility |
| --- | --- |
| `apps/macos/RunnirKeychain/Package.swift` (new) | The helper's package: library `KeychainHelper`, executable `RunnirKeychain`, tests |
| `apps/macos/RunnirKeychain/Sources/KeychainHelper/Protocol.swift` (new) | Requests and answers, decoding with limits |
| `apps/macos/RunnirKeychain/Sources/KeychainHelper/Store.swift` (new) | The generic password operations in the shared group, behind a protocol |
| `apps/macos/RunnirKeychain/Sources/KeychainHelper/Parent.swift` (new) | The parent's signature check |
| `apps/macos/RunnirKeychain/Sources/KeychainHelper/Helper.swift` (new) | One request: check the parent, the prefix, answer |
| `apps/macos/RunnirKeychain/Sources/RunnirKeychain/main.swift` (new) | Reads stdin, writes stdout, exits |
| `apps/macos/RunnirKeychain/Tests/KeychainHelperTests/*.swift` (new) | The protocol and the refusals against a fake store and a fake parent |
| `apps/macos/RunnirKeychain/Info.plist` (new) | The bundle's identifier (`com.runnir.cli`, filled by the script) |
| `scripts/build-keychain-helper.sh` (new) | Builds the package and assembles and signs `RunnirKeychain.app` with its profile |
| `scripts/embed-profile.sh` | Adds the shared group to the entitlements it writes |
| `apps/macos/Runnir/Core/Security/GenericPassword.swift` | Items in the shared group when the build has one |
| `apps/macos/Runnir/Core/Security/SharedKeychainGroup.swift` (new) | The shared group's name from the build's own application identifier |
| `apps/macos/RunnirTests/ValueSetsFixtureTests.swift` (new) | The Swift side of the value sets fixture |
| `contracts/fixtures/value-sets.json` (new) | Workflows, saved names and the sets they give, for both runtimes |
| `core/internal/keychain/client.go` (new) | Finding and calling the helper |
| `core/internal/keychain/values.go` (new) | Services and accounts of values; a `values` store on the client |
| `core/internal/keychain/signin.go` (new) | Reading the app's sign-ins |
| `core/internal/valuesets/sets.go` (new) | What `runnir_list_value_sets` shows, from workflows, environments and saved names |
| `core/internal/headless/app.go`, `values.go` (new) | `RunValues`, `List`, `Set` through a store; the question before saving |
| `core/internal/server/standalone.go` | `Workflows`, `Environments`, `SetGitHubServerToken` for the headless app and the CLI |
| `core/internal/github/clitoken.go` | Enterprise sources and the app's sign-in |
| `core/internal/cli/commands.go`, `values.go` (new), `connect.go`, `doctor.go` | `runnir values`, the store and the token sources, `doctor`'s helper line |
| `core/cmd/runnir/main.go` | `mcp --allow-values` |
| `docs/decisions/0009-standalone-cli.md`, spec, `docs/architecture/mcp.md`, `docs/product/implementation-status.md` | What was built and what was tried |

---

### Task 1: The portal and the assumption the spec names first

This task decides whether the rest can be built as designed. The spec: "That a helper bundle in a formula's prefix keeps its profile-backed entitlements when started by a symlinked `runnir` is an assumption to check first in step 3; if it fails, the macOS CLI ships as a cask instead." Stop and ask the user when a check fails.

**Files:**
- Create: `apps/macos/RunnirKeychain/Package.swift`, `apps/macos/RunnirKeychain/Sources/RunnirKeychain/main.swift` (a spike, replaced in Task 2), `apps/macos/RunnirKeychain/Info.plist`, `scripts/build-keychain-helper.sh`

**Interfaces:**
- Produces: `scripts/build-keychain-helper.sh BUILD OUT_DIR` with `BUILD` one of `release`, `local`, `dev`; it writes `OUT_DIR/RunnirKeychain.app`. Signing identity from `RUNNIR_SIGNING_IDENTITY` (a SHA-1) or `~/.config/runnir/dev-signing-identity`; profile from `RUNNIR_CLI_PROFILE` or `~/.config/runnir/cli-<BUILD>.provisionprofile`.

- [ ] **Step 1: Ask the user for the portal step**

The user (or Claude in the user's Chrome, only on the user's explicit yes, as on 2026-11-04) registers three App IDs and three Developer ID profiles with the Developer ID G2 certificate:

| App ID | Profile name | File on the Mac |
| --- | --- | --- |
| `com.runnir.cli` | Runnir CLI | `~/.config/runnir/cli-release.provisionprofile` |
| `com.runnir.cli.local` | Runnir CLI Local | `~/.config/runnir/cli-local.provisionprofile` |
| `com.runnir.cli.dev` | Runnir CLI Dev | `~/.config/runnir/cli-dev.provisionprofile` |

No capability needs to be ticked: a Developer ID profile's `keychain-access-groups` is `<team>.*`.

- [ ] **Step 2: Check what the profiles allow**

```bash
for f in ~/.config/runnir/dev.provisionprofile ~/.config/runnir/cli-dev.provisionprofile; do
  security cms -D -i "$f" | plutil -extract Entitlements.keychain-access-groups json -o - -
done
```

Expected: each prints `["<team>.*"]`. If the app's profile lists only its own group, the app's three profiles are issued again with the same App IDs (the user's step) and the result is noted in Task 10.

- [ ] **Step 3: Write the spike package**

`apps/macos/RunnirKeychain/Package.swift`:

```swift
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
```

`Sources/KeychainHelper/Placeholder.swift` holds `public enum KeychainHelperVersion { public static let protocolVersion = 1 }` so the library builds; Task 2 replaces it. `Tests/KeychainHelperTests/VersionTests.swift`:

```swift
import Testing
@testable import KeychainHelper

@Test func theProtocolHasAVersion() { #expect(KeychainHelperVersion.protocolVersion == 1) }
```

`Sources/RunnirKeychain/main.swift` (the spike: write, then read back, an item in the shared group):

```swift
import Foundation
import Security

// Spike for Task 1: `RunnirKeychain write NAME VALUE` / `RunnirKeychain read NAME`.
func applicationIdentifier() -> String? {
    guard let task = SecTaskCreateFromSelf(nil) else { return nil }
    return SecTaskCopyValueForEntitlement(task, "com.apple.application-identifier" as CFString, nil) as? String
}
guard let application = applicationIdentifier(), let dot = application.firstIndex(of: ".") else {
    FileHandle.standardError.write(Data("no application identifier\n".utf8)); exit(1)
}
let suffix = application.hasSuffix(".dev") ? ".dev" : application.hasSuffix(".local") ? ".local" : ""
let group = String(application[..<dot]) + ".com.runnir.shared" + suffix
let arguments = CommandLine.arguments
var query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: "com.runnir.spike",
                            kSecAttrAccount as String: arguments[2], kSecUseDataProtectionKeychain as String: true,
                            kSecAttrAccessGroup as String: group]
if arguments[1] == "write" {
    SecItemDelete(query as CFDictionary)
    query[kSecValueData as String] = Data(arguments[3].utf8)
    print(SecItemAdd(query as CFDictionary, nil))
} else {
    query[kSecReturnData as String] = true
    var item: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &item)
    print(status, (item as? Data).map { String(decoding: $0, as: UTF8.self) } ?? "-")
}
```

`apps/macos/RunnirKeychain/Info.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key><string>RunnirKeychain</string>
	<key>CFBundleIdentifier</key><string>com.runnir.cli</string>
	<key>CFBundleName</key><string>RunnirKeychain</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>0</string>
	<key>CFBundleVersion</key><string>0</string>
	<key>LSBackgroundOnly</key><true/>
	<key>LSMinimumSystemVersion</key><string>14.0</string>
</dict>
</plist>
```

- [ ] **Step 4: Write `scripts/build-keychain-helper.sh`**

```sh
#!/bin/sh
set -eu

# Builds RunnirKeychain.app, the CLI's Keychain helper (ADR 0009): the
# Swift package in apps/macos/RunnirKeychain, its Info.plist with the
# build's bundle identifier, the build's Developer ID profile, and a
# signature with the hardened runtime and the entitlements the profile
# authorizes: the helper's application identifier and the shared group
# <team>.com.runnir.shared (.dev, .local). The team comes from the
# profile, never from the repository.
# Usage: scripts/build-keychain-helper.sh release|local|dev OUT_DIR
if [ $# -ne 2 ]; then
    echo "usage: $0 release|local|dev OUT_DIR" >&2
    exit 2
fi
build=$1 out=$2
here=$(cd "$(dirname "$0")" && pwd)
case $build in
    release) bundle=com.runnir.cli suffix= ;;
    local) bundle=com.runnir.cli.local suffix=.local ;;
    dev) bundle=com.runnir.cli.dev suffix=.dev ;;
    *) echo "unknown build $build" >&2; exit 2 ;;
esac
identity=${RUNNIR_SIGNING_IDENTITY:-}
if [ -z "$identity" ] && [ -f "$HOME/.config/runnir/dev-signing-identity" ]; then
    identity=$(sed -n 1p "$HOME/.config/runnir/dev-signing-identity" | tr -d '[:space:]')
fi
profile=${RUNNIR_CLI_PROFILE:-$HOME/.config/runnir/cli-$build.provisionprofile}
if [ -z "$identity" ] || [ ! -f "$profile" ]; then
    echo "the helper needs a signing identity and the profile $profile" >&2
    exit 1
fi
package=$here/../apps/macos/RunnirKeychain
swift build --package-path "$package" -c release --arch arm64 --arch x86_64 >&2
binary=$(swift build --package-path "$package" -c release --arch arm64 --arch x86_64 --show-bin-path)/RunnirKeychain
app=$out/RunnirKeychain.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$binary" "$app/Contents/MacOS/RunnirKeychain"
cp "$package/Info.plist" "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle" "$app/Contents/Info.plist"
application=$("$here/check-profile.sh" "$profile" "$bundle" "$identity")
team=${application%%.*}
cp "$profile" "$app/Contents/embedded.provisionprofile"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
entitlements=$work/entitlements.plist
/usr/libexec/PlistBuddy -c "Add :com.apple.application-identifier string $application" "$entitlements" >/dev/null
/usr/libexec/PlistBuddy -c "Add :com.apple.developer.team-identifier string $team" "$entitlements" >/dev/null
/usr/libexec/PlistBuddy -c "Add :keychain-access-groups array" "$entitlements" >/dev/null
/usr/libexec/PlistBuddy -c "Add :keychain-access-groups:0 string $team.com.runnir.shared$suffix" "$entitlements" >/dev/null
timestamp=--timestamp
if [ "$build" = dev ]; then timestamp=--timestamp=none; fi
codesign --force $timestamp --options runtime --sign "$identity" --entitlements "$entitlements" "$app"
echo "$app"
```

Run `chmod +x scripts/build-keychain-helper.sh`. `scripts/check-profile.sh PROFILE BUNDLE [IDENTITY]` prints the profile's application identifier.

- [ ] **Step 5: Try it where a formula would put it**

```bash
S=$(mktemp -d)
scripts/build-keychain-helper.sh dev "$S/Cellar/runnir-cli/0/libexec"
mkdir -p "$S/bin"
ln -s "$S/Cellar/runnir-cli/0/libexec/RunnirKeychain.app/Contents/MacOS/RunnirKeychain" "$S/bin/rk"
"$S/bin/rk" write SPIKE one
"$S/bin/rk" read SPIKE
codesign -d --entitlements - "$S/Cellar/runnir-cli/0/libexec/RunnirKeychain.app"
```

Expected: `0` after write, `0 one` after read, no password dialog, and the entitlements printed. Also start it from a Go program through the symlink (`exec.Command("$S/bin/rk", "read", "SPIKE")`) and expect the same. If macOS kills the process (`Killed: 9`) or SecItem answers `-34018`, stop: report to the user that the helper does not keep its entitlements outside an app's bundle, and ask about the cask.

- [ ] **Step 6: Delete the spike item and commit the scaffolding**

```bash
"$S/bin/rk" write SPIKE x >/dev/null  # then delete it in Keychain Access or with Task 2's delete
cd apps/macos/RunnirKeychain && swift test
git add apps/macos/RunnirKeychain scripts/build-keychain-helper.sh
git commit -S -m "Scripts: the CLI's Keychain helper is built and signed as a bundle of its own"
```

---

### Task 2: The helper's protocol

**Files:**
- Create: `apps/macos/RunnirKeychain/Sources/KeychainHelper/Protocol.swift`, `Store.swift`, `Parent.swift`, `Helper.swift`
- Replace: `apps/macos/RunnirKeychain/Sources/RunnirKeychain/main.swift`, delete `Placeholder.swift` and `VersionTests.swift`
- Test: `apps/macos/RunnirKeychain/Tests/KeychainHelperTests/HelperTests.swift`

**Interfaces:**
- Produces (the wire format, read by Task 4's Go client). One request on stdin, one answer on stdout, both one JSON object:

| `op` | Request fields | Answer fields |
| --- | --- | --- |
| `hello` | — | `version` (1), `prefix` (`com.runnir.app`, `com.runnir.app.dev`, `com.runnir.app.local`) |
| `accounts` | `service` | `accounts` (strings) |
| `read` | `service`, `accounts` | `values` (account → string), `refused` (accounts) |
| `write` | `service`, `account`, `value`, `label` | — |
| `delete` | `service`, `account` | — |

Every answer may instead be `{"error": "SENTENCE"}`. A service must equal `<prefix>.github` or start with `<prefix>.run-values.`. Requests over 1 MiB are refused.

- [ ] **Step 1: Write the failing tests**

`Tests/KeychainHelperTests/HelperTests.swift`:

```swift
import Foundation
import Testing
@testable import KeychainHelper

final class FakeStore: KeychainStore, @unchecked Sendable {
    var items: [String: [String: String]] = [:]
    var refuse: Set<String> = []
    func accounts(service: String) throws -> [String] { (items[service] ?? [:]).keys.sorted() }
    func read(service: String, account: String) throws -> String? {
        if refuse.contains(account) { throw KeychainFailure(status: -25293) }
        return items[service]?[account]
    }
    func write(service: String, account: String, value: String, label: String) throws { items[service, default: [:]][account] = value }
    func delete(service: String, account: String) throws { items[service]?[account] = nil }
}

let prefix = "com.runnir.app.dev"

func answer(_ request: String, store: FakeStore = FakeStore(), parentTrusted: Bool = true) -> [String: Any] {
    let helper = Helper(prefix: prefix, store: store, parentIsTrusted: { parentTrusted })
    let data = helper.answer(Data(request.utf8))
    return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] ?? [:]
}

@Test func helloNamesTheVersionAndPrefix() {
    let out = answer(#"{"op":"hello"}"#)
    #expect(out["version"] as? Int == 1)
    #expect(out["prefix"] as? String == prefix)
}

@Test func valuesAreWrittenListedReadAndDeleted() {
    let store = FakeStore()
    let service = prefix + ".run-values.11111111-1111-1111-1111-111111111111"
    _ = answer(#"{"op":"write","service":"\#(service)","account":"secret:API_KEY","value":"s3cret","label":"l"}"#, store: store)
    #expect(answer(#"{"op":"accounts","service":"\#(service)"}"#, store: store)["accounts"] as? [String] == ["secret:API_KEY"])
    let read = answer(#"{"op":"read","service":"\#(service)","accounts":["secret:API_KEY","vars:NONE"]}"#, store: store)
    #expect(read["values"] as? [String: String] == ["secret:API_KEY": "s3cret"])
    _ = answer(#"{"op":"delete","service":"\#(service)","account":"secret:API_KEY"}"#, store: store)
    #expect(store.items[service]?.isEmpty == true)
}

@Test func aRefusedReadIsListedWithoutItsValue() {
    let store = FakeStore()
    let service = prefix + ".github"
    store.items[service] = ["oauth-token": "x"]
    store.refuse = ["oauth-token"]
    let read = answer(#"{"op":"read","service":"\#(service)","accounts":["oauth-token"]}"#, store: store)
    #expect(read["refused"] as? [String] == ["oauth-token"])
    #expect((read["values"] as? [String: String])?.isEmpty == true)
}

@Test func otherServicesAreRefused() {
    for service in ["com.runnir.app.run-values.x", "com.apple.something", prefix + ".githubx", prefix] {
        let out = answer(#"{"op":"accounts","service":"\#(service)"}"#)
        #expect(out["error"] as? String == "Runnir's Keychain helper answers only for Runnir's own items.")
    }
}

@Test func anUntrustedParentGetsNothing() {
    let out = answer(#"{"op":"hello"}"#, parentTrusted: false)
    #expect(out["error"] as? String == "Runnir's Keychain helper answers only Runnir's own programs, signed by the same team.")
}

@Test func garbageIsRefused() {
    #expect(answer("not json")["error"] as? String == "The request could not be read.")
    #expect(answer(#"{"op":"steal"}"#)["error"] as? String == "The request could not be read.")
}
```

- [ ] **Step 2: Run them**

Run: `cd apps/macos/RunnirKeychain && swift test`
Expected: compile errors (`Helper`, `KeychainStore`, `KeychainFailure` missing).

- [ ] **Step 3: Write the library**

`Sources/KeychainHelper/Store.swift`:

```swift
import Foundation
import Security

public struct KeychainFailure: Error, Equatable { public let status: OSStatus }

/// Generic passwords of one access group.
public protocol KeychainStore: Sendable {
    func accounts(service: String) throws -> [String]
    func read(service: String, account: String) throws -> String?
    func write(service: String, account: String, value: String, label: String) throws
    func delete(service: String, account: String) throws
}

/// The data protection keychain, in the shared group.
public struct SharedGroupStore: KeychainStore {
    let group: String
    public init(group: String) { self.group = group }

    func base(_ service: String, _ account: String?) -> [String: Any] {
        var query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service,
                                    kSecUseDataProtectionKeychain as String: true, kSecAttrAccessGroup as String: group]
        if let account { query[kSecAttrAccount as String] = account }
        return query
    }

    public func accounts(service: String) throws -> [String] {
        var query = base(service, nil)
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitAll
        var items: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &items)
        if status == errSecItemNotFound { return [] }
        guard status == errSecSuccess else { throw KeychainFailure(status: status) }
        return (items as? [[String: Any]] ?? []).compactMap { $0[kSecAttrAccount as String] as? String }.sorted()
    }

    public func read(service: String, account: String) throws -> String? {
        var query = base(service, account)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = item as? Data, let text = String(data: data, encoding: .utf8) else {
            throw KeychainFailure(status: status)
        }
        return text
    }

    public func write(service: String, account: String, value: String, label: String) throws {
        var query = base(service, account)
        query[kSecValueData as String] = Data(value.utf8)
        query[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        query[kSecAttrLabel as String] = label
        let status = SecItemAdd(query as CFDictionary, nil)
        if status == errSecDuplicateItem {
            let update = SecItemUpdate(base(service, account) as CFDictionary, [kSecValueData as String: Data(value.utf8)] as CFDictionary)
            guard update == errSecSuccess else { throw KeychainFailure(status: update) }
            return
        }
        guard status == errSecSuccess else { throw KeychainFailure(status: status) }
    }

    public func delete(service: String, account: String) throws {
        let status = SecItemDelete(base(service, account) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw KeychainFailure(status: status) }
    }
}
```

`Sources/KeychainHelper/Protocol.swift`:

```swift
import Foundation

struct Request: Decodable {
    enum Op: String, Decodable { case hello, accounts, read, write, delete }
    let op: Op
    var service: String?
    var account: String?
    var accounts: [String]?
    var value: String?
    var label: String?
}

enum Sentence {
    static let unreadable = "The request could not be read."
    static let notOurs = "Runnir's Keychain helper answers only for Runnir's own items."
    static let untrusted = "Runnir's Keychain helper answers only Runnir's own programs, signed by the same team."
    static func failed(_ status: Int32) -> String { "Keychain refused (\(status))." }
}

/// Requests over this are refused: 100 values of 48 KiB fit.
let maxRequestBytes = 1 << 20
```

`Sources/KeychainHelper/Helper.swift`:

```swift
import Foundation

/// Answers one request. Never writes a value anywhere but the answer.
public struct Helper: Sendable {
    let prefix: String
    let store: any KeychainStore
    let parentIsTrusted: @Sendable () -> Bool

    public init(prefix: String, store: any KeychainStore, parentIsTrusted: @escaping @Sendable () -> Bool) {
        self.prefix = prefix
        self.store = store
        self.parentIsTrusted = parentIsTrusted
    }

    public func answer(_ data: Data) -> Data {
        let out: [String: Any]
        if !parentIsTrusted() {
            out = ["error": Sentence.untrusted]
        } else if data.count > maxRequestBytes {
            out = ["error": Sentence.unreadable]
        } else if let request = try? JSONDecoder().decode(Request.self, from: data) {
            out = handle(request)
        } else {
            out = ["error": Sentence.unreadable]
        }
        return (try? JSONSerialization.data(withJSONObject: out, options: [.sortedKeys])) ?? Data(#"{"error":"?"}"#.utf8)
    }

    func ours(_ service: String?) -> String? {
        guard let service else { return nil }
        if service == prefix + ".github" { return service }
        let values = prefix + ".run-values."
        return service.hasPrefix(values) && service.count > values.count ? service : nil
    }

    func handle(_ request: Request) -> [String: Any] {
        if request.op == .hello { return ["version": 1, "prefix": prefix] }
        guard let service = ours(request.service) else { return ["error": Sentence.notOurs] }
        do {
            switch request.op {
            case .hello:
                return [:]
            case .accounts:
                return ["accounts": try store.accounts(service: service)]
            case .read:
                var values: [String: String] = [:]
                var refused: [String] = []
                for account in request.accounts ?? [] {
                    do {
                        if let value = try store.read(service: service, account: account) { values[account] = value }
                    } catch {
                        refused.append(account)
                    }
                }
                return ["values": values, "refused": refused]
            case .write:
                guard let account = request.account, let value = request.value else { return ["error": Sentence.unreadable] }
                try store.write(service: service, account: account, value: value, label: request.label ?? "Runnir")
                return [:]
            case .delete:
                guard let account = request.account else { return ["error": Sentence.unreadable] }
                try store.delete(service: service, account: account)
                return [:]
            }
        } catch let failure as KeychainFailure {
            return ["error": Sentence.failed(failure.status)]
        } catch {
            return ["error": Sentence.failed(-1)]
        }
    }
}
```

`Sources/KeychainHelper/Parent.swift`:

```swift
import Foundation
import Security

/// The program's own application identifier, from its signature.
public func ownApplicationIdentifier() -> String? {
    guard let task = SecTaskCreateFromSelf(nil) else { return nil }
    return SecTaskCopyValueForEntitlement(task, "com.apple.application-identifier" as CFString, nil) as? String
}

/// The shared group and the services' prefix of this build, from its
/// application identifier: "<team>.com.runnir.cli.dev" gives
/// "<team>.com.runnir.shared.dev" and "com.runnir.app.dev".
public func build(of application: String) -> (group: String, prefix: String)? {
    guard let dot = application.firstIndex(of: ".") else { return nil }
    let team = application[..<dot]
    let bundle = application[application.index(after: dot)...]
    for (identifier, suffix) in [("com.runnir.cli", ""), ("com.runnir.cli.local", ".local"), ("com.runnir.cli.dev", ".dev")]
        where bundle == identifier {
        return (team + ".com.runnir.shared" + suffix, "com.runnir.app" + suffix)
    }
    return nil
}

/// The parent process is signed, validly, by this program's team. A parent
/// that went away (pid 1) or changed during the check is not trusted.
public func parentIsOfTeam(_ team: String) -> Bool {
    let parent = getppid()
    guard parent > 1 else { return false }
    var code: SecCode?
    let attributes = [kSecGuestAttributePid: parent] as CFDictionary
    guard SecCodeCopyGuestWithAttributes(nil, attributes, [], &code) == errSecSuccess, let code else { return false }
    var requirement: SecRequirement?
    let text = "anchor apple generic and certificate leaf[subject.OU] = \"\(team)\""
    guard SecRequirementCreateWithString(text as CFString, [], &requirement) == errSecSuccess, let requirement else { return false }
    let valid = SecCodeCheckValidity(code, [], requirement) == errSecSuccess
    return valid && getppid() == parent
}
```

Add a test for `build(of:)` to `HelperTests.swift`:

```swift
@Test func theBuildComesFromTheApplicationIdentifier() {
    #expect(build(of: "TEAM123.com.runnir.cli.dev")! == ("TEAM123.com.runnir.shared.dev", "com.runnir.app.dev"))
    #expect(build(of: "TEAM123.com.runnir.cli")! == ("TEAM123.com.runnir.shared", "com.runnir.app"))
    #expect(build(of: "TEAM123.com.other") == nil)
}
```

`Sources/RunnirKeychain/main.swift`:

```swift
import Foundation
import KeychainHelper

// RunnirKeychain answers one request of `runnir` (ADR 0009). It never
// writes a value to its diagnostics.
guard let application = ownApplicationIdentifier(), let (group, prefix) = build(of: application),
      let team = application.split(separator: ".").first.map(String.init) else {
    FileHandle.standardError.write(Data("RunnirKeychain: this build has no application identifier\n".utf8))
    exit(1)
}
let input = FileHandle.standardInput.readData(ofLength: (1 << 20) + 1)
let helper = Helper(prefix: prefix, store: SharedGroupStore(group: group), parentIsTrusted: { parentIsOfTeam(team) })
FileHandle.standardOutput.write(helper.answer(input))
```

Delete `Sources/KeychainHelper/Placeholder.swift` and `Tests/KeychainHelperTests/VersionTests.swift`.

- [ ] **Step 4: Run the tests**

Run: `cd apps/macos/RunnirKeychain && swift test`
Expected: all pass.

- [ ] **Step 5: Try the built helper by hand**

```bash
S=$(mktemp -d) && scripts/build-keychain-helper.sh dev "$S"
echo '{"op":"hello"}' | "$S/RunnirKeychain.app/Contents/MacOS/RunnirKeychain"
```

Expected from a terminal: the untrusted sentence (the shell is not signed by the team). Task 4 tries it from a signed `runnir`.

- [ ] **Step 6: Commit**

```bash
git add apps/macos/RunnirKeychain
git commit -S -m "Core: RunnirKeychain answers Runnir's own items to programs of its team"
```

`Core:` because the helper ships with the Core's CLI, not with the app.

---

### Task 3: The app keeps values and sign-ins in the shared group

**Files:**
- Create: `apps/macos/Runnir/Core/Security/SharedKeychainGroup.swift`
- Modify: `apps/macos/Runnir/Core/Security/GenericPassword.swift`, `scripts/embed-profile.sh`
- Test: `apps/macos/RunnirTests/GenericPasswordTests.swift` (add to the existing file if there is one, `grep -rl GenericPassword apps/macos/RunnirTests`)

**Interfaces:**
- Produces: `SharedKeychainGroup.name(applicationIdentifier:)` and `GenericPassword.base(...)` adding `kSecAttrAccessGroup` when there is a shared group.

- [ ] **Step 1: Write the failing tests**

```swift
import Testing
@testable import Runnir

@Test func theSharedGroupFollowsTheBuild() {
    #expect(SharedKeychainGroup.name(applicationIdentifier: "TEAM123.com.runnir.app") == "TEAM123.com.runnir.shared")
    #expect(SharedKeychainGroup.name(applicationIdentifier: "TEAM123.com.runnir.app.dev") == "TEAM123.com.runnir.shared.dev")
    #expect(SharedKeychainGroup.name(applicationIdentifier: "TEAM123.com.runnir.app.local") == "TEAM123.com.runnir.shared.local")
    #expect(SharedKeychainGroup.name(applicationIdentifier: nil) == nil)
}

@Test func itemsGoIntoTheSharedGroup() {
    let query = GenericPassword.base(service: "s", account: "a", dataProtection: true, group: "TEAM123.com.runnir.shared")
    #expect(query[kSecAttrAccessGroup as String] as? String == "TEAM123.com.runnir.shared")
    let fileBased = GenericPassword.base(service: "s", account: "a", dataProtection: false, group: nil)
    #expect(fileBased[kSecAttrAccessGroup as String] == nil)
}
```

- [ ] **Step 2: Run them**

Run: `xcodebuild ... -derivedDataPath build/cli3 test -only-testing:RunnirTests` (the full command from Global Constraints)
Expected: compile errors.

- [ ] **Step 3: Implement**

`SharedKeychainGroup.swift`:

```swift
import Foundation
import Security

/// The Keychain group the app shares with the CLI's helper (ADR 0009):
/// "<team>.com.runnir.shared", ".dev" and ".local" for those builds. The
/// team comes from the build's own application identifier, which only a
/// provisioning profile authorizes; a build without one shares nothing.
enum SharedKeychainGroup {
    static let current: String? = {
        guard let task = SecTaskCreateFromSelf(nil) else { return nil }
        return name(applicationIdentifier: SecTaskCopyValueForEntitlement(task, "com.apple.application-identifier" as CFString, nil) as? String)
    }()

    static func name(applicationIdentifier: String?) -> String? {
        guard let application = applicationIdentifier, let dot = application.firstIndex(of: ".") else { return nil }
        let bundle = application[application.index(after: dot)...]
        let suffix = bundle.hasSuffix(".dev") ? ".dev" : bundle.hasSuffix(".local") ? ".local" : ""
        return application[..<dot] + ".com.runnir.shared" + suffix
    }
}
```

In `GenericPassword.swift`, change `base` and its callers:

```swift
    static func base(service: String, account: String?, dataProtection: Bool = usesDataProtectionKeychain,
                     group: String? = SharedKeychainGroup.current) -> [String: Any] {
        var query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service]
        if let account { query[kSecAttrAccount as String] = account }
        if dataProtection {
            query[kSecUseDataProtectionKeychain as String] = true
            if let group { query[kSecAttrAccessGroup as String] = group }
        }
        return query
    }
```

and update the doc comment above `enum GenericPassword` to say that items live in the shared group the CLI's helper reads.

In `scripts/embed-profile.sh`, replace the block after `# The profile allows its team's groups (TEAM.*); the app takes its own.` with:

```sh
# The profile allows its team's groups (TEAM.*): the app takes its own and
# the group it shares with the CLI's Keychain helper (ADR 0009), which
# keeps the values of local runs and the sign-ins.
if /usr/libexec/PlistBuddy -c "Print :Entitlements:keychain-access-groups" "$work/profile.plist" >/dev/null 2>&1; then
    case $bundle in
        *.dev) shared=$team.com.runnir.shared.dev ;;
        *.local) shared=$team.com.runnir.shared.local ;;
        *) shared=$team.com.runnir.shared ;;
    esac
    entitle keychain-access-groups array
    /usr/libexec/PlistBuddy -c "Add :keychain-access-groups:0 string $application" "$out" >/dev/null
    /usr/libexec/PlistBuddy -c "Add :keychain-access-groups:1 string $shared" "$out" >/dev/null
fi
```

Run `scripts/test-signing.sh` if it covers `embed-profile.sh` (read it first) and update its expectations.

- [ ] **Step 4: Run the tests and build**

Expected: all unit tests pass; the build succeeds.

- [ ] **Step 5: Try a signed dev build**

Quit Runnir Dev only if the user agrees. Build into `build/cli3`, run `scripts/sign-dev-build.sh` on it, open it, sign in, save one value in Secrets and Variables, then:

```bash
codesign -d --entitlements - build/cli3/Build/Products/Debug/Runnir\ Dev.app | grep -A3 keychain-access-groups
```

Expected: both groups; sign-in and saving ask no password. The value is read by the CLI in Task 9.

- [ ] **Step 6: Commit**

```bash
git add apps/macos/Runnir/Core/Security apps/macos/RunnirTests scripts/embed-profile.sh
git commit -S -m "App: values of local runs and sign-ins live in the Keychain group shared with the CLI"
```

---

### Task 4: The Core's client of the helper

**Files:**
- Create: `core/internal/keychain/client.go`, `core/internal/keychain/values.go`, `core/internal/keychain/signin.go`
- Test: `core/internal/keychain/client_test.go`, `values_test.go`, `signin_test.go`

**Interfaces:**
- Produces:

```go
package keychain

// Helper runs one request; the real one starts RunnirKeychain.
type Helper func(ctx context.Context, request []byte) ([]byte, error)

type Client struct{ helper Helper }
func New(helper Helper) *Client
// Find is the helper next to the running executable (symlinks resolved),
// or nil when there is none or this is not macOS.
func Find() Helper
func (c *Client) Hello(ctx context.Context) (prefix string, err error)
func (c *Client) Accounts(ctx context.Context, service string) ([]string, error)
func (c *Client) Read(ctx context.Context, service string, accounts []string) (values map[string]string, refused []string, err error)
func (c *Client) Write(ctx context.Context, service, account, value, label string) error
func (c *Client) Delete(ctx context.Context, service, account string) error

// Problem is a sentence for the user; it never holds a value.
type Problem string

// Key is a saved value's place, as McpValueKey.
type Key struct { Name string; Secret bool; Environment string }
func ValuesService(prefix, workspaceID string) string
func Account(key Key) string
func KeyOf(account string) (Key, bool)

type Values struct { client *Client; prefix string }
func NewValues(ctx context.Context, client *Client) (*Values, error)
func (v *Values) Keys(ctx context.Context, workspaceID string) ([]Key, error)
func (v *Values) Read(ctx context.Context, workspaceID string, keys []Key) (values map[Key]string, refused []Key, err error)
func (v *Values) Save(ctx context.Context, workspaceID string, key Key, value string) error

// SignIn is the app's sign-in for a server: "" is github.com, otherwise
// the server's id as github-servers.json has it.
func SignIn(ctx context.Context, client *Client, prefix, serverID string, now time.Time) (token string, why Problem)
```

- [ ] **Step 1: Write the failing tests**

`values_test.go` (no build tag: it uses a fake helper):

```go
package keychain

import (
	"context"
	"encoding/json"
	"testing"
)

// fakeHelper answers like RunnirKeychain from a map of services.
type fakeHelper struct {
	prefix string
	items  map[string]map[string]string
	refuse map[string]bool
}

func (f *fakeHelper) run(_ context.Context, request []byte) ([]byte, error) {
	var r struct {
		Op, Service, Account, Value string
		Accounts                    []string
	}
	_ = json.Unmarshal(request, &r)
	out := map[string]any{}
	switch r.Op {
	case "hello":
		out = map[string]any{"version": 1, "prefix": f.prefix}
	case "accounts":
		names := []string{}
		for name := range f.items[r.Service] {
			names = append(names, name)
		}
		out["accounts"] = names
	case "read":
		values, refused := map[string]string{}, []string{}
		for _, a := range r.Accounts {
			if f.refuse[a] {
				refused = append(refused, a)
			} else if v, ok := f.items[r.Service][a]; ok {
				values[a] = v
			}
		}
		out["values"], out["refused"] = values, refused
	case "write":
		if f.items[r.Service] == nil {
			f.items[r.Service] = map[string]string{}
		}
		f.items[r.Service][r.Account] = r.Value
	case "delete":
		delete(f.items[r.Service], r.Account)
	}
	return json.Marshal(out)
}

const workspace = "11111111-1111-1111-1111-111111111111"

func TestAccountsMatchTheApp(t *testing.T) {
	cases := map[Key]string{
		{Name: "API_KEY", Secret: true}:                           "secret:API_KEY",
		{Name: "REGION"}:                                          "variable:REGION",
		{Name: "API_KEY", Secret: true, Environment: "prod:eu"}:   "environment:prod:eu:secret:API_KEY",
	}
	for key, account := range cases {
		if got := Account(key); got != account {
			t.Errorf("Account(%v) = %q, want %q", key, got, account)
		}
		if back, ok := KeyOf(account); !ok || back != key {
			t.Errorf("KeyOf(%q) = %v %v", account, back, ok)
		}
	}
	if _, ok := KeyOf("nonsense"); ok {
		t.Error("read a key from nonsense")
	}
	if got := ValuesService("com.runnir.app.dev", workspace); got != "com.runnir.app.dev.run-values."+workspace {
		t.Error(got)
	}
}

func TestValuesGoThroughTheHelper(t *testing.T) {
	fake := &fakeHelper{prefix: "com.runnir.app.dev", items: map[string]map[string]string{}, refuse: map[string]bool{"secret:LOCKED": true}}
	ctx := context.Background()
	values, err := NewValues(ctx, New(fake.run))
	if err != nil {
		t.Fatal(err)
	}
	key := Key{Name: "API_KEY", Secret: true}
	if err := values.Save(ctx, workspace, key, "s3cret"); err != nil {
		t.Fatal(err)
	}
	fake.items[ValuesService("com.runnir.app.dev", workspace)]["secret:LOCKED"] = "x"
	keys, err := values.Keys(ctx, workspace)
	if err != nil || len(keys) != 2 {
		t.Fatalf("keys %v %v", keys, err)
	}
	read, refused, err := values.Read(ctx, workspace, []Key{key, {Name: "LOCKED", Secret: true}})
	if err != nil || read[key] != "s3cret" || len(refused) != 1 {
		t.Fatalf("read %d values, refused %v, %v", len(read), refused, err)
	}
}
```

`client_test.go` adds an error answer:

```go
func TestAnErrorAnswerIsAProblem(t *testing.T) {
	client := New(func(context.Context, []byte) ([]byte, error) {
		return []byte(`{"error":"Runnir's Keychain helper answers only Runnir's own programs, signed by the same team."}`), nil
	})
	_, err := client.Hello(context.Background())
	var problem Problem
	if !errors.As(err, &problem) || !strings.Contains(string(problem), "signed by the same team") {
		t.Fatal(err)
	}
}
```

`signin_test.go`:

```go
func TestTheSignInIsTakenUntilItExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	fake := &fakeHelper{prefix: "com.runnir.app", items: map[string]map[string]string{"com.runnir.app.github": {
		"oauth-token": `{"accessToken":"ghu_valid","expiresAt":1800003600}`,
		"enterprise:22222222-2222-2222-2222-222222222222": `{"accessToken":"ghu_old","expiresAt":1799999000}`,
	}}}
	client := New(fake.run)
	if token, why := SignIn(context.Background(), client, "com.runnir.app", "", now); token != "ghu_valid" || why != "" {
		t.Fatalf("%q %q", token, why)
	}
	token, why := SignIn(context.Background(), client, "com.runnir.app", "22222222-2222-2222-2222-222222222222", now)
	if token != "" || !strings.Contains(string(why), "open Runnir") {
		t.Fatalf("an expired sign-in: %q %q", token, why)
	}
	if token, why := SignIn(context.Background(), client, "com.runnir.app", "33333333-3333-3333-3333-333333333333", now); token != "" || why != "" {
		t.Fatalf("no sign-in: %q %q", token, why)
	}
}
```

The account of a value in the app uses the kind's raw value: `secret` and `variable` (`LocalRunValueKind`). The sign-in's JSON is `StoredCredential` with `JSONEncoder.dateEncodingStrategy = .secondsSince1970`.

- [ ] **Step 2: Run them**

Run: `cd core && go test ./internal/keychain/`
Expected: build failure (package empty).

- [ ] **Step 3: Implement**

`client.go`:

```go
// Package keychain reaches the Keychain items the Runnir app shares with
// the CLI, through RunnirKeychain.app (ADR 0009). A value never leaves
// this package except to its caller: no log line, no error holds one.
package keychain

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type Helper func(ctx context.Context, request []byte) ([]byte, error)

type Problem string

func (p Problem) Error() string { return string(p) }

const unreachable = Problem("Runnir's Keychain helper did not answer.")

type Client struct{ helper Helper }

func New(helper Helper) *Client { return &Client{helper: helper} }

// helperPath is where an archive and the formula put the helper: next to
// runnir, which a formula links into bin.
func helperPath() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return filepath.Join(filepath.Dir(executable), "RunnirKeychain.app", "Contents", "MacOS", "RunnirKeychain")
}

func Find() Helper {
	if runtime.GOOS != "darwin" {
		return nil
	}
	path := helperPath()
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return func(ctx context.Context, request []byte) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path)
		cmd.Stdin = bytes.NewReader(request)
		// Its diagnostics never hold a value, and are not needed here.
		return cmd.Output()
	}
}

func (c *Client) call(ctx context.Context, request map[string]any, answer any) error {
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	out, err := c.helper(ctx, data)
	if err != nil {
		return unreachable
	}
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(out, &failure) != nil {
		return unreachable
	}
	if failure.Error != "" {
		return Problem(failure.Error)
	}
	if answer == nil {
		return nil
	}
	if json.Unmarshal(out, answer) != nil {
		return unreachable
	}
	return nil
}

func (c *Client) Hello(ctx context.Context) (string, error) {
	var a struct {
		Version int    `json:"version"`
		Prefix  string `json:"prefix"`
	}
	if err := c.call(ctx, map[string]any{"op": "hello"}, &a); err != nil {
		return "", err
	}
	if a.Version != 1 || a.Prefix == "" {
		return "", Problem("Runnir's Keychain helper is of another version than runnir.")
	}
	return a.Prefix, nil
}

func (c *Client) Accounts(ctx context.Context, service string) ([]string, error) {
	var a struct {
		Accounts []string `json:"accounts"`
	}
	err := c.call(ctx, map[string]any{"op": "accounts", "service": service}, &a)
	return a.Accounts, err
}

func (c *Client) Read(ctx context.Context, service string, accounts []string) (map[string]string, []string, error) {
	var a struct {
		Values  map[string]string `json:"values"`
		Refused []string          `json:"refused"`
	}
	err := c.call(ctx, map[string]any{"op": "read", "service": service, "accounts": accounts}, &a)
	return a.Values, a.Refused, err
}

func (c *Client) Write(ctx context.Context, service, account, value, label string) error {
	return c.call(ctx, map[string]any{"op": "write", "service": service, "account": account, "value": value, "label": label}, nil)
}

func (c *Client) Delete(ctx context.Context, service, account string) error {
	return c.call(ctx, map[string]any{"op": "delete", "service": service, "account": account}, nil)
}
```

`values.go`:

```go
package keychain

import (
	"context"
	"strings"
)

type Key struct {
	Name        string
	Secret      bool
	Environment string
}

const environmentPrefix = "environment:"

func ValuesService(prefix, workspaceID string) string {
	return prefix + ".run-values." + strings.ToLower(workspaceID)
}

func kind(secret bool) string {
	if secret {
		return "secret"
	}
	return "variable"
}

// Account is the app's account of a value (KeychainLocalRunValueStore).
func Account(key Key) string {
	account := kind(key.Secret) + ":" + key.Name
	if key.Environment != "" {
		return environmentPrefix + key.Environment + ":" + account
	}
	return account
}

// KeyOf reads an account back; an environment's name may hold a colon, a
// kind and a name do not.
func KeyOf(account string) (Key, bool) {
	rest, environment := account, ""
	if strings.HasPrefix(rest, environmentPrefix) {
		rest = rest[len(environmentPrefix):]
		nameColon := strings.LastIndex(rest, ":")
		if nameColon < 0 {
			return Key{}, false
		}
		kindColon := strings.LastIndex(rest[:nameColon], ":")
		if kindColon <= 0 {
			return Key{}, false
		}
		environment, rest = rest[:kindColon], rest[kindColon+1:]
	}
	kindText, name, ok := strings.Cut(rest, ":")
	if !ok || name == "" || (kindText != "secret" && kindText != "variable") {
		return Key{}, false
	}
	return Key{Name: name, Secret: kindText == "secret", Environment: environment}, true
}

type Values struct {
	client *Client
	prefix string
}

func NewValues(ctx context.Context, client *Client) (*Values, error) {
	prefix, err := client.Hello(ctx)
	if err != nil {
		return nil, err
	}
	return &Values{client: client, prefix: prefix}, nil
}

func (v *Values) Keys(ctx context.Context, workspaceID string) ([]Key, error) {
	accounts, err := v.client.Accounts(ctx, ValuesService(v.prefix, workspaceID))
	if err != nil {
		return nil, err
	}
	keys := make([]Key, 0, len(accounts))
	for _, account := range accounts {
		if key, ok := KeyOf(account); ok {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func (v *Values) Read(ctx context.Context, workspaceID string, keys []Key) (map[Key]string, []Key, error) {
	byAccount := make(map[string]Key, len(keys))
	accounts := make([]string, 0, len(keys))
	for _, key := range keys {
		byAccount[Account(key)] = key
		accounts = append(accounts, Account(key))
	}
	values, refused, err := v.client.Read(ctx, ValuesService(v.prefix, workspaceID), accounts)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[Key]string, len(values))
	for account, value := range values {
		if key, ok := byAccount[account]; ok {
			out[key] = value
		}
	}
	var refusedKeys []Key
	for _, account := range refused {
		if key, ok := byAccount[account]; ok {
			refusedKeys = append(refusedKeys, key)
		}
	}
	return out, refusedKeys, nil
}

// Save writes one value with the label the app gives it.
func (v *Values) Save(ctx context.Context, workspaceID string, key Key, value string) error {
	label := "Runnir local run " + kind(key.Secret) + " " + key.Name
	if key.Environment != "" {
		label += " for " + key.Environment
	}
	return v.client.Write(ctx, ValuesService(v.prefix, workspaceID), Account(key), value, label)
}
```

`signin.go`:

```go
package keychain

import (
	"context"
	"encoding/json"
	"time"
)

// SignIn reads the app's sign-in for a server without renewing it: renewal
// rotates the refresh token the app holds.
func SignIn(ctx context.Context, client *Client, prefix, serverID string, now time.Time) (string, Problem) {
	account := "oauth-token"
	if serverID != "" {
		account = "enterprise:" + serverID
	}
	values, refused, err := client.Read(ctx, prefix+".github", []string{account})
	if err != nil || len(refused) > 0 {
		return "", ""
	}
	var stored struct {
		AccessToken string   `json:"accessToken"`
		ExpiresAt   *float64 `json:"expiresAt"`
	}
	if text, ok := values[account]; !ok || json.Unmarshal([]byte(text), &stored) != nil || stored.AccessToken == "" {
		return "", ""
	}
	if stored.ExpiresAt != nil && !now.Before(time.Unix(int64(*stored.ExpiresAt), 0).Add(-time.Minute)) {
		return "", Problem("Runnir's sign-in has expired: open Runnir to renew it, or set GH_TOKEN.")
	}
	return stored.AccessToken, ""
}
```

- [ ] **Step 4: Run the tests, vet, cross-build**

Run: `cd core && go test ./internal/keychain/ && go vet ./... && for os in darwin linux windows; do CGO_ENABLED=0 GOOS=$os go build ./...; done`
Expected: PASS, no output from vet and the builds.

- [ ] **Step 5: Commit**

```bash
git add core/internal/keychain
git commit -S -m "Core: a client of the Keychain helper for values and the app's sign-in"
```

---

### Task 5: Value sets in Go, held to the app's by one fixture

**Files:**
- Create: `contracts/fixtures/value-sets.json`, `core/internal/valuesets/sets.go`, `core/internal/valuesets/sets_test.go`, `apps/macos/RunnirTests/ValueSetsFixtureTests.swift`
- Modify: `apps/macos/Runnir.xcodeproj` only if the test target does not pick up new files by folder (check whether `RunnirTests` is a synchronized folder group: `grep -c PBXFileSystemSynchronizedRootGroup apps/macos/Runnir.xcodeproj/project.pbxproj`); add the fixture to the test bundle's resources the same way existing fixtures are added (`grep -rn "Bundle.module\|Bundle(for" apps/macos/RunnirTests | head`), or read it by path from `#filePath`.

**Interfaces:**
- Consumes: `keychain.Key` (Task 4), `corev1.Workflow` and `corev1.Job` (`Secrets`, `Variables`, `Environment`, `EnvironmentExpression`).
- Produces:

```go
package valuesets

type Input struct {
	Workflows []*corev1.Workflow
	// Environments a local run can take (ListEnvironments); nil: the
	// names the jobs give.
	Environments []string
	Saved        []keychain.Key
	// Values of saved variables, shown in the answer; never secrets.
	Variables map[keychain.Key]string
}

// Sets is what runnir_list_value_sets answers: the Repository first, then
// each environment, as the app's Secrets and Variables pane.
func Sets(workspace string, in Input) *corev1.McpValueSets
```

- [ ] **Step 1: Write the fixture**

`contracts/fixtures/value-sets.json` holds cases in one shape both runtimes read. Each case: `workflows` (id, secrets, variables, jobs with secrets, variables, environment, environment_expression), `environments` (or null), `saved` (keys: name, secret, environment), and `want` (sets: name, stale, names: name, secret, state as `SAVED`, `FROM_REPOSITORY`, `MISSING`, `NOT_NEEDED`). Cases to include, each worked out by hand against `WorkspaceValuesModel.rebuild()`:

1. One workflow reading `secrets.API_KEY` and `vars.REGION`, nothing saved: Repository `API_KEY` MISSING, `REGION` MISSING.
2. The same with `API_KEY` saved in the Repository: SAVED and MISSING.
3. A job with `environment: production` reading `API_KEY`, saved only in production: Repository `API_KEY` NOT_NEEDED; production `API_KEY` SAVED.
4. The same saved only in the Repository: Repository SAVED; production `API_KEY` FROM_REPOSITORY.
5. A job whose environment an expression picks, environments `[staging, production]`, `API_KEY` saved in staging only: Repository `API_KEY` MISSING (production reads it with nothing); staging SAVED; production MISSING.
6. A value saved in `old`, an environment no job names and ListEnvironments does not list: set `old` with `stale: true` and no names.

Write the expected sets by following the Swift code line by line; the Swift test (Step 5) proves the expectations against the app before the Go code is written.

- [ ] **Step 2: Write the Go test**

```go
package valuesets

import (
	"encoding/json"
	"os"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
)

type fixtureCase struct {
	Name      string            `json:"name"`
	Workflows []json.RawMessage `json:"workflows"`
	Environments []string       `json:"environments"`
	Saved     []struct {
		Name        string `json:"name"`
		Secret      bool   `json:"secret"`
		Environment string `json:"environment"`
	} `json:"saved"`
	Want json.RawMessage `json:"want"`
}

func TestTheFixtureMatches(t *testing.T) {
	data, err := os.ReadFile("../../../contracts/fixtures/value-sets.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []fixtureCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		in := Input{Environments: c.Environments}
		for _, raw := range c.Workflows {
			workflow := &corev1.Workflow{}
			if err := protojson.Unmarshal(raw, workflow); err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			in.Workflows = append(in.Workflows, workflow)
		}
		for _, s := range c.Saved {
			in.Saved = append(in.Saved, keychain.Key{Name: s.Name, Secret: s.Secret, Environment: s.Environment})
		}
		want := &corev1.McpValueSets{}
		if err := protojson.Unmarshal(c.Want, want); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		want.Workspace = "repo"
		if got := Sets("repo", in); !proto.Equal(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", c.Name, got, want)
		}
	}
}
```

The fixture's workflows and `want` are written in protojson field names (`environmentExpression`, `state: "MCP_VALUE_STATE_MISSING"`), so both runtimes read them with their protobuf JSON decoders (`SwiftProtobuf`'s `init(jsonString:)` in Swift).

- [ ] **Step 3: Run it**

Run: `cd core && go test ./internal/valuesets/`
Expected: build failure (`Sets` missing).

- [ ] **Step 4: Implement `sets.go`**

Port `rebuild()` from `apps/macos/Runnir/Features/Desktop/WorkspaceValues.swift` (lines with `namedByJobs`, `placed`, `readers`, `needed`, the row states) into Go:

```go
// Package valuesets says, for runnir_list_value_sets without the app, what
// the app's Secrets and Variables pane shows: per set, the names the
// workflows read and whether each is saved, comes from the Repository, is
// missing or not needed. contracts/fixtures/value-sets.json holds it to the
// app's WorkspaceValuesModel.
package valuesets

import (
	"path"
	"slices"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
)

const Repository = "Repository"

type Input struct {
	Workflows    []*corev1.Workflow
	Environments []string
	Saved        []keychain.Key
	Variables    map[keychain.Key]string
}

type placedJob struct {
	file        string
	job         *corev1.Job
	environment string
}

func Sets(workspace string, in Input) *corev1.McpValueSets {
	saved := map[keychain.Key]bool{}
	savedIn := map[string]bool{}
	for _, key := range in.Saved {
		saved[key] = true
		if key.Environment != "" {
			savedIn[key.Environment] = true
		}
	}
	type fileJob struct {
		file string
		job  *corev1.Job
	}
	var jobs []fileJob
	namedByJobs := map[string]bool{}
	for _, workflow := range in.Workflows {
		for _, job := range workflow.GetJobs() {
			jobs = append(jobs, fileJob{path.Base(workflow.GetId()), job})
			if job.GetEnvironment() != "" {
				namedByJobs[job.GetEnvironment()] = true
			}
		}
	}
	named := map[string]bool{}
	if in.Environments != nil {
		for _, e := range in.Environments {
			named[e] = true
		}
	} else {
		named = namedByJobs
	}
	namedSorted := sortedKeys(named)
	environments := map[string]bool{}
	for e := range named {
		environments[e] = true
	}
	for e := range savedIn {
		environments[e] = true
	}
	var placed []placedJob
	for _, j := range jobs {
		if j.job.GetEnvironmentExpression() && len(named) > 0 {
			for _, e := range namedSorted {
				placed = append(placed, placedJob{j.file, j.job, e})
			}
			continue
		}
		placed = append(placed, placedJob{j.file, j.job, j.job.GetEnvironment()})
	}
	readers := func(set string) map[keychain.Key]bool {
		out := map[keychain.Key]bool{}
		add := func(names []string, secret bool) {
			for _, name := range names {
				out[keychain.Key{Name: name, Secret: secret, Environment: set}] = true
			}
		}
		if set != "" {
			for _, p := range placed {
				if p.environment == set {
					add(p.job.GetSecrets(), true)
					add(p.job.GetVariables(), false)
				}
			}
			return out
		}
		for _, workflow := range in.Workflows {
			add(workflow.GetSecrets(), true)
			add(workflow.GetVariables(), false)
		}
		return out
	}
	needed := func(key keychain.Key) bool {
		reading := 0
		for _, p := range placed {
			names := p.job.GetVariables()
			if key.Secret {
				names = p.job.GetSecrets()
			}
			if !slices.Contains(names, key.Name) {
				continue
			}
			reading++
			if p.environment == "" || !saved[keychain.Key{Name: key.Name, Secret: key.Secret, Environment: p.environment}] {
				return true
			}
		}
		return reading == 0
	}
	out := &corev1.McpValueSets{Workspace: workspace}
	for _, set := range append([]string{""}, sortedFold(environments)...) {
		name := set
		if set == "" {
			name = Repository
		}
		entry := &corev1.McpValueSet{Name: name, Stale: set != "" && savedIn[set] && !named[set]}
		keys := readers(set)
		for _, key := range sortedKeyList(keys) {
			state := corev1.McpValueState_MCP_VALUE_STATE_MISSING
			repositoryKey := keychain.Key{Name: key.Name, Secret: key.Secret}
			switch {
			case saved[key]:
				state = corev1.McpValueState_MCP_VALUE_STATE_SAVED
			case set != "" && saved[repositoryKey]:
				state = corev1.McpValueState_MCP_VALUE_STATE_FROM_REPOSITORY
			case set == "" && !needed(key):
				state = corev1.McpValueState_MCP_VALUE_STATE_NOT_NEEDED
			}
			value := ""
			if !key.Secret && saved[key] {
				value = in.Variables[key]
			}
			entry.Names = append(entry.Names, &corev1.McpValueName{Name: key.Name, Secret: key.Secret, State: state, Value: value})
		}
		out.Sets = append(out.Sets, entry)
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// sortedFold sorts ignoring case, as the app's environment picker.
func sortedFold(m map[string]bool) []string {
	out := sortedKeys(m)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// sortedKeyList orders as LocalRunValueKey: name, then kind ("secret" before "variable").
func sortedKeyList(m map[keychain.Key]bool) []keychain.Key {
	out := make([]keychain.Key, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Secret && !out[j].Secret
	})
	return out
}
```

`McpValueSetsBuilder` lists `secrets` before `variables` (`model.secrets + model.variables`), not by name across kinds: match that order instead of `sortedKeyList`'s if the fixture says so (all secrets sorted by name, then all variables).

- [ ] **Step 5: Write the Swift side of the fixture**

`apps/macos/RunnirTests/ValueSetsFixtureTests.swift` reads the same file (path from `#filePath`: `../../../contracts/fixtures/value-sets.json`), builds `CoreWorkflow`s from each case's workflows (through the generated `Runnir_Core_V1_Workflow(jsonString:)` and the mapping `GRPCCoreService` uses; find it with `grep -n "func workflow(from\|CoreWorkflow(" apps/macos/Runnir/IPC/*.swift`), fills an `InMemoryLocalRunValueStore` with the saved keys, runs `WorkspaceValuesModel.load`, `update(environments:)` when the case has environments, and `McpValueSetsBuilder.sets(of:workspace:)`, and compares each set's name, stale flag and names (name, secret, state) with `want`.

- [ ] **Step 6: Run both**

Run the Go test and the app's unit tests.
Expected: both pass. A difference means the fixture or the port is wrong: fix it so the Swift test passes unchanged, then the Go code.

- [ ] **Step 7: Commit**

```bash
git add contracts/fixtures core/internal/valuesets apps/macos/RunnirTests/ValueSetsFixtureTests.swift
git commit -S -m "Core: value sets computed without the app, held to the app's by one fixture"
```

---

### Task 6: The headless app reads, lists and saves through a store

**Files:**
- Create: `core/internal/headless/values.go`, `core/internal/headless/values_test.go`
- Modify: `core/internal/headless/app.go` (`Options`, `Core`, `RunValues`, `List`, `Set`), `core/internal/server/standalone.go` (`Workflows`, `Environments`)

**Interfaces:**
- Consumes: `keychain.Values` methods (Task 4) through an interface; `valuesets.Sets` (Task 5).
- Produces:

```go
// In package headless.
type Store interface {
	Keys(ctx context.Context, workspaceID string) ([]keychain.Key, error)
	Read(ctx context.Context, workspaceID string, keys []keychain.Key) (map[keychain.Key]string, []keychain.Key, error)
	Save(ctx context.Context, workspaceID string, key keychain.Key, value string) error
}

// Options gains:
	// Store keeps saved values; nil: none here (NoStore says why).
	Store   Store
	NoStore string
	// SaveValues answers before values are saved: nil for a yes. Without
	// it the answer is NoSave.
	SaveValues func(ctx context.Context, set string, secrets, variables []string) error
	NoSave     string

// Core gains:
	Workflows(ctx context.Context, repositoryID string) ([]*corev1.Workflow, error)
	Environments(ctx context.Context, repositoryID string) ([]string, error)

// In package server:
func (s *Standalone) Workflows(ctx context.Context, repositoryID string) ([]*corev1.Workflow, error)
func (s *Standalone) Environments(ctx context.Context, repositoryID string) ([]string, error)
```

- [ ] **Step 1: Write the failing tests**

`values_test.go` with a fake `Core` (reuse the fake in `app_test.go`: add `workflows` and `environments` fields to it) and a fake `Store` (a map). Tests:

```go
func TestRunValuesComeFromTheStore(t *testing.T) {
	store := &fakeStore{values: map[keychain.Key]string{{Name: "API_KEY", Secret: true}: "s3cret"}, refuse: map[keychain.Key]bool{{Name: "LOCKED", Secret: true}: true}}
	app := New(fakeCoreFor(t), Options{Folder: repoFolder(t), Store: store})
	got, err := app.RunValues(context.Background(), "cli", repoFolder(t), []*corev1.McpValueKey{
		{Name: "API_KEY", Secret: true}, {Name: "LOCKED", Secret: true}, {Name: "NONE"}})
	if err != nil || len(got.GetValues()) != 1 || got.GetValues()[0].GetValue() != "s3cret" || len(got.GetRefused()) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestWithoutAStoreNothingIsSavedAndListingSaysWhy(t *testing.T) {
	app := New(fakeCoreFor(t), Options{Folder: repoFolder(t), NoStore: "no helper here"})
	if got, err := app.RunValues(context.Background(), "cli", repoFolder(t), []*corev1.McpValueKey{{Name: "A"}}); err != nil || len(got.GetValues()) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	sets, err := app.List(context.Background(), "cli", repoFolder(t))
	if err != nil || sets.GetSets()[0].GetName() != "Repository" {
		t.Fatalf("names without saved values: %v %v", sets, err)
	}
	_, err = app.Set(context.Background(), &corev1.McpRequest{Repository: repoFolder(t), Set: "Repository", Secrets: []*corev1.McpValue{{Name: "A", Value: "x"}}})
	if refusal := mcpbridge.Refusal(""); !errors.As(err, &refusal) || !strings.Contains(err.Error(), "no helper here") {
		t.Fatal(err)
	}
}

func TestSavingAsksFirstAndNamesNoValue(t *testing.T) {
	store := &fakeStore{values: map[keychain.Key]string{}}
	var asked []string
	app := New(fakeCoreFor(t), Options{Folder: repoFolder(t), Store: store,
		SaveValues: func(_ context.Context, set string, secrets, variables []string) error {
			asked = append(append([]string{set}, secrets...), variables...)
			return nil
		}})
	saved, err := app.Set(context.Background(), &corev1.McpRequest{Repository: repoFolder(t), Set: "production",
		Secrets: []*corev1.McpValue{{Name: "api_key", Value: "s3cret"}}, Variables: []*corev1.McpValue{{Name: "REGION", Value: "eu"}}})
	if err != nil || saved.GetSet() != "production" || strings.Join(asked, " ") != "production API_KEY REGION" {
		t.Fatalf("%v %v %v", saved, asked, err)
	}
	if store.values[keychain.Key{Name: "API_KEY", Secret: true, Environment: "production"}] != "s3cret" {
		t.Fatal("not saved in production")
	}
}

func TestAnUnknownSetIsRefusedBeforeAsking(t *testing.T) {
	app := New(fakeCoreFor(t), Options{Folder: repoFolder(t), Store: &fakeStore{},
		SaveValues: func(context.Context, string, []string, []string) error { t.Fatal("asked"); return nil }})
	_, err := app.Set(context.Background(), &corev1.McpRequest{Repository: repoFolder(t), Set: "qa", Variables: []*corev1.McpValue{{Name: "A", Value: "1"}}})
	if err == nil || !strings.Contains(err.Error(), "has no set named qa. Its sets: Repository, production") {
		t.Fatal(err)
	}
}
```

`fakeCoreFor` answers one workflow whose job `deploy` has `environment: production` and reads `secrets.API_KEY` and `vars.REGION`, and `Environments` `[production]`.

- [ ] **Step 2: Run them**

Run: `cd core && go test ./internal/headless/`
Expected: build failures.

- [ ] **Step 3: Implement**

In `server/standalone.go`:

```go
// Workflows are the open repository's workflows.
func (s *Standalone) Workflows(ctx context.Context, repositoryID string) ([]*corev1.Workflow, error) {
	response, err := s.parts.core.ListWorkflows(ctx, &corev1.ListWorkflowsRequest{RepositoryId: repositoryID})
	if err != nil {
		return nil, err
	}
	return response.GetWorkflows(), nil
}

// Environments a local run of the repository can take.
func (s *Standalone) Environments(ctx context.Context, repositoryID string) ([]string, error) {
	response, err := s.parts.core.ListEnvironments(ctx, &corev1.ListEnvironmentsRequest{RepositoryId: repositoryID})
	if err != nil {
		return nil, err
	}
	return response.GetNames(), nil
}
```

`headless/values.go`:

```go
package headless

import (
	"context"
	"errors"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/valuesets"
)

type Store interface {
	Keys(ctx context.Context, workspaceID string) ([]keychain.Key, error)
	Read(ctx context.Context, workspaceID string, keys []keychain.Key) (map[keychain.Key]string, []keychain.Key, error)
	Save(ctx context.Context, workspaceID string, key keychain.Key, value string) error
}

const (
	noStore = "Saved values need Runnir's Keychain helper, which is not here. Pass values for one run with --secret-file, --var-file, --secret or --var."
	noSave  = "Saving values needs a yes, and nobody can be asked here."
)

func keyOf(k *corev1.McpValueKey) keychain.Key {
	return keychain.Key{Name: k.GetName(), Secret: k.GetSecret(), Environment: k.GetEnvironment()}
}

// RunValues reads the saved values of keys; without a store none is saved.
func (a *App) RunValues(ctx context.Context, _, repository string, asked []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	if a.options.Store == nil || len(asked) == 0 {
		return &corev1.McpRunValues{}, nil
	}
	opened, err := a.Open(ctx, "", repository, false)
	if err != nil {
		return nil, err
	}
	keys := make([]keychain.Key, 0, len(asked))
	for _, k := range asked {
		keys = append(keys, keyOf(k))
	}
	values, refused, err := a.options.Store.Read(ctx, opened.GetWorkspace().GetWorkspaceId(), keys)
	if err != nil {
		return nil, mcpbridge.Refusal(storeSentence(err))
	}
	out := &corev1.McpRunValues{}
	for _, k := range asked {
		if value, ok := values[keyOf(k)]; ok {
			out.Values = append(out.Values, &corev1.McpStoredValue{Key: k, Value: value})
		}
	}
	for _, k := range refused {
		out.Refused = append(out.Refused, &corev1.McpValueKey{Name: k.Name, Secret: k.Secret, Environment: k.Environment})
	}
	return out, nil
}

// storeSentence is the helper's own sentence, or a general one.
func storeSentence(err error) string {
	var problem keychain.Problem
	if errors.As(err, &problem) {
		return string(problem)
	}
	return "Keychain did not answer."
}

func (a *App) inputs(ctx context.Context, repository string) (*corev1.McpOpenedWorkspace, valuesets.Input, error) {
	opened, err := a.Open(ctx, "", repository, false)
	if err != nil {
		return nil, valuesets.Input{}, err
	}
	in := valuesets.Input{}
	if in.Workflows, err = a.core.Workflows(ctx, opened.GetRepositoryId()); err != nil {
		return nil, in, err
	}
	if in.Environments, err = a.core.Environments(ctx, opened.GetRepositoryId()); err != nil {
		in.Environments = nil
	}
	if a.options.Store == nil {
		return opened, in, nil
	}
	id := opened.GetWorkspace().GetWorkspaceId()
	if in.Saved, err = a.options.Store.Keys(ctx, id); err != nil {
		return nil, in, mcpbridge.Refusal(storeSentence(err))
	}
	var variables []keychain.Key
	for _, key := range in.Saved {
		if !key.Secret {
			variables = append(variables, key)
		}
	}
	if len(variables) > 0 {
		in.Variables, _, _ = a.options.Store.Read(ctx, id, variables)
	}
	return opened, in, nil
}

func (a *App) List(ctx context.Context, _, repository string) (*corev1.McpValueSets, error) {
	opened, in, err := a.inputs(ctx, repository)
	if err != nil {
		return nil, err
	}
	return valuesets.Sets(opened.GetWorkspace().GetName(), in), nil
}

func (a *App) Set(ctx context.Context, request *corev1.McpRequest) (*corev1.McpSavedValues, error) {
	if a.options.Store == nil {
		return nil, mcpbridge.Refusal(firstOf(a.options.NoStore, noStore))
	}
	opened, in, err := a.inputs(ctx, request.GetRepository())
	if err != nil {
		return nil, err
	}
	sets := valuesets.Sets(opened.GetWorkspace().GetName(), in)
	asked := strings.TrimSpace(request.GetSet())
	environment, found := "", false
	var names []string
	for _, set := range sets.GetSets() {
		names = append(names, set.GetName())
		if strings.EqualFold(set.GetName(), asked) {
			found = true
			if set.GetName() != valuesets.Repository {
				environment = set.GetName()
			}
		}
	}
	if !found {
		return nil, mcpbridge.Refusal(opened.GetWorkspace().GetName() + " has no set named " + asked + ". Its sets: " + strings.Join(names, ", ") + ".")
	}
	type entry struct {
		key   keychain.Key
		value string
	}
	var entries []entry
	var secrets, variables []string
	seen := map[string]bool{}
	for _, list := range []struct {
		values []*corev1.McpValue
		secret bool
	}{{request.GetSecrets(), true}, {request.GetVariables(), false}} {
		for _, v := range list.values {
			name := strings.ToUpper(v.GetName())
			if seen[name] {
				return nil, mcpbridge.Refusal(name + " is given more than once (names are not case-sensitive).")
			}
			seen[name] = true
			entries = append(entries, entry{keychain.Key{Name: name, Secret: list.secret, Environment: environment}, v.GetValue()})
			if list.secret {
				secrets = append(secrets, name)
			} else {
				variables = append(variables, name)
			}
		}
	}
	sort.Strings(secrets)
	sort.Strings(variables)
	setName := firstOf(environment, valuesets.Repository)
	switch {
	case a.options.SaveValues != nil:
		if err := a.options.SaveValues(ctx, setName, secrets, variables); err != nil {
			return nil, err
		}
	default:
		return nil, mcpbridge.Refusal(firstOf(a.options.NoSave, noSave))
	}
	id := opened.GetWorkspace().GetWorkspaceId()
	var done []string
	for _, e := range entries {
		if err := a.options.Store.Save(ctx, id, e.key, e.value); err != nil {
			if len(done) == 0 {
				return nil, mcpbridge.Refusal("Keychain did not save " + e.key.Name + "; nothing was saved.")
			}
			return nil, mcpbridge.Refusal("Keychain did not save " + e.key.Name + "; saved before it: " + strings.Join(done, ", ") + ".")
		}
		done = append(done, e.key.Name)
	}
	return &corev1.McpSavedValues{Workspace: opened.GetWorkspace().GetName(), Set: setName, Secrets: secrets, Variables: variables}, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
```

In `app.go`, delete the old `RunValues`, `List`, `Set` and the `noValues` constant, add `Store`, `NoStore`, `SaveValues`, `NoSave` to `Options` with the comments from the Interfaces block, and add `Workflows` and `Environments` to the `Core` interface.

- [ ] **Step 4: Run the tests, vet, cross-build**

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add core/internal/headless core/internal/server/standalone.go
git commit -S -m "Core: without the app, saved values are read, listed and saved through a store"
```

---

### Task 7: `runnir values` and `runnir mcp --allow-values`

**Files:**
- Create: `core/internal/cli/values.go`, `core/internal/cli/values_test.go`
- Modify: `core/internal/cli/commands.go`, `commands_test.go` (empty `later`), `connect.go`, `run.go`, `doctor.go`, `core/cmd/runnir/main.go`

**Interfaces:**
- Consumes: `keychain.Find`, `keychain.New`, `keychain.NewValues` (Task 4), `headless.Options.Store/SaveValues` (Task 6).
- Produces: commands `values list` (tool `runnir_list_value_sets`) and `values set SET` (tool `runnir_set_values`, positional `set`, own flags `from-file`, `secret`, `var`); `Settings.Store func(ctx) (headless.Store, string)`; `mcp --allow-values`.

- [ ] **Step 1: Write the failing tests**

`values_test.go`:

```go
func TestValuesSetReadsFilesTheEnvironmentAndPairs(t *testing.T) {
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.SetValues: {structured(`{"workspace":"repo","set":"Repository","secrets":["API_KEY","TOKEN"],"variables":["REGION"]}`)},
	}}
	connectTo(t, bridge)
	dir := t.TempDir()
	file := filepath.Join(dir, "values.env")
	if err := os.WriteFile(file, []byte("API_KEY=one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := Run(context.Background(), []string{"values", "set", "Repository", "--from-file", file, "--secret", "TOKEN", "--var", "REGION=eu"},
		&out, &diagnostics, Settings{Folder: "/repo", Env: func(name string) string { return map[string]string{"TOKEN": "t"}[name] }})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	args := bridge.args[0]
	secrets, _ := args["secrets"].(map[string]any)
	variables, _ := args["variables"].(map[string]any)
	if secrets["API_KEY"] != "one" || secrets["TOKEN"] != "t" || variables["REGION"] != "eu" || args["set"] != "Repository" {
		t.Fatalf("arguments %v", args)
	}
	if strings.Contains(out.String()+diagnostics.String(), "one") {
		t.Fatal("a value was printed")
	}
}

func TestValuesSetNeedsSomething(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"values", "set", "Repository"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 2 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(diagnostics.String(), "--from-file, --secret or --var") {
		t.Fatal(diagnostics.String())
	}
}

func TestTheSaveQuestionNamesNoValue(t *testing.T) {
	var asked bytes.Buffer
	ask, why := saveValues(Settings{Terminal: &Terminal{In: strings.NewReader("y\n"), Out: &asked}})
	if ask == nil || why != "" {
		t.Fatal(why)
	}
	if err := ask(context.Background(), "production", []string{"API_KEY"}, []string{"REGION"}); err != nil {
		t.Fatal(err)
	}
	if asked.String() != "Save secrets API_KEY and variables REGION into production in Keychain? [y/N] " {
		t.Fatalf("%q", asked.String())
	}
	if ask, why := saveValues(Settings{}); ask != nil || !strings.Contains(why, "--yes") {
		t.Fatal(why)
	}
}
```

In `commands_test.go`, empty `later` (both tools now have commands).

- [ ] **Step 2: Run them**

Run: `cd core && go test ./internal/cli/`
Expected: failures (`values` unknown, `saveValues` missing, `TestEveryToolHasACommand` failing on `later`).

- [ ] **Step 3: Implement**

In `commands.go` add to `Commands` (keep the slice sorted by words):

```go
	{Words: []string{"values", "list"}, Tool: mcptools.ListValueSets, Summary: "The values of local runs: names, and whether each is saved"},
	{Words: []string{"values", "set"}, Tool: mcptools.SetValues, Positional: []string{"set"}, Own: valuesSetFlags,
		Summary: "Save values for local runs into a set"},
```

and:

```go
// valuesSetFlags are `runnir values set`'s own flags: values from a dotenv
// file, from the environment by name, and NAME=VALUE pairs.
var valuesSetFlags = map[string]bool{"from-file": true, "secret": true, "var": true}
```

extend `hidden` with `mcptools.SetValues: {"secrets", "variables"}`.

`values.go`:

```go
package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/values"
)

// setArguments fills runnir_set_values' secrets and variables from
// `values set`'s own flags. A file's names are secrets: a variable is
// given with --var.
func setArguments(parsed Parsed, env func(string) string, readFile func(string) ([]byte, error)) (map[string]any, error) {
	sources := values.Sources{SecretFiles: parsed.Own["from-file"], SecretNames: parsed.Own["secret"], Vars: parsed.Own["var"]}
	secrets, variables, err := sources.Given(env, readFile)
	var problem values.Problem
	if errors.As(err, &problem) {
		return nil, UsageError(problem)
	}
	if err != nil {
		return nil, err
	}
	if len(secrets)+len(variables) == 0 {
		return nil, UsageError("Give the values to save with --from-file, --secret or --var.")
	}
	out := parsed.Arguments
	if len(secrets) > 0 {
		out["secrets"] = secrets
	}
	if len(variables) > 0 {
		out["variables"] = variables
	}
	return out, nil
}

// saveValues is the standalone command's answer before values are saved:
// --yes, else a question in the terminal that names the set and the
// names, never a value.
func saveValues(settings Settings) (func(context.Context, string, []string, []string) error, string) {
	switch {
	case settings.Yes:
		return func(context.Context, string, []string, []string) error { return nil }, ""
	case settings.Terminal == nil:
		return nil, "Saving values needs a yes: run the command in a terminal, or pass --yes."
	}
	terminal := settings.Terminal
	return func(ctx context.Context, set string, secrets, variables []string) error {
		var parts []string
		if len(secrets) > 0 {
			parts = append(parts, "secrets "+strings.Join(secrets, ", "))
		}
		if len(variables) > 0 {
			parts = append(parts, "variables "+strings.Join(variables, ", "))
		}
		fmt.Fprintf(terminal.Out, "Save %s into %s in Keychain? [y/N] ", strings.Join(parts, " and "), set)
		answered := make(chan string, 1)
		go func() {
			line, _ := bufio.NewReader(terminal.In).ReadString('\n')
			answered <- line
		}()
		select {
		case <-ctx.Done():
			fmt.Fprintln(terminal.Out)
			return mcpbridge.Refusal("Cancelled; nothing was saved.")
		case line := <-answered:
			if answer := strings.ToLower(strings.TrimSpace(line)); answer == "y" || answer == "yes" {
				return nil
			}
			return mcpbridge.Refusal("Not confirmed; nothing was saved.")
		}
	}, ""
}
```

Note: the dotenv file's names all become secrets. If the user wants a variable from a file, `--var` is the way. Write this into the command's summary line in `Usage()` and `docs/architecture/mcp.md` (Task 10).

In `run.go`, next to the `StartLocalRun` branch that calls `startArguments`:

```go
	if err == nil && command.Tool == mcptools.SetValues {
		parsed.Arguments, err = setArguments(parsed, env, os.ReadFile)
	}
```

(hoist the `env` default out of the `StartLocalRun` branch so both use it).

In `connect.go`:
- `Settings` gains `Store func(ctx context.Context) (headless.Store, string)`: nil means "find the helper" (`defaultStore`).
- `defaultStore`:

```go
// defaultStore is the Keychain helper next to runnir, or why there is
// none.
func defaultStore(ctx context.Context) (headless.Store, string) {
	helper := keychain.Find()
	if helper == nil {
		return nil, "Saved values need Runnir's Keychain helper, which comes with runnir on a Mac. Pass values for one run with --secret-file, --var-file, --secret or --var."
	}
	values, err := keychain.NewValues(ctx, keychain.New(helper))
	if err != nil {
		var problem keychain.Problem
		if errors.As(err, &problem) {
			return nil, string(problem)
		}
		return nil, "Runnir's Keychain helper did not answer."
	}
	return values, ""
}
```

- in `Connect`, before `headless.New`: `store, noStore := storeOf(ctx, settings)`; `save, noSave := saveValues(settings)`; pass `Store: store, NoStore: noStore, SaveValues: save, NoSave: noSave` to the in-process app. The `others` app of an attached start (part 2) gets `Store: store` and `NoSave: "Values are saved only from the terminal of the command."`.

In `main.go` `serveHeadless`: the background Core gets the store (`cli.DefaultStore`, export it) and `NoSave: "Runnir's background Core cannot ask before saving values. Run runnir values set in a terminal."`. In the `mcp` command: a flag `--allow-values` ("save values without asking: the standalone MCP server has nobody to ask"); standalone, pass `SaveValues: func(...) error { return nil }` when set, otherwise `NoSave: "Saving values from an MCP client needs runnir mcp --allow-values, or the Runnir app."`. Read how part 2 wired `--allow-unsandboxed-macos` there and do the same.

In `doctor.go`, after the background Core line, when `connection.Readiness != nil` (standalone):

```go
		if _, why := storeOf(ctx, settings); why == "" {
			fmt.Fprintln(out, "Keychain helper: answers (saved values are shared with the Runnir app)")
		} else {
			fmt.Fprintln(out, "Keychain helper: "+why)
		}
```

- [ ] **Step 4: Run the tests, vet, cross-build**

Expected: PASS. `TestEveryToolHasACommand` passes with an empty `later`; delete the `later` map and its checks if it is empty and no longer needed.

- [ ] **Step 5: Commit**

```bash
git add core/internal/cli core/cmd/runnir
git commit -S -m "Core: runnir values list and set; runnir mcp --allow-values"
```

---

### Task 8: The app's sign-in and Enterprise servers as token sources

**Files:**
- Modify: `core/internal/github/clitoken.go`, `clitoken_test.go`, `core/internal/server/standalone.go`, `core/internal/cli/connect.go`, `core/internal/cli/doctor.go`
- Create: `core/internal/cli/servers.go`, `servers_test.go`

**Interfaces:**
- Consumes: `keychain.SignIn` (Task 4).
- Produces:

```go
// In package github.
// Server is where a token goes: "" ID and empty URLs for github.com.
// EnterpriseToken finds a token for an Enterprise host:
// GH_ENTERPRISE_TOKEN, GITHUB_ENTERPRISE_TOKEN, then gh for that host.
func EnterpriseToken(ctx context.Context, env func(string) string, gh func(ctx context.Context, args ...string) (string, error), host string) (token, source string)

// In package server.
// SetGitHubServerToken gives the Core an Enterprise server's token.
func (s *Standalone) SetGitHubServerToken(token string, server *corev1.GithubServer) error

// In package cli.
// enterpriseServer is the server of a web host: the app's entry in
// github-servers.json, or one made from the host.
func enterpriseServer(dataDir, host string) *corev1.GithubServer
// originHost is the host of the working tree's origin; "" when none.
func originHost(folder string) string
```

- [ ] **Step 1: Write the failing tests**

`clitoken_test.go`:

```go
func TestEnterpriseTokensInOrder(t *testing.T) {
	env := map[string]string{"GITHUB_ENTERPRISE_TOKEN": "b"}
	var asked []string
	gh := func(_ context.Context, args ...string) (string, error) { asked = args; return "c\n", nil }
	if token, source := EnterpriseToken(context.Background(), func(n string) string { return env[n] }, gh, "ghe.example.com"); token != "b" || source != "GITHUB_ENTERPRISE_TOKEN" {
		t.Fatal(token, source)
	}
	env = map[string]string{}
	if token, source := EnterpriseToken(context.Background(), func(n string) string { return env[n] }, gh, "ghe.example.com"); token != "c" || source != "gh" ||
		strings.Join(asked, " ") != "auth token --hostname ghe.example.com" {
		t.Fatal(token, source, asked)
	}
}
```

`servers_test.go`:

```go
func TestAnEnterpriseServerComesFromTheAppOrTheHost(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "github-servers.json"), []byte(`{"version":1,"servers":[{"id":"8E1C2A57-1111-4D7E-9C3B-2A1F0E9D8C7B","name":"Work",
"webURL":"https://ghe.example.com","apiURL":"https://ghe.example.com/api/v3","login":"me"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	known := enterpriseServer(data, "ghe.example.com")
	if known.GetId() != "8e1c2a57-1111-4d7e-9c3b-2a1f0e9d8c7b" || known.GetApiUrl() != "https://ghe.example.com/api/v3" {
		t.Fatal(known)
	}
	other := enterpriseServer(data, "git.other.org")
	if other.GetApiUrl() != "https://git.other.org/api/v3" || other.GetWebHost() != "git.other.org" || len(other.GetId()) != 36 {
		t.Fatal(other)
	}
	if again := enterpriseServer(data, "git.other.org"); again.GetId() != other.GetId() {
		t.Fatal("the id of a host changed")
	}
}

func TestTheOriginHostIsRead(t *testing.T) {
	tree := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tree, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := "[remote \"origin\"]\n\turl = git@ghe.example.com:team/repo.git\n"
	if err := os.WriteFile(filepath.Join(tree, ".git", "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := originHost(tree); got != "ghe.example.com" {
		t.Fatal(got)
	}
}
```

In `connect_test.go` (or the file that tests token sources of part 1), add: with a fake `Settings.SignIn` that returns `"ghu_app"`, and no environment or `gh`, the connection's `TokenSource` is `"the Runnir app's sign-in"`; with an expired sign-in the CLI's refusal mentions "open Runnir to renew it".

- [ ] **Step 2: Run them**

Expected: build failures.

- [ ] **Step 3: Implement**

`clitoken.go` gains:

```go
// EnterpriseToken finds a token for an Enterprise server's host, as gh
// does: GH_ENTERPRISE_TOKEN, GITHUB_ENTERPRISE_TOKEN, then gh's own.
func EnterpriseToken(ctx context.Context, env func(string) string, gh func(ctx context.Context, args ...string) (string, error), host string) (token, source string) {
	for _, name := range []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		if value := strings.TrimSpace(env(name)); value != "" {
			return value, name
		}
	}
	if out, err := gh(ctx, "auth", "token", "--hostname", host); err == nil {
		if value := strings.TrimSpace(out); value != "" {
			return value, "gh"
		}
	}
	return "", ""
}
```

`standalone.go` gains:

```go
func (s *Standalone) SetGitHubServerToken(token string, server *corev1.GithubServer) error {
	_, err := s.parts.core.SetGitHubCredential(context.Background(), &corev1.SetGitHubCredentialRequest{Token: token, Server: server})
	return err
}
```

`servers.go`:

```go
package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/headless"
)

// enterpriseServer is the server of a web host: the app's entry when the
// app added it, so the app's sign-in for it is found, otherwise one made
// from the host with an id the host always gives.
func enterpriseServer(dataDir, host string) *corev1.GithubServer {
	var file struct {
		Servers []struct {
			ID     string `json:"id"`
			WebURL string `json:"webURL"`
			APIURL string `json:"apiURL"`
		} `json:"servers"`
	}
	if data, err := os.ReadFile(filepath.Join(dataDir, "github-servers.json")); err == nil && len(data) <= 64<<10 {
		_ = json.Unmarshal(data, &file)
	}
	for _, s := range file.Servers {
		if web, err := url.Parse(s.WebURL); err == nil && strings.EqualFold(web.Hostname(), host) {
			return &corev1.GithubServer{Id: strings.ToLower(s.ID), ApiUrl: s.APIURL, WebHost: strings.ToLower(host)}
		}
	}
	sum := sha256.Sum256([]byte("runnir-cli:" + strings.ToLower(host)))
	id := fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
	return &corev1.GithubServer{Id: id, ApiUrl: "https://" + strings.ToLower(host) + "/api/v3", WebHost: strings.ToLower(host)}
}

var originURL = regexp.MustCompile(`(?m)^\[remote "origin"\][^\[]*?^\s*url\s*=\s*(\S+)`)

// originHost is the host of the working tree's origin, from .git/config;
// "" when there is none. A linked working tree's .git file is followed to
// its common folder.
func originHost(folder string) string {
	tree, err := headless.WorkingTree(folder)
	if err != nil {
		return ""
	}
	config := filepath.Join(tree, ".git", "config")
	if data, err := os.ReadFile(filepath.Join(tree, ".git")); err == nil {
		gitdir := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
		if !filepath.IsAbs(gitdir) {
			gitdir = filepath.Join(tree, gitdir)
		}
		common := gitdir
		if c, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
			common = filepath.Join(gitdir, strings.TrimSpace(string(c)))
		}
		config = filepath.Join(common, "config")
	}
	data, err := os.ReadFile(config)
	if err != nil {
		return ""
	}
	match := originURL.FindSubmatch(data)
	if match == nil {
		return ""
	}
	raw := string(match[1])
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return strings.ToLower(u.Hostname())
	}
	// scp-like: git@host:owner/name.git
	if at := strings.Index(raw, "@"); at >= 0 {
		raw = raw[at+1:]
	}
	host, _, _ := strings.Cut(raw, ":")
	return strings.ToLower(host)
}
```

Read how the Core parses origins (`grep -rn "OriginHost" core/internal/repository | head`) and use that parser instead if it is exported or can be: the Core's own rules win over this sketch.

In `connect.go`, after github.com's token (part 1):
1. When github.com has no token from the environment or `gh`, and the store's helper answers (Task 7's `storeOf`), read `keychain.SignIn(ctx, client, prefix, "", time.Now())`. A token sets `TokenSource = "the Runnir app's sign-in"`; a problem is kept in `connection.TokenProblem` and printed by the refusal line that today says "No GitHub token was found…".
2. `host := originHost(settings.Folder)`; when it is not empty and not `github.com`: `server := enterpriseServer(settings.DataDir, host)`, `token, source := github.EnterpriseToken(ctx, env, gh, host)`, else the app's sign-in for `server.Id`; then `core.SetGitHubServerToken(token, server)`. `connection.EnterpriseSource` names the source for `doctor`.

`Settings` gains `SignIn func(ctx context.Context, serverID string) (string, string)` for tests; nil uses the helper.

`doctor.go` prints the Enterprise line: `GitHub (ghe.example.com): token from GH_ENTERPRISE_TOKEN` or `GitHub (ghe.example.com): no token: set GH_ENTERPRISE_TOKEN or sign in with gh auth login --hostname ghe.example.com`.

The background Core never gets a token (part 2): `serveHeadless` stays as it is.

- [ ] **Step 4: Run the tests, vet, cross-build**

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add core/internal/github core/internal/server/standalone.go core/internal/cli
git commit -S -m "Core: the app's sign-in and Enterprise servers as the CLI's token sources"
```

---

### Task 9: Try it by hand

Nothing here is a code change unless something fails. Record every result for Task 10, including what was not tried.

- [ ] **Step 1: Build and sign**

```bash
cd core && CGO_ENABLED=0 go build -o ../build/cli3/runnir ./cmd/runnir && cd ..
scripts/sign-binary.sh build/cli3/runnir com.runnir.cli   # Developer ID, hardened runtime; the helper checks the team
scripts/build-keychain-helper.sh dev build/cli3
cp build/cli2/act build/cli3/act 2>/dev/null || true
```

- [ ] **Step 2: The helper and the app together**

With the signed dev app of Task 3 (signed in, one value saved in Secrets and Variables of a demo repository):

```bash
cd <demo repository>
../build/cli3/runnir doctor --standalone      # Keychain helper: answers; token from the Runnir app's sign-in when GH_TOKEN is unset
../build/cli3/runnir values list --standalone # the value saved in the app shows as SAVED
../build/cli3/runnir values set Repository --var REGION=eu --standalone   # asks; answer y
```

Expected: the app's Secrets and Variables pane shows `REGION` after reopening it; `runnir local start --standalone` passes the saved secret (masked in the output).

- [ ] **Step 3: Refusals**

- `runnir values set` without a terminal (`</dev/null`) and without `--yes`: refused, exit 1.
- An unsigned `runnir` (`go build` without signing): `doctor` names the helper's refusal; `values set` is refused with it.
- `runnir mcp --standalone` without `--allow-values`: `runnir_set_values` refused with the sentence naming `--allow-values`.
- In a `--detach`ed run's background Core: `values list` works, `values set` is refused.

- [ ] **Step 4: Enterprise, if a server is reachable**

If no Enterprise server is reachable, record "not tried" and test only against a fake (`httptest`) in the unit tests.

- [ ] **Step 5: Where a formula would put it**

Repeat Task 1 Step 5 with the real `runnir` and helper: `Cellar/runnir-cli/0/libexec/{runnir,RunnirKeychain.app}` and `bin/runnir` a symlink; `values list` works through the symlink.

---

### Task 10: Documents

**Files:**
- Modify: `docs/decisions/0009-standalone-cli.md`, `docs/superpowers/specs/2026-12-08-standalone-cli-design.md`, `docs/architecture/mcp.md`, `docs/product/implementation-status.md`, `AGENTS.md` (only if a rule changed: the CLI still never stores a token; it now reads the app's sign-in on a Mac)

- [ ] **Step 1: Write what was built and tried**

- ADR 0009: a section "Saved Values And The Keychain Helper" with the decisions of this plan's table, the helper's five requests, the parent check by pid and why not an audit token, the shared group's name and where the team comes from, the order of token sources, Enterprise standalone; what was tried by hand (Task 9) and what was not.
- The spec: part 3 built on its date, with a link to this plan; the "Not Yet Verified" paragraph updated with the result of Task 1 Step 5.
- `docs/architecture/mcp.md`: `runnir values list|set` with `--from-file` (names become secrets), `--secret`, `--var`, `--yes`; `runnir mcp --allow-values`; `doctor`'s helper and Enterprise lines.
- `docs/product/implementation-status.md`: the CLI entry gains part 3 with "Tried" and "Not yet tried" as in part 2.

- [ ] **Step 2: Commit**

```bash
git add docs AGENTS.md
git commit -S -m "Docs: saved values without the app, the Keychain helper and the CLI's token sources"
```

---

### Task 11: The pull request

- [ ] **Step 1: Run everything**

From `core/`: `go test ./...`, `go vet ./...`, `GOOS=windows go vet ./...`, `CGO_ENABLED=0 GOOS=$os go build ./...` for `darwin`, `linux`, `windows`. From `apps/macos/RunnirKeychain`: `swift test`. The app: build and unit tests into `build/cli3`.

- [ ] **Step 2: CI for the helper**

Add a job step that runs `swift test --package-path apps/macos/RunnirKeychain` to the workflow that runs the app's unit tests on macOS (`grep -ln "RunnirTests" .github/workflows/*.yml`). Commit with prefix `Scripts:`.

- [ ] **Step 3: Push and open the pull request**

```bash
git push -u origin dilbarov/cli-values
gh pr create --title "Runnir CLI, part 3: saved values, the Keychain helper and more token sources" --body "<summary of the tasks, what was tried by hand and what was not, the user's portal step>"
```

No AI attribution in the body. Then `@codex review` and the review loop.
