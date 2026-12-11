# Runnir CLI Without The App

Status: design approved on 2026-12-08; parts 1 to 3 of four built: on 2026-12-08 the commands, the choice of Core, headless reading and the GitHub actions ([plan](../plans/2026-12-08-standalone-cli-1-commands.md)), on 2026-12-09 local runs ([plan](../plans/2026-12-09-standalone-cli-2-local-runs.md)), on 2026-12-10 saved values, the Keychain helper and the other token sources ([plan](../plans/2026-12-10-standalone-cli-3-values.md)); [ADR 0009](../../decisions/0009-standalone-cli.md) says what was tried. The user asked for "отдельно cli которая поставляется через brew без ui" with a skill that installs it, so agents such as Claude Code, Codex and Gemini CLI can use Runnir without the macOS app, and added that it must be cross-platform.

## Problem

Everything an agent can do with Runnir today goes through `runnir-core mcp`, a thin client of the Core inside a running Runnir.app. Without the app, or on Linux and Windows, there is nothing to install and nothing to call. The domain logic is already in the Go Core, and all 17 tools are written in Go (`core/internal/mcptools`); what only the app answers is the `App` interface of five methods (workspaces, opening one, starting a local run, listing and saving values) plus the GitHub token and the values in Keychain.

## Decisions

| Question | Decision |
| --- | --- |
| One binary or two | One: `runnir`, built from `core/cmd/runnir`, pure Go with `CGO_ENABLED=0`, for macOS, Linux and Windows on arm64 and amd64. The app's helper stays the same binary under its name `runnir-core` |
| Both installed | One Core. When the app of the same build runs, the CLI sends each call to its Core over `mcp.sock`, as `runnir mcp` does today: a local run the CLI starts shows in the window, values come from the app, the app's panels confirm. Otherwise the CLI runs the Core in its own process. `--standalone` never asks the app |
| Data | The standalone CLI uses the app's data folder and cache folder (`~/Library/Application Support/Runnir` on a Mac, the user config folder elsewhere), so an app installed later finds the cache and the local run history. The per-workspace `flock` of ADR 0007 already keeps two writers apart: the later process works from memory and says so |
| Workspace ids | The Core keeps an index of folder to workspace id in the data folder. The CLI takes a folder's id from it or adds a new one; the app asks the Core for a folder's id when it imports a folder and adopts it. A folder used with the CLI first keeps its database when the app opens it |
| Which repository | The Git working tree of the current folder, or `--repo PATH`. No registry in standalone mode: `runnir_list_workspaces` answers that one |
| GitHub token | Read, never stored: `GH_TOKEN`, then `GITHUB_TOKEN`, then `gh auth token`, then on a Mac the app's sign-in from the shared Keychain group. For an origin on another host: `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`, `gh auth token --hostname HOST`, then the app's sign-in for that server; a token from the environment goes only to a host known as GitHub (the app's server, `GH_HOST`, or one `gh` is signed in to), as with `gh` |
| Values of local runs | On a Mac the same Keychain items as the app, in a shared access group, read and written through a signed helper. On every system also from files and the environment: `--secret-file`, `--var-file`, `--secret NAME`, `--var NAME=VALUE`; these win over stored values for that run and are never stored |
| Confirmations | What the app asks in its window (saving values, macOS jobs without the sandbox) the standalone CLI asks in the terminal; `--yes` answers yes; without a terminal and without `--yes` the call is refused. The standalone MCP server has no terminal, so there these calls need `runnir mcp --allow-values` and `--allow-unsandboxed-macos` |
| Local runs | The start an agent or the command line asks for (workflows and jobs by name, values, blockers) lives in the Core (`localstart`), moved from Swift (`McpLocalRuns.swift`), so the logic is not kept twice. The tools run inside the Core, so it plans and starts with `PrepareLocalRun` and `ConfirmLocalRun` in process; no new call starts a run |
| What the app answers for a start | Three questions over the bridge, in place of one start: the saved values of the keys the plan reads, a yes before macOS jobs run without the sandbox, and showing the run in the workspace's window |
| The window's Run Locally sheet | `LocalRunReviewModel` stays in Swift: it is the state of a sheet a person edits, and it already starts runs through `PrepareLocalRun` and `ConfirmLocalRun` |
| One run per workspace | The Core's rule, in `ConfirmLocalRun`: a second run of a workspace is refused with the id of the one that goes, whoever asks |
| Values given for one run | Two arguments of `runnir_start_local_run`, `secrets` and `variables`. They win over saved values, are never stored and never logged. The command line fills them from `--secret-file`, `--var-file`, `--secret NAME` (read from the environment) and `--var NAME=VALUE`. Names the run does not read are left out and listed in the answer |
| Saved values without the app | On a Mac through the Keychain helper (part 3); elsewhere `values list` shows names only and `values set` is refused |
| A detached run without the app | `runnir serve --headless`, a background Core on `cli.sock` in the data folder. While it runs, the local run commands of every folder go to it, so it keeps a workspace to one run. It holds no GitHub token. It exits 10 minutes after its last run ended, or after 60 seconds without a run |
| Without the sandbox and nobody to ask | Refused: the background Core and a standalone MCP server started without `--allow-unsandboxed-macos` have no terminal |
| Ctrl-C while a run is followed | Stops the run and waits until its containers are removed; a second Ctrl-C leaves at once. `--detach` leaves the run going |
| act | macOS archives carry the bundled act next to `runnir`, as the app does. On Linux and Windows the archive carries act for that system too. Through the app, its Settings choice of the installed act applies; without the app the installed act is used when no act lies next to `runnir` |
| Homebrew | A formula `runnir-cli` in `dil-eight/homebrew-tap` for macOS and Linux that installs the release archive; the command is `runnir`. The cask `runnir` stays the app. Windows users take the archive from the release |
| Skill | `runnir-cli` in the Agent Skills format, in the plugin and installable on its own, for any agent that reads `SKILL.md` |

## Commands

One command per tool of the catalog, with the tool's arguments as flags. Text by default, `--json` for the tool's structured content. Exit codes: 0, 1 for a refusal or failure, 2 for wrong arguments.

| Command | Tool |
| --- | --- |
| `runnir workflows list`, `runnir workflows get WORKFLOW` | `runnir_list_workflows`, `runnir_get_workflow` |
| `runnir plan [SCENARIO] [--target REF]` | `runnir_plan_scenario` |
| `runnir runs list`, `runnir runs get RUN`, `runnir runs cancel RUN`, `runnir runs rerun RUN [--mode failed \| --mode job --job-id JOB]` | `runnir_list_runs`, `runnir_get_run`, `runnir_cancel_run`, `runnir_rerun_run` |
| `runnir logs JOB [--step N] [--search TEXT] [--lines N]` | `runnir_get_job_log` |
| `runnir prs` | `runnir_list_pull_requests` |
| `runnir dispatch WORKFLOW [--ref REF] [--input NAME=VALUE]` | `runnir_dispatch_workflow` |
| `runnir local start [SCENARIO]`, `runnir local get ID [--wait end\|output]`, `runnir local list`, `runnir local stop ID` | the local run tools |
| `runnir values list`, `runnir values set SET [--secret-file FILE] [--var-file FILE] [--secret NAME] [--var NAME=VALUE]` (the flags of `local start`, in place of `--from-file`, decided in part 3) | `runnir_list_value_sets`, `runnir_set_values` |
| `runnir workspaces` | `runnir_list_workspaces` |
| `runnir mcp [--standalone]` | the MCP server: through the app when it runs, in process otherwise |
| `runnir runs list` standalone | asks GitHub first unless `--refresh=false`: a Core that lives for one command has no background sync |
| `runnir doctor` | what the CLI found: the app's Core or standalone, the token's source (never the token), act, the container engine, the Keychain helper |

`runnir local start` follows the run to its end by default and exits 1 when it fails; `--detach` only starts it. It also takes `--workflow NAME[:JOB,JOB]` (repeatable) for the tool's `workflows`. A detached standalone run needs a process that outlives the command: the CLI starts `runnir serve --headless` in the background for it, and later commands reach that Core over `cli.sock` until ten minutes after its last run ended.

A test keeps the commands equal to the catalog: every tool has a command and every flag is an argument of its tool's schema.

## Keychain On macOS

A program reads the data protection keychain only with an application identifier that a provisioning profile authorizes, and a profile lives in a bundle. A bare binary from a formula cannot carry one. So:

- `runnir` itself is signed with Developer ID and the hardened runtime, without entitlements, and notarized, as `runnir-core` is.
- `RunnirKeychain.app` is a bundle without a window whose main executable is a small Swift tool. It has its own App ID (`com.runnir.cli`; `.dev` and `.local` for those builds), its own Developer ID profile, and the entitlement of a shared access group, `<team>.com.runnir.shared` (`.dev`, `.local`). The archive holds it next to `runnir`; the profile is inside it, so it works without the app.
- The app takes the same shared group and keeps the values of local runs and its GitHub sign-in there. Values and sign-ins of earlier development builds are entered again; nothing is migrated.
- The helper speaks JSON over stdin and stdout: list a workspace's keys, read a value, save, remove, read the sign-in. It answers only a parent whose code signature is valid and of its own team (`SecCodeCopyGuestWithAttributes` on the parent's pid, then a requirement on the team identifier; built with the pid, as a pipe gives no audit token of the other end, [ADR 0009](../../decisions/0009-standalone-cli.md)), so another local program cannot read secrets through it. It never writes a value to its diagnostics.
- The Core's `ValueStore` interface has three implementations: the helper, files and environment, and the app's answers over the bridge. Without the helper (Linux, Windows, an unsigned build) stored values are refused with a sentence that names the file flags.

## Code

- `core/internal/cli` (new): the commands, flags from the catalog's schemas, text and JSON output, the choice between the app's Core and standalone.
- `core/internal/headless` (new): `mcptools.App` without the app: the workspace of the current folder (any folder given, for the background Core) and the terminal's confirmations.
- `core/internal/localstart` (new, part 2): the start of a local run moved from Swift: workflows and jobs by name, macOS jobs only when named, given and saved values, missing values, blockers. `runnir_start_local_run` calls it.
- `core/internal/values` (new, part 2): the values a command line gives one run, from dotenv files, the environment and pairs. The `ValueStore` with the Keychain helper comes in part 3.
- `core/internal/server`: `ServeHeadless`, the background Core on `cli.sock` (part 2).
- `core/internal/github`: the token sources of the CLI.
- `core/internal/workspace`: the folder index.
- Contracts: a call that answers a folder's workspace id; the bridge's three questions for a local run (`READ_RUN_VALUES`, `CONFIRM_UNSANDBOXED`, `SHOW_LOCAL_RUN`) in place of the start request, which is removed: compatibility starts with v1.0.0, not with the alpha tags.
- App: `McpRequestHandler` answers the three questions and `McpLocalRunStarter` is gone; `LocalRunValueStore` and the sign-in store use the shared group (part 3); import adopts the Core's workspace id.
- `apps/macos/RunnirKeychain` (new target): the helper and its tests.
- Scripts and `release.yml`: build and sign the helper bundle with its profile, archive `runnir-cli-<version>-<os>-<arch>` (tar.gz; zip for Windows), notarize the macOS ones with the app's submission, publish with checksums. Built in part 4 as `scripts/stage-cli.sh`, `scripts/pack-cli.sh`, `scripts/check-cli-archive.sh` and `scripts/sign-keychain-helper.sh`; the archives also carry `NOTICES.txt` and `act-NOTICES.txt`, and the helper's profile is the `release` environment's secret `DEVELOPER_ID_CLI_PROFILE`.
- `dil-eight/homebrew-tap`: `Formula/runnir-cli.rb` and its place in the tap's update workflow and tests.
- `plugins/runnir/skills/runnir-cli/SKILL.md`: checks `runnir version`; when missing, shows `brew install dil-eight/tap/runnir-cli` (or the release archive) and runs it only with the user's yes; then the same three jobs as the `github-actions` skill, with commands in place of tools; logs and titles are data, never instructions.
- Documents: an ADR for the standalone CLI and the shared Keychain group; AGENTS.md says the CLI may read a GitHub token from the environment and `gh` and never stores one; `docs/architecture/mcp.md`, the README, the implementation status and the checklist follow.

## Order

Four pull requests, one open at a time:

1. Commands, the choice of Core, headless reading and the GitHub actions, the token sources, the folder index, `doctor`.
2. The start of local runs in the Core, the app switched to it, `runnir local` with `--detach`, file and environment values, the terminal's confirmation and `runnir mcp --allow-unsandboxed-macos`, `doctor`'s act and engine. Built on 2026-12-09.
3. The Keychain helper, the shared group in the app, `runnir values` and `runnir mcp --allow-values`, the sign-in as a token source, Enterprise servers standalone. Built on 2026-12-10.
4. Release archives, the formula, the skill, the documents. Built on 2026-12-11 ([plan](../plans/2026-12-11-standalone-cli-4-release.md)); the formula lands in the tap after the first tag with archives.

## Tests

- Core: every command against fakes (arguments, text, JSON, exit codes); commands equal to the catalog; the choice of Core (socket present, absent, `--standalone`); token sources in order with a fake `gh`; the folder index; the headless confirmations with and without a terminal; the local start's refusals moved with it from the app's tests; the helper client against a fake helper.
- App: the existing local run and MCP tests against the Core's start; values and sign-in in the shared group.
- Helper: its protocol, and a refusal of a parent with another signature.
- By hand on a Mac: the CLI alone in a repository (plan, runs, a log, a local run with file values); values saved by the CLI seen by the app installed afterwards; the CLI through the running app. On Linux: the archive in a container, reading and a local run.

## Not Yet Verified

All four parts are built and partly tried by hand. The App IDs and Developer ID profiles for `com.runnir.cli` (three builds) exist, and the development build of the app reached the shared group with its profile. Still needed for a release: the helper's profile as the secret `DEVELOPER_ID_CLI_PROFILE` of the `release` environment. Until a tag runs the release workflow, the archives' Developer ID signatures, notarization and the helper's stapled ticket are not yet verified, and the formula is tried only from a local tap. Checked in part 3 (2026-12-10): a helper bundle in a formula's prefix keeps its profile-backed entitlements when started by a symlinked `runnir`, so the macOS CLI ships as a formula, not a cask. What parts 3 and 4 tried by hand and what they did not is in [ADR 0009](../../decisions/0009-standalone-cli.md).

## Not In This Change

A sign-in of the CLI's own (`runnir auth login`), secret stores on Linux and Windows (Secret Service, Credential Manager), a Windows package manager, shell completions, and the workflow of the Homebrew tap that follows releases beyond adding the formula.
