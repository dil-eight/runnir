# 0010 ions for Local Runs

Status: accepted, 2026-12-16. Replaces [ADR 0006](0006-bundled-act-for-local-runs.md): local runs use [ions](https://github.com/dil-eight/ions) instead of act. What ADR 0006 says about the container engine, the macOS sandbox, jobs that need GitHub and the Beta badge still holds; where it names act, read ions.

## Context

act runs a workflow close to GitHub, but in its own way, and ADR 0006 lists the differences a local run showed: a matrix whose `runs-on` is an expression got the runner of one entry, parallel jobs broke the shared tool cache, `extensions.worktreeConfig` emptied `github.sha`, and act's container options never reached service containers or jobs with a `container:`. ions is written to behave as GitHub does, and every difference it knows of is recorded, with how it was checked against GitHub, in its [docs/differences.md](https://github.com/dil-eight/ions/blob/main/docs/differences.md). Its JSON events ([docs/events.md](https://github.com/dil-eight/ions/blob/main/docs/events.md), schema 1) are a documented format, not a log.

## Decision

- Runnir bundles ions, built from source during the app build from the module pinned in `third_party/ions`; `go.sum` checks every module it is built from. It is a universal helper in `Contents/Helpers/ions`, signed like the Core, and in the CLI archives `ions` with `ions-NOTICES.txt`. There is no installed version to choose: the setting **Use installed act** and its Homebrew button are gone, and the gRPC fields for them are reserved.
- Every run uses a fixed command line; nothing from the repository adds flags, values are joined to their flags and the workflow file comes after `--`:
  - `run --dir=<repository> --event=<lane's event> --event-file=<payload> --always` with the lane's copy of the workflow (the ticked jobs and the jobs they need), as with act;
  - `--events=json`, read event by event;
  - `--temp` in the run's scratch folder and `--cache` in `~/Library/Caches/Runnir/ions` (the workspace's own folder for a lane in the macOS sandbox);
  - `--secrets-file` and `--vars-file` naming `secrets.json` and `vars.json` in the scratch folder, links to the pipes ions inherits (fd 3 and 4), so no value is on disk, in argv or in ions's environment. `GITHUB_TOKEN` is no longer passed empty: ions never asks the `gh` CLI for a token;
  - `--container-label=com.runnir.execution=<id>`, `--container-cpus` and `--container-memory`, which ions gives to every container and network it starts: services and jobs with a `container:` included, where act gave them only to job containers without one;
  - `--no-docker-socket`, so the engine's socket is never mounted;
  - `--strict-containers`, which refuses a `container:` or service that asks for `--privileged`, added capabilities, devices, security options, the host's namespaces or folders of this Mac, as act's `auto` policy did, and since ions 9b82b6c also files of this Mac that the Docker CLI reads or writes (`--env-file`, `--label-file`, `--cidfile`), a volume driver or its options (the local driver binds any folder with `device=`), `--link` and any network but `bridge` and `none`. A named volume is the job's own: ions makes it under a name of its own with the run's label and removes it with the job's containers, where the engine would give the job the volume of that name another project keeps;
  - `--pull=missing` (since 2026-12-21, ions 13087df): an image the engine has is used as it is, as act's `--pull=false` did, where GitHub and ions by default ask its registry before every job;
  - `--no-host`: no job runs on this Mac itself but those the plan put there. A lane with macOS jobs adds `--host-labels` with their labels; every other job runs only in a container. Without it ions would run a `self-hosted` job, or the macOS entry of a matrix, on the Mac outside the sandbox;
  - `--platform <label>=<image>` for every runner label Runnir stands in for, with the same `catthehacker/ubuntu` images as before;
  - `--api-url` for a repository on GitHub Enterprise Server, and `--parallel` for the jobs that run at once (the limit of ADR 0006).
- ions runs in the scratch folder with its own `HOME` and `XDG_CONFIG_HOME`, a `PATH` with the Docker CLI's folder, and `DOCKER_HOST`; no token reaches it, so it downloads actions from api.github.com without one.
- The exit code says how a run ended: 1 a job failed, 2 ions could not read the workflow, 3 some jobs could not run here, 4 the event does not start the workflow, 130 cancelled. After the run the Core removes the containers, networks and volumes with the run's label.

## Consequences

- A job with `runs-on: ${{ matrix.os }}` runs again: ions works out `runs-on` for each entry, so an entry for Linux runs in a container and one for macOS is not supported unless it was ticked to run on this Mac.
- A job that is not in a container on GitHub runs here in a container of the platform image, as a job with a `container:` does on GitHub: services are reached by their names, not on `localhost`; the workspace is `/__w/<name>/<name>`; the steps "Initialize containers" and "Stop containers" appear. ions's differences list has the details.
- Each job gets a network of its own, as on GitHub, where act used the engine's bridge network.
- The actions ions downloads are kept between runs and are read-only in a job's container, so one run cannot change what a later run executes. A job in a container gets an empty tool cache of its own, as a job on a GitHub-hosted runner does, so `setup-go` and the like download their tool in every job. act's shared `act-toolcache` volume made parallel jobs of a matrix install the same tool into one folder at once and break each other's copy; ions did the same with its shared folder until 72afc54. Jobs on this Mac share the cache folder's tool cache, as a self-hosted runner's jobs do.
- A job in a container reaches nothing of this Mac but the folders ions shares with it (since ions 9b82b6c): checkout, the artifact and cache actions, hashFiles, the files a step writes to `GITHUB_ENV` and the others, local actions and Docker builds go into them through an `os.Root`, so a link the job put there is not followed out of them, and paths in their inputs are paths in the container. Before, a link in the workspace let an upload read any file of this Mac and a download or a restored cache write anywhere. `/__w/_actions` holds only the actions the job uses, not every action the cache keeps for other repositories, and `runner.temp`, `github.workspace` and the other paths in expressions are those in the container, as on GitHub, where they were the Mac's. An image whose name starts with `-` is refused, since the engine would take it for an option. Since ions 9a1287c the job's home, which a Docker action gets as `/github/home`, and the file of the event are outside the folders the job shares, and each job has a file of the event of its own: before, a job that put a link in place of `_temp/_github_home` gave the next Docker action any folder of this Mac, writable, and a Docker action could change the event the later jobs of the run read.
- An image the engine has is not compared with its registry, so a tag that has moved there runs as the copy on this Mac until the engine pulls it again. A short job in a container no longer waits for the registry: three `run` steps in `catthehacker/ubuntu:act-latest` took a median of 0.55 s instead of 1.59 s on OrbStack.
- Without a token ions has GitHub's 60 requests an hour for downloads; it keeps what it downloaded and asks with ETags, so a run of actions already in the cache costs little.
- `actions/checkout` runs with the git command line, so `extensions.worktreeConfig` is no problem.
- The local runs table renames `act_version` to `ions_version` (schema v2).
- Updating ions is a deliberate change: bump `third_party/ions`, run the local-run tests, including `go test -tags e2e ./internal/localrun/` against a real engine, and regenerate the notices.

## Verified

On OrbStack on 2026-12-16 with ions 72afc54 (end-to-end tests under the `e2e` build tag, and `runnir local start` without the app):

- a job ran and its output and state came through; secrets were empty and `GITHUB_TOKEN` too; a repository `.env` and `.secrets` did not apply; uncommitted files reached the job and `.gitignore`d ones did not;
- secrets and variables reached the job through the pipes and were masked in the output;
- the engine's socket was absent in the job;
- a job container carried the run's label, 2 CPUs and 512 MB, a network of its own, and no mount of the engine's socket, the repository or the home folder;
- cancelling stopped the run in under a second and left no containers;
- a macOS job ran in the sandbox: the home folder, the Keychain, the engine, SSH agents, the pasteboard and launching apps were closed, and `sudo` gave no root;
- a workflow with a macOS job between two container jobs ran in three parts, the macOS one without the engine;
- Runnir's own Go Core `cross-build` matrix (six jobs in parallel, each with `actions/checkout@v7` and `actions/setup-go@v7`) succeeded in `catthehacker/ubuntu:act-latest`; with the shared tool cache five of the six had failed in `setup-go`;
- on 2026-12-22 with ions 9b82b6c, a cancelled run whose job had a named volume left no containers and no volumes, and a volume ions made carried the run's label, so the Core removes it when ions is killed.
- on 2026-12-22 with ions 9a1287c, a job in a container that replaced `_temp/_github_home` with a link to a folder of this Mac gave a Docker action an empty home: the action read nothing of the folder and wrote nothing to it.
