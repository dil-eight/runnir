# Why a run is queued (B36)

Status: built on 2026-12-19 ([plan](../plans/2026-12-19-why-a-run-is-queued.md)). Backlog: B36 in the [MVP checklist](../../product/mvp-implementation-checklist.md). Builds on the run graph (B41, [spec](2026-10-26-run-graph-inspector-design.md)), the reasons of skipped jobs (B35, [spec](2026-10-27-why-a-job-was-skipped-design.md)) and the confirmed run actions of B13. Not drawn in `runnir.pen` yet.

## Problem

A run that does not start shows "queued", "waiting" or "pending" and nothing more. The reason is usually knowable: another run holds its concurrency group, an environment waits for approval, its jobs ask for self-hosted runners. GitHub shows none of this in one place.

## Decisions

| Question | Decision |
| --- | --- |
| The runner list | Not read: it needs "Administration: read" on the repository or "Self-hosted runners: read" on the organization, and an admin. No new permission is asked for; the runner cause comes from the job's own labels |
| Where reasons show | Reasons of the whole run (a concurrency group, a GitHub incident) in a line above the run graph; reasons of a job on its node in place of "queued" or "waiting", with a panel under the node on click, as in B35 |
| Who explains | The Core, with the graph: `GetRunWorkflow` returns the waits; the app only draws them |
| What Runnir does not know | Said as "not known" with the names it lacks; never guessed |
| Recovery | Only B13's confirmed Cancel and Re-run, and the existing confirmed approval of environments; B36 adds no action of its own |
| The GitHub status check | Off by default, turned on in Settings › Runs, never for Enterprise servers |

## Causes

Each cause names the data behind it.

1. **Concurrency group held** (the run is `pending`, or a job is `pending` under a job-level `concurrency`). The Core evaluates `concurrency.group` from the workflow file at the run's commit, with the facts of the run B35 uses (event, ref, pull request, actor). It evaluates the group of every run of the repository that is `in_progress` or `queued` in the workspace's cache the same way, each with its own file at its own commit. A match: "Waiting for run #812 (deploy, main), which holds the group `deploy-refs/heads/main`", with a link to that run. A group that reads `vars.*`, `inputs.*`, `secrets.*`, `matrix.*` or a function Runnir does not evaluate: "The group reads X, which Runnir does not know." No match among the cached runs: "No run Runnir has read holds this group; it may be an older run or one of another workflow."
2. **An environment waits for approval** (a job is `waiting`). From `pending_deployments`: the environment, who may approve and whether the signed-in user can. When the user can, the panel offers Approve…, the existing confirmed action. A read that fails says so and keeps the job's status.
3. **A self-hosted runner** (a job is `queued` and its `runs-on` labels are not GitHub-hosted: not `ubuntu-*`, `macos-*`, `windows-*` or a larger runner's name GitHub reports). "Waiting for a runner with the labels `self-hosted, gpu`. Runnir cannot see the runners of this repository." Labels set by an expression are shown as text.
4. **A GitHub-hosted job queued long** (more than five minutes). The reason is not known. The panel lists what can hold such a job without claiming one: the account's limit of jobs at a time, or load on GitHub.
5. **A GitHub Actions incident.** With the check turned on and the repository on github.com, the Core reads githubstatus.com's summary at most every five minutes and only while a run waits. The request carries nothing of the user. A line shows only when the Actions component is not operational, with the incident's title and a link.

## The run graph (S08)

- The line above the graph: the run-level reason in a sentence and its link (the holding run or the incident). It stays while the run waits and goes when it starts.
- A waiting job's node says its reason in place of "queued" or "waiting": "group busy", "needs approval", "self-hosted runner", "not known".
- A click on such a node opens the panel under its column, with the same rules as B35's panel (one at a time, ×, Escape, a click on the same node closes it): "Why <job> is waiting", the reason in a sentence, the evidence (the group and the holding run, the environment and who may approve, the labels), and the source ("Read from <file> at <short commit>" for groups and labels, "From GitHub" for approvals).
- VoiceOver reads the reason with the node's name.

## Contract

Changed in place (no release yet):

- `GetRunWorkflowResponse` gets `RunWait run_wait` and `repeated JobWait waits`.
- `RunWait`: `kind` (`WAIT_KIND_CONCURRENCY`, `WAIT_KIND_INCIDENT`, `WAIT_KIND_NOT_KNOWN`), `group`, `holder_run_id`, `holder_run_number`, `holder_workflow`, `holder_branch`, `unknown` (names), `incident_title`, `incident_url`.
- `JobWait`: `job_id`, `kind` (`WAIT_KIND_CONCURRENCY`, `WAIT_KIND_APPROVAL`, `WAIT_KIND_SELF_HOSTED`, `WAIT_KIND_NOT_KNOWN`), the run-level fields for a job-level group, `environments` (name, `can_approve`, reviewers), `labels`, `queued_since`, `note`.
- The app asks again when the run or one of its jobs changes status; the files and jobs come from the Core's caches then.

## Core

- `flow`: a pure function from the run's file, the run's facts, its jobs and the other cached runs with their files to the waits, next to `ExplainSkips`.
- `GetRunWorkflow` adds the waits while the run is not finished; `pending_deployments` is read only for a job that is `waiting`, once per change of its status.
- The status check is a small client with a five-minute cache, used only when the setting is on and the server is github.com.

## Tests

- Fake-server fixtures for every cause: a held group (workflow and job level), a group reading an unknown name, a holder outside the cache, an approval the user can and cannot give, a failed `pending_deployments` read, self-hosted labels and labels from an expression, a GitHub-hosted job queued over five minutes, an incident, an operational status.
- No status request with the setting off or on an Enterprise server.
- App tests for the line, the node words and the panel.

## Not In This Change

- The runner list and whether a runner is busy or offline (needs "Administration: read").
- The account's limit of jobs at a time (GitHub does not report it).
- Waits of local runs.
