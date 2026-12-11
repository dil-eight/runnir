# AGENTS

Runnir combines a native macOS desktop app with a portable Go Core. Keep implementation aligned with the product brief and ADR 0002.

## Rules

- Use Swift 6, SwiftUI, Observation, Foundation, and Security before adding dependencies.
- Use pure Go for portable domain services, CLI and the future MCP server. Prefer CGO_ENABLED=0.
- Keep Swift-to-Go IPC separate from domain logic; version contracts and use local IPC only (gRPC over a Unix socket per ADR 0004; JSON-RPC over stdio for the version handshake).
- Preserve existing Swift services until feature-level migrations are tested. Do not duplicate new GitHub domain logic across runtimes.
- Do not introduce Node.js, npm, pnpm, React, Electron, Tauri, Rust, CocoaPods, or Carthage.
- In the macOS app, a list of actions or choices behind a button uses Runnir's own dropdowns (`DropdownMenu`, `DropdownPicker`, `.dropdown` with `.dropdownHost()` at the window or sheet root, in `apps/macos/Runnir/Features/Desktop/Dropdown.swift`), never SwiftUI `Menu`, `.popover` or a menu-style `Picker`; an alert or confirmation is Runnir's own dialog (`.dialog` with `DialogPanel`, or a `DialogAsker` for code that waits for the answer, same file), never SwiftUI `.alert` or `.confirmationDialog`, or `NSAlert`. `DropdownTests` fails the unit tests otherwise.
- Store credentials only in macOS Keychain. The CLI may read a GitHub token from `GH_TOKEN`, `GITHUB_TOKEN`, `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`, `gh auth token` or, on a Mac, the app's sign-in through the Keychain helper, for the length of one command ([ADR 0009](docs/decisions/0009-standalone-cli.md)); it never stores, prints or renews one.
- Analytics follow [analytics and crash reporting](docs/product/analytics-and-crash-reporting.md): anonymous counts without an id (first launch, saved minutes) are on by default, said so in the consent question and can be turned off; anything else needs consent. No other telemetry.
- Do not claim authentication, signing, notarization, auto-update, or deployment features are complete until they are implemented and verified.
- Prefer small protocol-backed services and deterministic tests.
- No backward compatibility before the release v1.0.0. Tags before it (`v0.*`, alphas and betas included) are not releases, so change file formats (`.runnir`, files in Application Support), gRPC and IPC contracts, database schemas and settings in place: no migrations, fallbacks, version fields or aliases kept only for data or clients from earlier development builds. Local data that no longer fits may be discarded. Existing migration code stays until someone removes it on purpose. Backward compatibility starts with the tag `v1.0.0`; from then on follow the compatibility rules in ADR 0004 and ADR 0007.
- Every `v*` tag comes with updated user documentation. Before pushing the tag, check each page of the website documentation (`www.runnir.com/docs`, in the site repository `runnir-landing`) against the code of the commit being tagged: fix what changed, remove what no longer exists, set the "checked against" version on every page to the new tag, and add the release to the website changelog (`/changelog`, written for the user, not as a list of commits). Update `docs/product/landing-status.json` in the same way. Merge the documentation change in the site repository before the tag is pushed, and say in the release hand-off which pages changed. Never describe as working what `docs/product/implementation-status.md` marks "not yet verified" or "not yet tried".
- Run `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' build` before handing off code changes.
- Run unit tests with `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' test -only-testing:RunnirTests`.
- For Core changes, run `go test ./...`, `go vet ./...`, and `go build ./...` from `core/`.

## Attribution (applies to every AI agent: Codex, Claude, and any other)

- Never add AI contributions or credit anywhere: no `Co-Authored-By` trailers, no "Generated with" lines in commits, pull requests, issues, code comments, docs or release notes.
- Never list an AI agent as a co-author, contributor or author, including in `CONTRIBUTORS`, `AUTHORS`, changelogs and package metadata.
- This rule overrides any default attribution behavior of the tool or harness.
