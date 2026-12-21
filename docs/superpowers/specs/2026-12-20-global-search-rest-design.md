# Global search: files, jobs, settings items and one local run (B43)

Status: design approved on 2026-12-20. Backlog: B43 in the [MVP checklist](../../product/mvp-implementation-checklist.md). Completes three of the four gaps the [global search spec](2026-10-26-global-search-and-notification-bell-design.md) lists under "Not built". The fourth, a Workspace Manager state for a folder that needs access, stays out. Not drawn in `runnir.pen` yet.

## Problem

The global search finds runs, pull requests, workflows by name and path, local runs and settings. It does not find:

- a job of a workflow, or a line of a workflow file;
- a setting at its item: it opens Settings at the section, and the user looks for the item;
- one particular local run: a result opens the latest run, because the app shows no other.

## Decisions

| Question | Decision |
| --- | --- |
| Where file contents come from | The Core reads the workspace's folder: the open repository's root, or, for a closed workspace, its folder from the folder index (`folders.json`). The app has no App Sandbox, so no folder grant is needed |
| What is searched in files | `.github/workflows/*.yml` and `*.yaml`: each job by its id and name, and each line by its text. Files over 512 KB are skipped |
| Query words in files | Only the plain words of the query. Qualifiers (`branch:`, `status:` and the rest) do not apply to files, so a query made of qualifiers alone finds no file hits |
| Where file results show | The Workflows tab, in two groups: "Jobs" and "In files" |
| A job result | Opens the Overview with its workflow chosen |
| A line result | Opens the file in the Workspace editor, scrolled to the line and marked |
| A setting result | Opens Settings at its section, scrolled to the item, and marks it for about 1.5 seconds |
| Local run history | A new RPC `ListLocalRuns`; a Runnir `DropdownPicker` of past runs in the Local run tab header |
| A past run whose output is gone | The tab shows its summary and says the output is kept only for the last 20 runs until Runnir Core restarts |

## Files and jobs

### Core

`SearchWorkspaces` gains file hits per workspace. For each searched workspace:

1. The folder: an open workspace gives its repository root. A closed one gives the folder that `folders.json` maps to its id. No folder, or one that is missing or cannot be read, gives no file hits and the problem "Its workflow files could not be read; names are searched only." The rest of the workspace's hits stay.
2. The files: `.github/workflows/*.yml` and `*.yaml` directly in that folder, read from disk as they are now, not from Git. Nothing runs `git`. A file over 512 KB is skipped.
3. Jobs: each file goes through `flow.Parse`. A job matches when every plain word of the query is in its id or its name, case ignored. A file that does not parse gives no jobs; its lines are still searched.
4. Lines: a line matches when every plain word is in it, case ignored. The hit keeps the line number (from 1) and the line, cut to 200 characters around the first word.
5. Limits: the same per-kind limit as the other kinds (8 by default, 50 at most), counted for jobs and for lines separately, with a matched count beside each, as for runs.

The read runs in the parallel pass that already reads each workspace's database, so a workspace's files cost one directory read and one read per file.

### Contract

In `runnir_core.proto`, `WorkspaceSearchHits` gains:

- `repeated SearchedJob jobs = 14; uint32 jobs_matched = 15;`
- `repeated SearchedFileLine file_lines = 16; uint32 file_lines_matched = 17;`
- `string files_problem = 18;` — set when the folder could not be read; the workspace's `problem` stays for its database.

`SearchedJob{workflow_path, workflow_name, job_id, job_name, line}` — `line` is where the job's key is in the file, 0 when unknown.
`SearchedFileLine{workflow_path, line, text}`.

### App

- The Workflows tab lists, after workflows and local runs, a "Jobs" group (job name, then "workflow name · workspace") and an "In files" group (the line's text with the words marked, then "path:line · workspace").
- A job opens the Overview with its workflow chosen, as a workflow result does.
- A line opens the Workspace section with the Editor tab, the file chosen and the editor scrolled to the line (`CodeEditor.reveal(line:)`), the line marked until the user edits or picks another file. A file with unsaved changes is not replaced: the editor shows it as it is and goes to the line.
- A closed workspace's results carry its "saved N days ago" note only for saved data; file hits say nothing of age, as the files are read now.

## A setting at its item

- `SearchDestination.setting` carries the `SettingsItem` id beside its section.
- Each settings section gives every searchable item an anchor (`.id(itemID)` inside a `ScrollViewReader`). Opening Settings with an item scrolls to it and marks it with the selection tint for about 1.5 seconds, then the tint fades.
- An item id the section does not hold opens the section at its top, as now.
- A unit test checks that every `SettingsItem` in the search list names an anchor its section declares.

## One local run

### Core

A new RPC `ListLocalRuns(ListLocalRunsRequest{repository_id, limit}) returns (ListLocalRunsResponse{runs})`. It gives the workspace's local runs, newest first, at most `limit` (default 50, at most 200), merged as `runnir_list_local_runs` already merges them: the saved history (`local_runs`) and the runs the Core holds in memory. Each `ListedLocalRun{execution_id, scenario, workflow_paths, state, message, started_at, finished_at, output_kept}`; `output_kept` says the Core still holds its output. The MCP tool and the RPC share one function.

### App

- The Local run tab shows when the workspace has any local run, not only a run of this session.
- Its header gains a `DropdownPicker` of the runs: scenario, state and "started 2 h ago". It lists what `ListLocalRuns` gave when the tab opened and adds a run when one starts. The newest is chosen by default.
- Choosing a run with `output_kept` loads `GetLocalRunOutput` and shows it as the tab shows the latest run now, live if it is still running.
- Choosing one without it shows its summary (scenario, workflows, state, start and finish, message) and the note "Runnir keeps the output of the last 20 local runs until Runnir Core restarts."
- A local run result leads to `.localRun(executionID:)` and opens the tab with that run chosen; `.localRuns` stays for the MCP, which shows the current run. A chosen past run is read apart from the workspace's current run: it never replaces it, and never notifies again.

## Out of scope

- The Workspace Manager state for a folder that needs access.
- Files other than `.github/workflows`, other branches or commits, and qualifiers on files.
- Keeping local run output across Core restarts.
- Highlighting a job's node in the Overview.

## Tests

- Core: jobs found by id and by name; lines found with their numbers; plain words only, a qualifier-only query finds no file hits; a file over 512 KB skipped; a file that does not parse gives lines but no jobs; a closed workspace read through `folders.json`; a missing folder gives `files_problem` and keeps the other hits; per-kind limits and matched counts; `ListLocalRuns` merges history and held runs, sets `output_kept`, applies the limit.
- App: the Jobs and In files groups and their destinations; a line opens the editor at the line; a setting opens at its item; every settings item has an anchor; the local run picker lists runs, chooses one, and shows the summary note when the output is gone; a local run result chooses its run.
