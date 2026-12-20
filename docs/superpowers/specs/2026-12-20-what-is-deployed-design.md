# What is deployed in each environment (B37)

Status: design approved on 2026-12-20. Backlog: B37 in the [MVP checklist](../../product/mvp-implementation-checklist.md). Builds on the repository's GitHub access (B26/B27) and the permission reporting of "Pull requests: read". Not drawn in `runnir.pen` yet.

## Problem

Which commit runs in staging or production, since when, and which run put it there, is spread over GitHub's environments page, each deployment's statuses and the runs. Runnir shows runs but not what they deployed.

## Decisions

| Question | Decision |
| --- | --- |
| Where it shows | A new sidebar section, Deployments, next to Runs |
| What it shows | Each environment of the repository with its latest deployment; a click opens the environment's history |
| When it is read | When the section is open: the Core reads GitHub then and keeps the answer in memory for a minute. Nothing is written to disk, nothing is read in the background and nothing notifies |
| The permission | "Deployments: read" becomes a required permission of Runnir Desktop, like "Pull requests: read", and a required permission of a fine-grained token. Only the app's owner can add it to the GitHub App, in its settings on GitHub; each installation's owner then accepts it |
| Enterprise servers | Read the same way |
| Local runs | Not part of it: act creates no deployments |

## The section

- Deployments lists the repository's environments in GitHub's order, at most 30. Each row: the environment's name; its latest deployment's short commit and ref; when it was created; the state of its latest status (success, failure, error, in progress, queued, pending, inactive), with the outcome icons runs use; and Open run when the status links to a run.
- An environment without a deployment says "Nothing deployed yet". A repository without environments and deployments says so in the section's empty state.
- A click on an environment opens its history: the deployments to it, newest first, 30 a page, each with its commit, ref, creator, time and latest status, and More at the end while GitHub has more.
- Open run opens the run in Runnir's inspector when the run is in the workspace's saved runs, otherwise on GitHub.
- An installation that has not accepted "Deployments: read", or a token without it, shows the same help as other missing permissions, naming this one and what accepting it gives. GitHub out of reach: the section says so and offers Try Again.

## The run of a deployment

GitHub has no run id on a deployment. A deployment made by a workflow job has statuses whose `log_url` (or, without one, `target_url`) is the run's page, `/{owner}/{repo}/actions/runs/{id}`, often followed by `/job/{id}`. The Core takes the run id from the latest status that has such a URL on the repository's own server; a deployment made otherwise has no run.

## Contract

New, in `runnir_core.proto`:

- `ListDeployments(ListDeploymentsRequest{repository_id})` returns `ListDeploymentsResponse{status, environments: [EnvironmentDeployment{name, latest: Deployment}], more_environments}`. `latest` is unset for an environment with no deployment; `more_environments` is true when the repository has more than 30.
- `ListEnvironmentDeployments(ListEnvironmentDeploymentsRequest{repository_id, environment, page})` returns `{status, deployments: [Deployment], more}`.
- `Deployment{id, sha, ref, creator, created_at, state, state_at, description, run_id, url}`: `state` is the latest status's state as GitHub names it, empty without a status; `run_id` is 0 without a run; `url` is the status's `environment_url` when it has one.
- `status` is the usual `GitHubStatus`, so a missing permission is told as elsewhere.

## Core

- `github`: `Deployments(owner, name, environment, page, perPage)` and `DeploymentStatuses(owner, name, id, perPage)`; the run id read from a status URL.
- `server`: `ListDeployments` reads the environments (the existing `Environments`), then each one's newest deployment and its newest status, at most 30 environments and four requests at a time. `ListEnvironmentDeployments` reads one page and the newest status of each deployment on it. Answers are kept in memory per repository, environment and page for a minute.
- `github.RequiredPermissions` gains `deployments: read`; `FineGrainedRequirements` gains Deployments (Read-only, "Show what is deployed in each environment.", breaks: "What is deployed in each environment is not shown.") with `/deployments` as its probe.

## Tests

- Core, against a fake GitHub: no environments; an environment with no deployment; one in progress; one failed; one inactive; several environments; more than 30 environments; a history over two pages; a status that links to a run and one that does not; a missing permission; GitHub out of reach.
- `github`: the run id from `log_url` and `target_url`, with and without `/job/{id}`, and a URL of another repository or server gives none.
- App: the mapping of the answers, the rows' words and the empty, missing-permission and failed states.

## Docs

- `docs/security/github-authentication.md`: "Deployments: read" in the app's permissions and the token's.
- The checklist, implementation status, and the website's permissions page at the next tag.

## Not In This Change

- Deploying, approving or rolling back from the section (approval stays in the run graph, B36).
- Notifications when an environment changes.
- Deployments without an environment GitHub lists, and environments of other repositories.
- Showing the section for a local run.
