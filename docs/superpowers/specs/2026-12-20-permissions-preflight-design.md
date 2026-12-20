# Permissions preflight (B38)

Status: design approved on 2026-12-20. Backlog: B38 in the [MVP checklist](../../product/mvp-implementation-checklist.md). Builds on the workflow list and files (B02, B03) and the pipeline of a change in the Overview (B32). Not drawn in `runnir.pen` yet.

## Problem

Which permissions the `GITHUB_TOKEN` of a job gets is decided by three places: the job's `permissions:`, the workflow's `permissions:` and, without either, the repository's default setting on GitHub. A job that calls a reusable workflow may give it no more than it has itself; when the called workflow asks for more, GitHub fails the run at startup, before any job, with a message on the run's page. Nothing in Runnir says this before the push.

## Decisions

| Question | Decision |
| --- | --- |
| Where it shows | In the panel of a job's node in the Overview pipeline (`GetFlow`), next to why a job is skipped or waits |
| A called workflow asks for more | A warning mark on the job's node, and the panel names each missing permission and where to give it |
| Where it is computed | In the Core, from the workflow files; the app only shows what the Core says |
| Network | None. The repository's default token setting is not read: a job without a block says the default applies and that it is unknown |
| A workflow in another repository | Not read: the panel says its permissions are not known without the network |

## The rules

GitHub's rules as the Core applies them, for each job of a workflow file:

1. A job with its own `permissions:` gets exactly that block. It is not merged with the workflow's block.
2. Otherwise a job gets the workflow's top-level `permissions:`.
3. Otherwise it gets the repository's default, set on GitHub (read and write for most scopes, or read for `contents` and `packages` only). The Core does not know which.
4. A block is a mapping of scope to `read`, `write` or `none`, or one of `read-all`, `write-all` and `{}` (no permissions at all, `metadata` aside). A scope missing from a mapping is `none`. Scopes are kept as written, so a scope GitHub adds later is shown too.
5. A block written as an expression, or one that does not parse, is unknown: the Core says so and never guesses.

For a job that calls a reusable workflow (`jobs.<id>.uses`):

- `./.github/workflows/<file>.yml` in the same repository: the Core reads that file at the same commit as the caller, computes the permissions of each of its jobs by the rules above, and takes for each scope the highest level any of them asks for. A scope the called workflow asks for above what the calling job gets is missing: "`contents: write` asked, `read` given". When the calling job's permissions are the unknown default, nothing is called missing: the panel says the check needs a `permissions:` block on the calling job.
- The called workflow's jobs that themselves call workflows are not followed: one level only.
- `owner/repo/.github/workflows/<file>.yml@ref`: not read; the panel says so.
- A called file that is missing or does not parse: the panel says so; nothing is called missing.

`write` covers `read`; `none` is below `read`.

## The pipeline

- The panel of every job node gains a Permissions part: each scope with its level, sorted by scope, and where they come from: "Set on the job", "Set on the workflow" or "The repository's default on GitHub (not known to Runnir)". `read-all` and `write-all` are shown as written, `{}` as "No permissions".
- A job calling a reusable workflow adds what the called workflow asks for, and the missing scopes, if any.
- A node with a missing scope carries a warning mark, the same mark size and place as other node marks; its tooltip says "The called workflow asks for more permissions than this job gives".
- Skipped jobs show their permissions too: a skipped job still fails the run at startup when its called workflow asks for too much.

## Contract

In `runnir_core.proto`, `FlowJob` gains `JobPermissions permissions = 12`:

- `JobPermissions{source, scopes: [PermissionScope{scope, level}], all, called}`.
- `source`: `PERMISSIONS_SOURCE_JOB`, `_WORKFLOW`, `_REPOSITORY_DEFAULT` (unknown repository default) or `_UNKNOWN` (an expression or a block that does not parse).
- `all`: empty, or `read-all`, `write-all` or `none` for `{}`; `scopes` is empty when `all` is set.
- `level`: `PERMISSION_LEVEL_NONE`, `_READ`, `_WRITE`. Each enum also has its `_UNSPECIFIED` zero value, as proto3 asks.
- `called`: unset for a job that calls no workflow; otherwise `CalledPermissions{state, asked: [PermissionScope], missing: [MissingPermission{scope, asked, given}]}` with `state` (`CalledPermissionsState`) one of `READ`, `REMOTE` (another repository), `UNREADABLE` (missing or not parsing) and `CALLER_UNKNOWN` (the calling job's permissions are the default or unknown).

No new RPC and no new usage event: the Overview's event stays.

## Core

- A new package `core/internal/permissions` computes a workflow file's permissions per job and a called workflow's ceiling from its bytes. Pure functions, no I/O.
- `flow` reads `permissions:` at the workflow and the job level as it reads `concurrency` and `runs-on`, and fills `FlowJob.permissions` from the package. The called file comes from the same set of files `GetFlow` already reads.

## Out of scope

- Reading the repository's or the organization's default token setting on GitHub.
- Following reusable workflows in other repositories or more than one level deep.
- The read-only token of a pull request from a fork, and `pull_request_target`.
- Suggesting or writing a `permissions:` block.

## Tests

- Core: a file without any block; a workflow-level block; a job-level block that replaces the workflow's; `read-all`, `write-all`, `{}`; a scope missing from a mapping; an expression; a local reusable workflow that gets enough and one that asks for more; a caller with the default; a remote reusable workflow; a called file that is missing; a nested call not followed.
- App: the panel's words for each source and for `all`; the missing lines; the warning mark only on a node with a missing scope.
