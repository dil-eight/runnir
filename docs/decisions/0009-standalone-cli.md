# 0009 A CLI That Works Without The App

Status: accepted, 2026-12-08. Design: [Runnir CLI without the app](../superpowers/specs/2026-12-08-standalone-cli-design.md). Part 1 of four is built; the parts that follow are named below.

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

Decided in the design and built in later parts: the start of local runs moved from Swift into the Core, with values from files and the environment (part 2); the values of local runs and the app's sign-in in a shared Keychain access group, read by the CLI through a signed helper bundle (part 3); release archives, the Homebrew formula `runnir-cli` and the agent skill (part 4). Until then the standalone Core refuses local runs and values in words, and works with github.com only.

## Alternatives

- A CLI that always needs the app: nothing for Linux, Windows or a Mac without the app.
- A data folder of the CLI's own: an app installed later finds no cache and no local run history, and the two Cores sync the same repository twice.
- A deterministic workspace id from the folder's path: the app keeps a workspace's id when its folder moves (Locate), so the id cannot follow the path.
- A daemon that both the app and the CLI attach to: it changes how the app owns and supervises its Core ([ADR 0004](0004-single-core-process-grpc.md)) for no gain in what is built now.

## Not Yet Verified

Tried on 2026-12-08 with a development build on a Mac, in this repository: `doctor`, `workflows list`, `plan pull_request`, `runs list`, `runs get`, `logs` and `prs` standalone with the token from `gh`, and `doctor` and `runs list` through a running Runnir Dev. Not yet tried: `dispatch`, `runs cancel` and `runs rerun` from the command line (covered by the tools' tests, not run against GitHub), the standalone MCP server from an agent, Linux and Windows beyond compiling and the Core's tests in CI, the CLI next to a tagged, signed app, and the app importing a folder the CLI used first (covered by unit tests on both sides, not tried by hand).
