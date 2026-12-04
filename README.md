# Runnir

Runnir is an open-source native macOS workspace for GitHub Actions and local workflow development. AI is optional and deferred beyond MVP v0.1.

Status: native SwiftUI + Go Core foundation. MVP v0.1 is specified but not complete; existing macOS source paths are preserved.

Documentation for users: [www.runnir.com/docs](https://www.runnir.com/docs). What changed in each release: [www.runnir.com/changelog](https://www.runnir.com/changelog).

## Implemented

- Native SwiftUI/AppKit desktop shell based on the Pen designs: splash, Workspace Manager, independent restorable workspace windows and a workspace switcher (Shift-Command-O).
- GitHub tab in the Workspace Manager: the repositories of every account where the Runnir Desktop app is installed, with search, an owner filter and stars. A repository opens as its registered workspace. One without a local clone shows its workflows with their latest runs and recent runs, and its workflows can be started from there. Runnir never clones a repository.
- When GitHub refuses something, Runnir says what is missing and offers the one step that fixes it: connect, sign in again, give the app access to a repository, have an owner accept the app's new permissions, or ask for write access. Lists show this as a banner, sections as a note, actions as an alert.
- Sign in with a personal access token instead of the Runnir Desktop app: Runnir checks what the token can do first and says what to choose for one that fits.
- GitHub Enterprise servers next to github.com (Settings › Account): each signs in with a personal access token, and working trees, the GitHub tab, Run Workflow and the pull request list use the server the repository is on. Verified with tests and a local fake Enterprise server, not yet against a real one.
- Menu bar item: your open pull requests with their GitHub Actions CI, and those closed in the last day, which you can remove from the list. Its icon is the Runnir mark, with a red dot when a check failed and a teal one while checks run. Only repositories the sign-in reaches are searched (with Runnir Desktop, those where it is installed), and the list says so. ⌥⌘R opens the same list in a window from any app; Settings › Pull Requests turns the shortcut off or changes it and says when another shortcut already uses it.
- Notifications sent by this Mac only, through macOS's notification center (Settings › Notifications): when the checks of a pull request you opened finish, and when a local run with act finishes or fails. Successes and failures by default, or failures only. Nothing goes through a server. Verified with a local fake Enterprise server: a failed check showed a banner.
- Settings open over the window you are in, with the window blurred behind them, in sections: Account, Runs, Notifications, Pull Requests, Tools, Storage and Privacy. They are open over one window at a time.
- Analytics: anonymous counts without an id are on by default (the first launch, once, and per day the GitHub Actions minutes local runs and cancelled runs saved), said so in a banner in the first window and turned off in Settings › Privacy; counts of screens, panels and actions with a random analytics id only with consent. They go to PostHog Cloud US, only from builds of a tag; no code, repository, workflow, log or GitHub identity is sent. Settings › Privacy shows what waits to be sent. See [analytics](docs/product/analytics-and-crash-reporting.md).
- Report a Bug (above Settings in the sidebar) shows the app, Core and macOS versions it will fill in, then opens a new issue in Runnir's public repository in the browser; nothing is sent before that, and nothing from your repositories goes in it.
- Settings › Runs can require Touch ID (or the Mac's password) before Run Workflow sends a run to GitHub. Off by default.
- Local repository import with security-scoped bookmarks (a stale bookmark is refreshed, a moved folder followed), versioned atomic session storage and missing-folder recovery.
- Workflow editor in the Workspace section with line numbers, YAML colors and lines with diagnostics marked. Saving goes through the Go Core, which writes inside the repository only, replaces the file in one step, and refuses to overwrite a file that changed on disk since it was opened unless you choose Save Anyway. Runnir asks before unsaved edits would be lost, and checks the file again after saving. New workflow files start from a small workflow you can run by hand; renaming a file keeps its unsaved edits and star, and copies its presets to the new name while GitHub still knows the old one. Neither ever replaces another file, and nothing is committed.
- GitHub sign-in with the Device Flow of the registered Runnir Desktop GitHub App: no client secret in the app, the token only in the Keychain and in the Core's memory, sign-out, and automatic retry after an offline launch. Confirmed with a real sign-in.
- Workspaces linked to their GitHub repository through the `origin` remote, with an access check and a link to install the app on the repository.
- An Overview per workspace: favorite workflows first (kept on this Mac), each workflow's latest GitHub run, the selected workflow's last run as a pipeline of its jobs, recent runs, saved presets to run again, and the GitHub Actions minutes local runs saved (each job rounded up to a minute, as GitHub bills). When GitHub cannot be reached, it shows the last data with its age.
- Offline workflow validation with actionlint built into the Go Core: diagnostics for each workflow file in the Workspace section, with the line highlighted in the source. No external tools run, and the repository's `.github/actionlint.yaml` is honored.
- Saved activity per workspace: runs, workflows and jobs are kept on this Mac in one SQLite database per workspace in the Go Core and shown as soon as a window opens, before GitHub answers; a line says how fresh they are. One sync per workspace serves every window that shows it. Settings › Storage shows what each workspace keeps and clears it; job logs are kept only when you turn that on. Covered by tests with a fake GitHub and checked live in a test copy with two windows against a local fake Enterprise server (one sync read per pass); not yet checked against github.com itself, with a signed build, or against power loss. See [ADR 0007](docs/decisions/0007-workspace-sqlite.md).
- GitHub Actions through the Go Core: workflows, recent runs (synced every 20 seconds while one is active, every 5 minutes otherwise), jobs and steps, job logs with search (bounded to the last 2 MiB), cancel and re-run, and `workflow_dispatch` with branch, typed inputs, saved presets and a confirmation. Changes go through a single-use confirmation and are never retried. Dispatch, logs, cancel and re-run are covered by tests with a fake GitHub, not yet by a controlled real run.
- One supervised Go Core per app: local gRPC over a Unix socket with a per-launch client secret, a liveness check, a Restart Core banner, a diagnostics log, and shutdown on quit. Idle measurement on one machine: about 94 MB for the app plus Core with 10 open repositories (Debug build).
- Local workflow runs (beta) with act and your own container engine (OrbStack, Docker Desktop, Colima). Run Locally runs a scenario: what a pull request, a push, a merge or a tag of the branch would start on GitHub, with branch and path filters read as GitHub reads them, or the workflows and jobs you tick (a job brings the jobs it needs); the workflows run one after another, each with act and the scenario's event. On a Mac, a job on a macOS runner you tick runs on the Mac itself in the macOS sandbox, after a warning and a confirmation of its own: it cannot read your home folder outside the repository or use your Keychain, but it uses this Mac's Xcode and tools. A review lists the tools, which jobs can run, the images to download, the secrets the workflow will not get, and what the run can access. The run starts only after you confirm that you trust the workflow. Runs show live, bounded output per job and can be stopped; their containers are removed afterwards. Quitting, or closing the workspace while a run is going, asks first. Runnir bundles the act version it was verified with (v0.2.97); an installed act can be used instead with an experimental setting. The Docker socket, Docker credentials, the GitHub token and the host environment are never passed to a run. Jobs that need GitHub (Dependency Review, attestations, Pages deploys, SARIF uploads) are shown as Only on GitHub and never run locally. Local runs are marked Beta: act runs a workflow close to GitHub but not the same way, and ADR 0006 lists the known cases where a job fails locally and passes on GitHub. Verified end to end on OrbStack with small images, not yet with the full runner images. See [ADR 0006](docs/decisions/0006-bundled-act-for-local-runs.md).
- Settings › Tools shows the bundled and installed act, the Docker CLI and the container engine, with Recheck and a button to open a stopped engine. Runnir never installs tools, starts an engine or switches the Docker context.
- Updates by a click (B50, [spec](docs/superpowers/specs/2026-11-06-updates-design.md)): a release, alpha or beta build asks GitHub Releases at launch and once a day without a token, and offers the newest version its build may take (an alpha any newer one, a beta later betas of its version and releases, a release only releases, and betas from 1.0.0 when Settings › About asks for them); Download in the card above the GitHub account fetches it with progress and checks that it is signed by the same Developer ID team and notarized while Runnir keeps working; Update quits as usual, then replaces the app and opens it again. Dev and local builds never update. Covered by unit tests; not yet tried between two signed tags.
- Go CLI (`version`, `serve`) and a version-only JSON-RPC stdio endpoint (`rpc`).
- Swift 6 with strict concurrency, unit tests for the app and Core, macOS CI for build, tests and static analysis, Go tests on three platforms, six cross-compilation targets, a check that generated code matches the contract, formatting, vet and vulnerability checks.
- Tagged builds signed with Developer ID and notarized by the release workflow: Runnir.app with its helpers and its provisioning profile, and the macOS Core binaries (B48). Keychain items live in the data protection keychain, so a signed build never asks for the login password item by item. Checked on a Mac with a local build (Runnir Local) on 2026-11-04; not yet run from a tag.
- MCP tools for the values of local runs: Claude Code, Codex and other MCP clients list the secrets and variables a workspace's local runs read and save values into one of its sets after you confirm the change in Runnir; secret values never come back. The [Runnir plugin](plugins/runnir/README.md) installs them: `claude plugin marketplace add dil-eight/runnir` and `claude plugin install runnir@runnir`, or `codex plugin marketplace add dil-eight/runnir` and `codex plugin add runnir@runnir`. Covered by tests; not yet tried by hand with both clients. See [MCP](docs/architecture/mcp.md).
- MVP specification and future AI design documents (no AI runtime).

## Planned

- v0.1: creating and renaming workflow files.
- v0.1: local runs with the full runner images verified on Docker Desktop and OrbStack; workflow_dispatch inputs and secrets for local runs.
- v0.1: lifecycle hardening, signed folder-grant verification, crash and power-loss checks of the workspace database, optional portable .runnir launches and environments.
- Later: artifact inspection and reuse, optional AI/chat/MCP, cloud integrations and startup offers.
- Distribution work: the first signed build from a tag and packaging beyond a zip; updates by a click are built (B50) but not yet tried from one signed tag to the next, so they are not claimed to work.

## Specifications

- [Pen design plan: screens, states and reusable components](docs/design/README.md)
- [Analytics, crash reports and public GitHub link](docs/product/analytics-and-crash-reporting.md)

- [MVP v0.1 specification](docs/product/specification.md)
- [Implementation checklist and acceptance tests](docs/product/mvp-implementation-checklist.md)
- [First implementation slice and verification](docs/product/first-implementation-slice.md)
- [Desktop implementation report](docs/architecture/desktop-foundation-verification.md)

- [Architecture and boundaries](docs/architecture/overview.md)
- [Gap analysis](docs/architecture/gap-analysis.md)
- [GitHub Actions pain points: field research](docs/research/github-actions-pain-points.md) and the [pain tracker](docs/research/pain-tracker.md)
- [Foundation verification](docs/architecture/foundation-verification.md)
- [SwiftUI + Go decision](docs/decisions/0002-swiftui-go-core.md)
- [Workspace/session and SQLite decision](docs/decisions/0003-workspaces-sessions-offline-storage.md)
- [Developer ID without the App Sandbox](docs/decisions/0005-developer-id-without-app-sandbox.md)
- [Bundled act for local runs](docs/decisions/0006-bundled-act-for-local-runs.md)
- [Workspace database in the Go Core](docs/decisions/0007-workspace-sqlite.md)
- [Apache License 2.0](docs/decisions/0008-apache-2-license.md)
- [Desktop lifecycle and restoration](docs/architecture/desktop-lifecycle.md)
- [Portable config, offline DB and shared sync](docs/architecture/workspace-persistence.md)
- [IPC v1](docs/architecture/ipc.md)
- [Updated roadmap](docs/product/roadmap.md)
- [Startup integrations and offers](docs/product/startup-integrations.md)
- [External offer catalog and local matching](docs/architecture/offers-catalog.md)
- [Startup program research](docs/research/startup-offers.md)

- [Future AI-first DevOps assistant](docs/product/ai-first-devops-assistant.md)
- [AI architecture](docs/architecture/ai.md)
- [MCP shape](docs/architecture/mcp.md)
- [Native macOS app template](docs/templates/native-macos-app-template.md)
- [MCP tool template](docs/templates/mcp-tool-template.md)

## Requirements

- macOS 15 or newer.
- Xcode 27 or newer for the current checked-in project settings.
- Swift 6.
- Go 1.27+ (Xcode builds and bundles the helper; CGO is disabled).

The app targets macOS 15+ for modern SwiftUI and Observation APIs and the grpc-swift 2 client (see ADR 0004).

## Development

Core checks (from `core/`): `go test ./...`, `go vet ./...`, `go build ./...`.
Run `go run ./cmd/runnir version` for product/IPC version metadata.
`runnir rpc` and `runnir serve` are desktop IPC; `runnir mcp` is the MCP server for the values of local runs. See [Core gRPC API](docs/architecture/grpc-api.md) and [MCP](docs/architecture/mcp.md).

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

## No App Sandbox

Runnir does not use the Apple App Sandbox. It is distributed outside the Mac App Store, signed with Developer ID, with the hardened runtime and notarization. Local workflow runs need the user's container engine (Docker Desktop, OrbStack, Colima) and `act`; under the sandbox every process Runnir starts inherits it, and the sandbox refuses the Docker socket. Runnir itself limits what it touches instead: it reads only inside the folders you choose, never follows symlinks or `..` out of them, bounds every read, keeps credentials in the Keychain, and asks for confirmation before running code or changing anything on GitHub. See [ADR 0005](docs/decisions/0005-developer-id-without-app-sandbox.md).

## GitHub Authentication

Runnir signs in with the OAuth Device Flow of the registered Runnir Desktop GitHub App, using only its public client ID; no client secret is embedded. The token is stored only in the macOS Keychain and handed to the Core's memory while signed in. Repositories become visible when the app is installed on them. See [GitHub authentication](docs/security/github-authentication.md).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for setup, scoped tasks, native/Core checks, design contributions, privacy and PR expectations. Bug reports use the [reviewed issue template](.github/ISSUE_TEMPLATE/bug_report.md); suspected vulnerabilities follow [SECURITY.md](SECURITY.md).

## Releases

Runnir is licensed under the [Apache License 2.0](LICENSE) ([ADR 0008](docs/decisions/0008-apache-2-license.md)). The licenses of the third-party code it ships (the app's Swift packages, the Core's Go modules, act and its modules, and Go) are in Settings › About, in `Contents/Resources/Licenses/notices.json`, printed by `runnir licenses`, and published with each release ([B49](docs/superpowers/specs/2026-11-06-license-notices-design.md)); `scripts/update-notices.sh` regenerates them and CI fails when they are out of date.

Releases are tag-based. Before a tag is pushed, the user documentation on the website (`www.runnir.com/docs`, repository `runnir-landing`), its changelog and [landing-status.json](docs/product/landing-status.json) are updated for that tag and merged (see [AGENTS.md](AGENTS.md)):

```bash
git tag v0.1.0
git push origin v0.1.0
```

The release workflow runs in the GitHub environment `release`, which only `v*` tags reach. It builds the app and the Core binaries, signs Runnir.app (with `runnir-core` and `act` inside, and the Developer ID provisioning profile of `com.runnir.app`) and the macOS Core binaries with Developer ID, the hardened runtime and a secure timestamp, has Apple notarize them, staples the app and attaches `Runnir-<tag>.zip` and the binaries to a draft release; after it uploads them it downloads them back and checks their SHA-256 against the built files. A tag fails, naming what is missing, when one of the secrets `DEVELOPER_ID_P12`, `DEVELOPER_ID_P12_PASSWORD`, `DEVELOPER_ID_PROFILE`, `NOTARY_KEY_P8`, `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID` or the variable `APPLE_TEAM_ID` is not set. The Linux and Windows binaries are not signed. Release assets are the only build output CI keeps: pull request and `main` runs build and check the app and Core but upload no Actions artifacts, and no workflow saves Actions caches. Release notes, packaging beyond a zip and automatic updates remain planned.

The same scripts sign and notarize a local archive, with the Developer ID certificate in the login keychain, a `notarytool` keychain profile (`xcrun notarytool store-credentials`) and the app's Developer ID provisioning profile from developer.apple.com in `~/.config/runnir/` (`release.provisionprofile` for `com.runnir.app`, `local.provisionprofile` for `com.runnir.app.local`, `dev.provisionprofile` for `com.runnir.app.dev`; never in the repository). Archive it as a local build: Runnir Local (`com.runnir.app.local`) is an app of its own with a pink LOCAL mark and its own data and sign-in, so it is never taken for a tagged build and never touches an installed Runnir. The team ID comes from the environment and is never written into the repository:

```bash
xcodebuild archive -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'generic/platform=macOS' -archivePath "$PWD/build/Runnir.xcarchive" RUNNIR_BUILD=local CODE_SIGNING_ALLOWED=NO
export APPLE_TEAM_ID=<team ID> NOTARY_PROFILE=<profile> APP=build/Runnir.xcarchive/Products/Applications/Runnir.app
scripts/sign-app.sh "$APP"
ditto -c -k --keepParent "$APP" build/Runnir-notarize.zip
scripts/notarize.sh build/Runnir-notarize.zip
scripts/staple-app.sh "$APP"
```

With several valid Developer ID identities of the team, set `SIGNING_IDENTITY` to the SHA-1 of the one to use. `scripts/test-signing.sh` checks the scripts' refusals.
