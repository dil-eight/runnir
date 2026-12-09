# 0009 A CLI That Works Without The App

Status: accepted, 2026-12-08. Design: [Runnir CLI without the app](../superpowers/specs/2026-12-08-standalone-cli-design.md). Parts 1 and 2 of four are built; the parts that follow are named below.

## Context

Agents (Claude Code, Codex, Gemini CLI) reached Runnir only through `runnir-core mcp`, a thin client of the Core inside a running Runnir.app. Without the app, and on Linux and Windows, there was nothing to install or call. The domain logic and every tool were already in the Go Core (`internal/mcptools`); what only the app answered was the workspace a call means, the GitHub token, and the values and start of local runs.

## Decision

- One binary. `runnir` is `core/cmd/runnir`, pure Go with `CGO_ENABLED=0`; the app's helper stays the same binary under the name `runnir-core`. Commands are one per tool of the catalog, and their flags are read from each tool's JSON schema, so the command line cannot drift from the tools.
- One Core when both are there. When the app of the same build runs, the CLI and `runnir mcp` send each call to its Core over `mcp.sock`. Otherwise they build the Core's services in their own process (`server.Standalone`), with `internal/headless` answering what the app would: the workspace is the Git working tree of the current folder. `--standalone` never asks the app. `runnir mcp` chooses once, when it starts.
- One data folder. The standalone Core uses the app's data folder. The per-workspace lock of [ADR 0007](0007-workspace-sqlite.md) keeps two writers apart: the later process works from memory.
- One id per folder. `folders.json` in the data folder maps a working tree's root to its workspace id. The CLI assigns an id to a folder that has none; the app records the id it uses when it opens a repository, and asks the Core (`GetFolderWorkspaceId`) before it gives a newly imported folder an id. A folder used with the CLI first keeps its database when the app imports it.
- The GitHub token is read, never stored or printed: `GH_TOKEN`, then `GITHUB_TOKEN`, then `gh auth token --hostname github.com`. This is the one exception to "credentials only in the Keychain" (AGENTS.md): the token lives for one command, in memory.
- No analytics standalone. The consent question and the switch for the anonymous counts are the app's ([analytics and crash reporting](../product/analytics-and-crash-reporting.md)); the CLI has neither, so a standalone Core opens no analytics ledger, counts nothing and sends nothing. Calls that go through the app's Core are counted as the app counts them.
- A standalone list of runs asks GitHub first unless the command line says otherwise, because a Core that lives for one command has no background sync to fill its cache.

Decided in the design and built in later parts: the values of local runs and the app's sign-in in a shared Keychain access group, read by the CLI through a signed helper bundle, and Enterprise servers standalone (part 3); release archives, the Homebrew formula `runnir-cli` and the agent skill (part 4). Until then the standalone Core has no saved values, refuses listing and saving them in words, and works with github.com only.

## Local Runs

Built on 2026-12-09 (part 2).

- The start lives in the Core. `internal/localstart` does what the app's `McpLocalRunStarter` did in Swift: workflows and jobs by name, macOS jobs only when named, values, missing values and blockers. `runnir_start_local_run` calls it in process through `PrepareLocalRun` and `ConfirmLocalRun`; there is no new RPC that starts a run. The window's Run Locally sheet keeps its Swift model, which uses the same two calls.
- The app answers three questions over the bridge in place of one start: the saved values of the keys the plan reads (only those keys), a yes before macOS jobs run without the sandbox (its dialog over the window), and showing the started run in the workspace's window. With the opened workspace it also answers its Settings choice of the installed act.
- One run per workspace is the Core's rule, in `ConfirmLocalRun`: a second run is refused with the id of the one that goes, for the window, an MCP client and the command line alike.
- Values for one run are arguments of the tool, `secrets` and `variables`. They win over saved values, are never stored, and the log names them by name only. The command line fills them from `--secret-file`, `--var-file`, `--secret NAME` (from the environment) and `--var NAME=VALUE`, so a value is never typed as a flag. An MCP client can pass values for its own run the same way.
- Without the app a run lives in the command's own process and ends with it; Ctrl-C stops the run and waits until its containers are removed. `--detach` needs a process that outlives the command: `runnir serve --headless`, a background Core that serves the tools on `cli.sock` in the data folder (mode 0600, peers of this user only, a lock of its own). While it runs, the local run commands of every folder go to it, so the one-run rule holds across commands. The command's own Core serves `cli.sock` in the same way while its attached run goes, and refuses a second start there. When the app opens while such a run goes, the commands still find that run: a run id the background Core does not hold, and a workspace without a run going there, go to the app. It gets no GitHub token: a token is read for the length of one command. It exits 10 minutes after its last run ended, or 60 seconds after its start when no run came; its log (`cli-core.log`) holds the tools' lines, never a value.
- A yes that nobody can give is a refusal. The command asks in its terminal before macOS jobs run without the sandbox, or takes `--yes`; the background Core refuses, and so does a standalone MCP server unless it was started with `--allow-unsandboxed-macos`.
- Without the app the act next to `runnir` is used, and the act installed on the computer when none lies there. `doctor` names the act it found, the container engine and whether a background Core runs.

## Alternatives

- A CLI that always needs the app: nothing for Linux, Windows or a Mac without the app.
- A data folder of the CLI's own: an app installed later finds no cache and no local run history, and the two Cores sync the same repository twice.
- A deterministic workspace id from the folder's path: the app keeps a workspace's id when its folder moves (Locate), so the id cannot follow the path.
- A daemon that both the app and the CLI attach to: it changes how the app owns and supervises its Core ([ADR 0004](0004-single-core-process-grpc.md)) for no gain in what is built now.

## Not Yet Verified

Tried on 2026-12-08 with a development build on a Mac, in this repository: `doctor`, `workflows list`, `plan pull_request`, `runs list`, `runs get`, `logs` and `prs` standalone with the token from `gh`, and `doctor` and `runs list` through a running Runnir Dev. Not yet tried: `dispatch`, `runs cancel` and `runs rerun` from the command line (covered by the tools' tests, not run against GitHub), the standalone MCP server from an agent, Linux and Windows beyond compiling and the Core's tests in CI, the CLI next to a tagged, signed app, and the app importing a folder the CLI used first (covered by unit tests on both sides, not tried by hand).

Local runs, tried on 2026-12-09 with a development build on a Mac, without the app, in a small repository with one container job, OrbStack and the bundled act: `doctor`; `local start` refused for empty values and naming them; a run with `--secret-file`, `--var` and `--allow-missing-values` followed to `succeeded` with exit 0, the variable in the log and the secret masked; a failing step with exit 1; Ctrl-C stopping a run with no container left; `--detach`, then `local list`, `local get --wait end`, a second start refused while one goes, `local stop`; the secret's value in no file of the data folder. Not yet tried by hand, covered by unit tests only: everything through the app after the change (a run started by an MCP client or the command line showing in the window, saved values passed, the question about the sandbox, the refusal of a second run for Run Locally), macOS jobs on the host from the command line and its question in the terminal, the standalone MCP server with local runs, the installed act in place of the bundled one, and Linux and Windows at run time.
