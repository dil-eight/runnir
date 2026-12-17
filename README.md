<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/design/assets/logo-horizontal-light.png">
    <img src="docs/design/assets/logo-horizontal-dark.png" alt="Runnir" width="300">
  </picture>
</p>

<p align="center">
  <strong>Launch GitHub Actions workflows, test them on your Mac and watch every pipeline.</strong><br />
  <sub>Typed run inputs &bull; Local runs with ions &bull; Offline validation &bull; Menu bar &bull; MCP for AI agents</sub>
</p>

<p align="center">
  <a href="https://www.runnir.com">Website</a> ·
  <a href="https://www.runnir.com/docs">Documentation</a> ·
  <a href="https://www.runnir.com/changelog">Changelog</a> ·
  <a href="https://github.com/dil-eight/runnir/releases">Releases</a>
</p>

<p align="center">
  <a href="https://github.com/dil-eight/runnir/releases"><img src="https://img.shields.io/github/v/release/dil-eight/runnir?include_prereleases&style=flat&color=cfb537&label=release" alt="Latest release" /></a>
  <a href="https://github.com/dil-eight/runnir/blob/main/LICENSE"><img src="https://img.shields.io/github/license/dil-eight/runnir?color=64748b" alt="License" /></a>
  <a href="https://github.com/dil-eight/runnir/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/dil-eight/runnir/ci.yml?branch=main&label=CI" alt="CI" /></a>
  <img src="https://img.shields.io/badge/macOS-15%2B-1f2937?logo=apple&logoColor=white" alt="macOS 15 or newer" />
</p>

<br />

<p align="center">
  <img src="docs/images/overview.png" alt="Runnir Overview: what a pull request into main would start, workflow by workflow and job by job" width="100%" />
</p>

## Why Runnir

<table>
<tr>
<td width="50%">

### 🚀 Run workflows safely

Start `workflow_dispatch` runs with typed inputs that are checked before anything is sent, saved presets and one confirmation. Touch ID before a run is optional.

</td>
<td width="50%">

### 🔭 See what a push would start

The Overview shows what a pull request, push, merge or tag of your branch starts on GitHub, workflow by workflow and job by job, with branch and path filters read the way GitHub reads them.

</td>
</tr>
<tr>
<td width="50%">

### 🧪 Run jobs locally <sub>(Beta)</sub>

Try a workflow on your Mac with [ions](https://github.com/dil-eight/ions) and the container engine you already use: OrbStack, Docker Desktop or Colima. Live output, secrets masked, containers removed afterwards. Jobs that only make sense on GitHub are marked, never run.

</td>
<td width="50%">

### ✅ Check workflows offline

actionlint is built in. Errors show in the editor with line and column, and saving never overwrites a file that changed on disk behind your back.

</td>
</tr>
<tr>
<td width="50%">

### 📊 Every pipeline in one window

Runs with their jobs, steps and searchable logs, cancel and re-run, grouped by change. Everything is saved on this Mac and shown before GitHub answers, so it also works offline.

</td>
<td width="50%">

### 🔔 Menu bar and notifications

Your open pull requests with their CI, a red dot when a check fails. Notifications come from this Mac only, through macOS, not through a server.

</td>
</tr>
<tr>
<td width="50%">

### 🔐 Your token stays yours

The GitHub token lives only in the macOS Keychain. Runnir never clones a repository and writes nothing into yours except the workflow file you save. The only analytics on by default are anonymous counts, and you can turn them off.

</td>
<td width="50%">

### 🤖 MCP for AI agents

Claude Code and Codex can read runs, jobs and logs, plan what a change would start, and fill in the values of local runs. Secret values never come back, and Settings › MCP can turn every action off. See the [plugin](plugins/runnir/README.md).

</td>
</tr>
</table>

<table>
<tr>
<td width="50%"><img src="docs/images/run-locally.png" alt="Run locally: choose workflows and jobs, see what runs on this Mac and what only runs on GitHub" /></td>
<td width="50%"><img src="docs/images/secrets-and-variables.png" alt="Secrets and variables a workflow reads, kept in the macOS Keychain" /></td>
</tr>
</table>

## Status

Runnir is in **alpha**. The first public version was published on November 30, 2026, and the latest is on the [releases page](https://github.com/dil-eight/runnir/releases). Local runs are Beta. What works, and what has not been tried yet, is in [implementation status](docs/product/implementation-status.md); nothing there is claimed to work while it says "not yet verified".

## Install

Requires macOS 15 or newer.

**Homebrew:**

```bash
brew install --cask dil-eight/tap/runnir
```

**Or download** `Runnir-<version>.dmg` from the [latest release](https://github.com/dil-eight/runnir/releases/latest). Releases are signed with a Developer ID and notarized by Apple. A newer version shows up inside the app, and `brew upgrade --cask runnir` updates it too.

First steps are in [Getting started](https://www.runnir.com/docs/getting-started).

**Command line:** `runnir`, which also works without the app and on Linux and Windows ([ADR 0009](docs/decisions/0009-standalone-cli.md)), comes as `runnir-cli-<version>-<os>-<arch>` archives on the [releases page](https://github.com/dil-eight/runnir/releases) from v0.1.0-alpha.6 on, with [its documentation](https://www.runnir.com/docs/command-line). On macOS and Linux, `brew install dil-eight/tap/runnir-cli` installs the same archive. You can also build it from `core/cmd/runnir`.

## Build from source

You need macOS 15+, Xcode 27+ and Go 1.27+.

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' build
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' test -only-testing:RunnirTests
cd core && go test ./... && go vet ./... && go build ./...
```

A build made without a tag is Runnir Dev, an app of its own beside an installed release. Signing it, running the analyzer and archiving a local build are in [building](docs/development/building.md); releasing is in [releasing](docs/development/releasing.md).

## How it is built

A native SwiftUI app and one supervised Go Core, talking over gRPC on a Unix socket ([architecture](docs/architecture/overview.md), [IPC](docs/architecture/ipc.md)).

- **No App Sandbox.** Runnir is distributed outside the Mac App Store with Developer ID, the hardened runtime and notarization, and limits itself instead: it reads only inside the folders you choose and asks before running code or changing anything on GitHub. See [ADR 0005](docs/decisions/0005-developer-id-without-app-sandbox.md).
- **Sign-in** uses the Device Flow of the Runnir Desktop GitHub App with its public client ID only; no client secret is embedded. See [GitHub authentication](docs/security/github-authentication.md).
- **Analytics:** [what is counted and when](docs/product/analytics-and-crash-reporting.md).

More in [docs](docs/README.md): the specification, architecture, decisions, research and design.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Bug reports use the [issue template](.github/ISSUE_TEMPLATE/bug_report.md); suspected vulnerabilities follow [SECURITY.md](SECURITY.md).

## License

[Apache License 2.0](LICENSE). The licenses of the third-party code Runnir ships are in Settings › About and published with each release. Developed by DIL EIGHT LLC.
