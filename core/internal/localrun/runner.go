package localrun

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"runnir/core/internal/execution"
)

// Label marks every job container of a run so it can be removed afterwards.
const Label = "com.runnir.execution"

const (
	// Stopping and cleaning up fit in the 20 seconds the Core waits for
	// runs when it shuts down.
	stopGrace      = 8 * time.Second
	cleanupTimeout = 10 * time.Second
	maxScanLine    = 1 << 20
)

var ErrTimedOut = errors.New("the run took longer than its time limit and was stopped")

// Spec is an approved run: everything the runner needs, fixed at
// confirmation. It travels in execution.Job.Spec.
type Spec struct {
	IonsPath   string
	DockerPath string
	// DockerHost is the engine endpoint ions and the cleanup use.
	DockerHost string
	// UserHome is the user's home directory, for the Docker CLI only.
	UserHome       string
	RepositoryPath string
	Plan           Plan
	// CacheDir keeps the actions ions downloads, Node.js for them and the
	// tool cache between runs.
	CacheDir string
	// AllowExternalGitDir lets a job in the macOS sandbox read the git folder
	// a repository's .git file names when it is not a linked worktree's own
	// (a --separate-git-dir folder). Only the user's explicit permission sets
	// it; without it that folder stays closed.
	AllowExternalGitDir bool
	// GitHubInstance is the Enterprise web host the repository is on, so
	// ions fetches `uses:` actions from its API; empty for github.com. The
	// token is never given to ions.
	GitHubInstance string
	// Secrets and Variables the user set for this run, by upper-cased name.
	// They reach ions through pipes and are dropped when the run ends.
	Secrets   map[string]string
	Variables map[string]string
	// HostNode is Node.js on this Mac, for JavaScript actions in jobs that
	// run here; empty when none was found.
	HostNode string
	// ConcurrentJobs is how many jobs of a workflow run at once
	// (HostConcurrentJobs); 0 leaves ions's default, one at a time.
	ConcurrentJobs int
}

// Runner runs approved plans with ions. It implements execution.Runner.
type Runner struct {
	outputs *Outputs
	now     func() time.Time
	// grace is how long ions gets to stop after an interrupt.
	grace time.Duration
}

func NewRunner(outputs *Outputs) *Runner {
	return &Runner{outputs: outputs, now: time.Now, grace: stopGrace}
}

// Run runs the plan's selected lanes one after another, one ions each.
// Cancelling ctx interrupts the current ions's process group, kills it after
// a grace period, still removes the containers and starts no other lane. A
// chained lane runs only when the lane it follows succeeded; a failed lane
// stops nothing else.
func (r *Runner) Run(ctx context.Context, job execution.Job) error {
	spec, ok := job.Spec.(*Spec)
	if !ok || spec == nil {
		return execution.ErrEngineUnavailable
	}
	id := job.ExecutionID
	root, err := os.MkdirTemp("", "runnir-ions-")
	if err != nil {
		return fmt.Errorf("prepare the run: %w", err)
	}
	defer os.RemoveAll(root)
	defer func() { spec.Secrets, spec.Variables = nil, nil }()
	r.outputs.update(id, func(run *run) { run.masks = masksFor(spec.Secrets) })
	defer r.outputs.update(id, func(run *run) { run.masks = nil })
	if spec.CacheDir != "" {
		if err := os.MkdirAll(spec.CacheDir, 0o700); err != nil {
			return fmt.Errorf("prepare the cache: %w", err)
		}
	}

	lanes := spec.Plan.Selected()
	selected := map[string]string{}
	for _, lane := range lanes {
		selected[lane.WorkflowID] = laneTitle(lane)
	}
	succeeded := map[string]bool{}
	var failures []error
	for i, lane := range lanes {
		if ctx.Err() != nil {
			break
		}
		if source, waits := selected[lane.After]; lane.Kind == Chained && waits && !succeeded[lane.After] {
			r.outputs.skipLane(id, lane.WorkflowID, "Not run: "+source+" did not succeed")
			continue
		}
		dir := filepath.Join(root, strconv.Itoa(i))
		err := r.runWorkflow(ctx, spec, id, dir, lane)
		r.outputs.finishLane(id, lane.WorkflowID, r.now())
		switch {
		case err == nil:
			succeeded[lane.WorkflowID] = true
		case ctx.Err() != nil:
			return ctx.Err()
		default:
			failures = append(failures, err)
		}
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case len(failures) == 0:
		return nil
	case len(lanes) == 1:
		return failures[0]
	default:
		return fmt.Errorf("%d of %d workflows failed", len(failures), len(lanes))
	}
}

func laneTitle(lane Lane) string {
	if lane.WorkflowName != "" {
		return lane.WorkflowName
	}
	return filepath.Base(lane.WorkflowID)
}

// runWorkflow runs a lane within its time limit. In the macOS sandbox a
// lane whose ticked jobs run both on this Mac and in containers runs as
// several ions runs (Parts), so none in the sandbox gets the container
// engine; a job whose needs in an earlier one did not all succeed does not
// run.
func (r *Runner) runWorkflow(ctx context.Context, spec *Spec, id, dir string, lane Lane) error {
	timeout := spec.Plan.Limits.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	deadline := time.Now().Add(timeout)
	var parts []LanePart
	if len(lane.HostLabels) > 0 && !spec.Plan.HostUnsandboxed {
		parts = Parts(lane)
	}
	if len(parts) <= 1 {
		return r.runLane(ctx, spec, id, dir, lane, deadline)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("prepare the run: %w", err)
	}
	needs, ids := laneNeeds(lane), map[string]string{}
	for _, job := range lane.Jobs {
		ids[strings.ToLower(job.ID)] = job.ID
	}
	var failed error
	for i, part := range parts {
		keep, skipped := runnableJobs(part.Jobs, needs, ids, r.outputs.jobStates(id, lane.WorkflowID))
		r.outputs.skipJobs(id, lane.WorkflowID, skipped)
		if len(keep) == 0 {
			continue
		}
		piece, err := lanePart(lane, keep, part.Host)
		if err != nil {
			return fmt.Errorf("prepare the run: %w", err)
		}
		err = r.runLane(ctx, spec, id, filepath.Join(dir, strconv.Itoa(i)), piece, deadline)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrTimedOut):
			return err
		case err != nil && failed == nil:
			failed = err
		}
	}
	return failed
}

// runnableJobs is the part of a run that runs: without the jobs whose
// needs in an earlier part did not all succeed, nor the jobs that need one
// of those. skipped says why each of them does not run, by lower-cased key.
func runnableJobs(part map[string]bool, needs map[string][]string, ids map[string]string, states map[string]JobState) (keep map[string]bool, skipped map[string]string) {
	keep, skipped = map[string]bool{}, map[string]string{}
	for key := range part {
		keep[key] = true
	}
	for changed := true; changed; {
		changed = false
		for key := range keep {
			for _, need := range needs[key] {
				reason := ""
				switch {
				case skipped[need] != "" || (!part[need] && states[need] == JobNotRun):
					reason = "Not run: " + ids[need] + " did not run"
				case !part[need] && states[need] != JobSucceeded:
					reason = "Not run: " + ids[need] + " did not succeed"
				}
				if reason != "" {
					delete(keep, key)
					skipped[key] = reason
					changed = true
					break
				}
			}
		}
	}
	return keep, skipped
}

// lanePart is the lane as one of its parts runs it: only the jobs in keep
// (lower-cased keys) ticked, the file's copy holding only them, and the
// macOS labels only for a part on this Mac.
func lanePart(lane Lane, keep map[string]bool, host bool) (Lane, error) {
	part := lane
	part.Jobs = append([]JobPlan(nil), lane.Jobs...)
	for i := range part.Jobs {
		part.Jobs[i].Selected = part.Jobs[i].Selected && keep[strings.ToLower(part.Jobs[i].ID)]
	}
	if !host {
		part.HostLabels = nil
	}
	copied, err := Trim(lane.Copy, keep)
	if err != nil {
		return Lane{}, err
	}
	part.Copy = copied
	return part, nil
}

// runLane runs ions once for a lane, in its own scratch folder, until the
// deadline, and removes the lane's containers afterwards.
func (r *Runner) runLane(ctx context.Context, spec *Spec, id, dir string, lane Lane, deadline time.Time) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("prepare the run: %w", err)
	}
	if err := prepareScratch(dir); err != nil {
		return fmt.Errorf("prepare the run: %w", err)
	}
	if err := os.WriteFile(workflowCopy(dir, lane), lane.Copy, 0o600); err != nil {
		return fmt.Errorf("prepare the run: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "event.json"), lane.Payload, 0o600); err != nil {
		return fmt.Errorf("prepare the run: %w", err)
	}
	host := len(lane.HostLabels) > 0
	sandboxed := host && !spec.Plan.HostUnsandboxed
	cache := laneCache(spec, dir, host, sandboxed)
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return fmt.Errorf("prepare the cache: %w", err)
	}
	r.outputs.startLane(id, lane.WorkflowID, r.now())

	runCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	cmd := exec.Command(spec.IonsPath, Args(spec, lane, id, dir, cache)...)
	cmd.Env = ionsEnv(spec, dir)
	if host {
		// Jobs on this Mac: ions and everything it starts run in the macOS
		// sandbox, with the shims first on the PATH; without it, as the
		// user asked, only the sudo shim is there.
		profile, err := prepareHost(spec, dir, cache, sandboxed)
		if err != nil {
			return fmt.Errorf("prepare the jobs on this Mac: %w", err)
		}
		if sandboxed {
			cmd = exec.Command(SandboxExec, append([]string{"-f", profile, spec.IonsPath}, Args(spec, lane, id, dir, cache)...)...)
		}
		cmd.Env = hostEnv(spec, ionsEnv(spec, dir), dir, sandboxed)
	}
	cmd.Dir = dir
	setProcessGroup(cmd)
	var feeds []*valueFeed
	var err error
	if PassesValues {
		if feeds, err = attachValues(cmd, dir, spec); err != nil {
			return fmt.Errorf("prepare the run: %w", err)
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		closeFeeds(feeds)
		return fmt.Errorf("start ions: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		closeFeeds(feeds)
		return fmt.Errorf("start ions: %w", err)
	}
	if err := cmd.Start(); err != nil {
		closeFeeds(feeds)
		return fmt.Errorf("start ions: %w", err)
	}
	for _, feed := range feeds {
		feed.send()
	}

	var readers sync.WaitGroup
	readers.Add(2)
	go r.read(&readers, id, stdout, false)
	go r.read(&readers, id, stderr, true)
	waited := make(chan error, 1)
	go func() {
		readers.Wait() // Wait closes the pipes; read them to the end first
		waited <- cmd.Wait()
	}()

	var waitErr error
	stopped := false
	select {
	case waitErr = <-waited:
	case <-runCtx.Done():
		stopped = true
		if ctx.Err() != nil {
			r.outputs.update(id, func(run *run) { run.snap.Phase = PhaseStopping })
		}
		_ = interruptGroup(cmd)
		select {
		case waitErr = <-waited:
		case <-time.After(r.grace):
			_ = killGroup(cmd)
			waitErr = <-waited
		}
	}

	// ions has exited; a write it never read is ended here.
	for _, feed := range feeds {
		feed.finish()
	}

	exitCode := -1
	var exitErr *exec.ExitError
	switch {
	case waitErr == nil:
		exitCode = 0
	case errors.As(waitErr, &exitErr) && exitErr.ExitCode() >= 0:
		exitCode = exitErr.ExitCode()
	}
	r.outputs.update(id, func(run *run) {
		run.snap.ExitCode = exitCode
		if run.snap.Phase != PhaseStopping {
			run.snap.Phase = PhaseCleaningUp
		}
	})
	problem := r.cleanup(spec, id)
	r.outputs.update(id, func(run *run) {
		if problem != "" {
			run.snap.CleanupProblem = problem
		}
		if run.snap.Phase == PhaseCleaningUp {
			run.snap.Phase = PhaseRunning
		}
	})

	switch {
	case stopped && errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
		return ErrTimedOut
	case stopped:
		return ctx.Err()
	case waitErr == nil:
		return nil
	case exitCode > 0:
		return exitError(exitCode)
	default:
		return errors.New("ions stopped unexpectedly")
	}
}

// workflowCopy is where a lane's copy of its workflow file goes: its own
// name, so ions names the workflow as the repository does.
func workflowCopy(dir string, lane Lane) string {
	return filepath.Join(dir, "workflows", filepath.Base(lane.WorkflowID))
}

func (r *Runner) read(wg *sync.WaitGroup, id string, stream io.Reader, stderr bool) {
	defer wg.Done()
	readLines(stream, maxScanLine, func(line string, skipped int) {
		if skipped > 0 {
			line = fmt.Sprintf("Runnir: a line of %d bytes is longer than %d MiB and was left out.", skipped, maxScanLine>>20)
		}
		r.outputs.update(id, func(run *run) { run.consume(line, r.now(), stderr) })
	})
}

// readLines calls fn with each line of stream, without its line ending, until
// the stream ends. It holds at most limit bytes of a line: a longer line is
// passed over to its end without being kept, and fn gets an empty line and
// the line's length as skipped, so the lines after it are still read (and
// ions never blocks on a full pipe).
func readLines(stream io.Reader, limit int, fn func(line string, skipped int)) {
	reader := bufio.NewReaderSize(stream, 64*1024)
	var line []byte
	length, over := 0, false
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(fragment) > 0 {
			length += len(fragment)
			if !over && len(line)+len(fragment) > limit+1 { // +1: the line ending is not part of the line
				over, line = true, nil
			}
			if !over {
				line = append(line, fragment...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if length > 0 {
			if over {
				skipped := length // the line's bytes, without its ending
				if err == nil {
					skipped--
				}
				fn("", skipped)
			} else {
				fn(strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r"), 0)
			}
		}
		line, length, over = line[:0], 0, false
		if err != nil {
			return
		}
	}
}

func prepareScratch(dir string) error {
	for _, sub := range []string{"home", "config", "workflows"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600)
}

// Args is ions's full command line. Every value is fixed by Runnir or comes
// from the approved plan; nothing from the repository adds flags. cache is
// the lane's cache folder (laneCache).
func Args(spec *Spec, lane Lane, executionID, scratch, cache string) []string {
	plan := spec.Plan
	// Values are joined to their flags and the file follows "--", so no
	// value can be read as a flag of its own.
	args := []string{
		"run",
		"--dir=" + spec.RepositoryPath,
		"--event=" + lane.Event,
		"--event-file=" + filepath.Join(scratch, "event.json"),
		// The scenario decided that the lane runs, also a lane the user
		// ticked that its event would not start.
		"--always",
		"--events=json",
		"--temp=" + filepath.Join(scratch, "run"),
		"--cache=" + cache,
		// Secrets and variables come only through Runnir's pipes.
		"--secrets-file=" + valueFile(scratch, SecretsFile),
		"--vars-file=" + valueFile(scratch, VarsFile),
		"--container-label=" + Label + "=" + executionID,
		// Never mount the engine's socket into containers, and refuse what a
		// workflow's container: or services: ask that would weaken their
		// isolation (--privileged, capabilities, devices, the host's
		// namespaces, folders of this Mac).
		"--no-docker-socket",
		"--strict-containers",
		// An image the engine has is used as it is, as act's --pull=false
		// did: its registry is not asked about it before every job, which
		// takes most of the time of a short job.
		"--pull=missing",
		// No job runs on this Mac itself but those the plan put there,
		// the lane's macOS jobs; the others run only in containers.
		"--no-host",
	}
	if len(lane.HostLabels) > 0 {
		args = append(args, "--host-labels="+strings.Join(lane.HostLabels, ","))
	}
	if plan.Limits.CPUs > 0 {
		args = append(args, "--container-cpus="+strconv.Itoa(plan.Limits.CPUs))
	}
	if plan.Limits.MemoryBytes > 0 {
		args = append(args, "--container-memory="+strconv.FormatUint(plan.Limits.MemoryBytes, 10))
	}
	labels := make([]string, 0, len(Platforms))
	for label := range Platforms {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		args = append(args, "--platform="+label+"="+Platforms[label])
	}
	if spec.GitHubInstance != "" {
		args = append(args, "--api-url=https://"+spec.GitHubInstance+"/api/v3")
	}
	if spec.ConcurrentJobs > 0 {
		args = append(args, "--parallel="+strconv.Itoa(spec.ConcurrentJobs))
	}
	return append(args, "--", workflowCopy(scratch, lane))
}

// exitError says what an exit code of ions means.
func exitError(code int) error {
	switch code {
	case 1:
		return errors.New("a job failed")
	case 2:
		return errors.New("ions could not read the workflow")
	case 3:
		return errors.New("some jobs could not run here")
	case 4:
		return errors.New("the event does not start the workflow")
	case 130:
		return errors.New("the run was cancelled")
	}
	return fmt.Errorf("ions exited with code %d", code)
}

// valueFile is the pipe link where values are passed, else the empty file.
func valueFile(scratch, name string) string { return valueFileFor(PassesValues, scratch, name) }

func valueFileFor(passesValues bool, scratch, name string) string {
	if passesValues {
		return filepath.Join(scratch, name)
	}
	return filepath.Join(scratch, "empty")
}

// ionsEnv gives ions a private home, so neither the user's Docker
// credentials nor anything else of their home applies, and passes on no
// token from the Core's environment. The Docker CLI is on the PATH for the
// containers.
func ionsEnv(spec *Spec, scratch string) []string {
	path := "/usr/bin:/bin:/usr/sbin:/sbin"
	if runtime.GOOS == "windows" {
		path = filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	if spec.DockerPath != "" {
		path = filepath.Dir(spec.DockerPath) + string(os.PathListSeparator) + path
	}
	return []string{
		"HOME=" + filepath.Join(scratch, "home"),
		"XDG_CONFIG_HOME=" + filepath.Join(scratch, "config"),
		"PATH=" + path,
		"LANG=C",
		"TMPDIR=" + scratch,
		"DOCKER_HOST=" + dockerHost(spec.DockerHost),
	}
}

// laneCache is ions's cache folder for a lane: the actions it downloads,
// Node.js for them and the tool cache setup actions install into. A lane in
// the macOS sandbox gets its workspace's own (sandboxedCache).
func laneCache(spec *Spec, scratch string, host, sandboxed bool) string {
	cache := spec.CacheDir
	if sandboxed {
		cache = sandboxedCache(spec)
	}
	if cache == "" {
		return filepath.Join(scratch, "cache")
	}
	return cache
}

// hostEnv is ions's environment for a lane with jobs on this Mac: their
// steps get it, with the shims and tools on the PATH and the scratch home
// as Foundation's home too, so Xcode's DerivedData and caches stay in it. In
// the sandbox it names no container engine: that run starts none.
func hostEnv(spec *Spec, env []string, dir string, sandboxed bool) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, "PATH=") {
			entry = "PATH=" + hostPath(filepath.Join(dir, "bin"), spec.HostNode)
			if !sandboxed && spec.DockerPath != "" {
				entry += ":" + filepath.Dir(spec.DockerPath)
			}
		}
		if sandboxed && strings.HasPrefix(entry, "DOCKER_HOST=") {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "CFFIXED_USER_HOME="+filepath.Join(dir, "home"))
}

func dockerHost(endpoint string) string {
	if endpoint == "" {
		return "unix:///var/run/docker.sock"
	}
	return endpoint
}

// cleanup removes the run's containers, networks and volumes that ions left
// behind, for example after it was killed. It returns a problem for the
// user, or "".
func (r *Runner) cleanup(spec *Spec, executionID string) string {
	if spec.DockerPath == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	env := []string{"HOME=" + spec.UserHome, "PATH=" + filepath.Dir(spec.DockerPath) + string(os.PathListSeparator) + "/usr/bin:/bin", "LANG=C",
		"DOCKER_HOST=" + dockerHost(spec.DockerHost)}
	list := exec.CommandContext(ctx, spec.DockerPath, "ps", "--all", "--quiet", "--filter", "label="+Label+"="+executionID)
	list.Env = env
	out, err := list.Output()
	if err != nil {
		return "Runnir could not check for containers left by this run. Look for containers labelled " + Label + "=" + executionID + " in your container engine."
	}
	ids := strings.Fields(string(out))
	defer func() {
		// The networks and the volumes go once their containers are gone.
		// The volumes are those ions makes for the named volumes of a job,
		// as its own; they are removed by name, since volume prune keeps
		// named volumes in Docker 23 and later without --all, which older
		// ones do not know.
		prune := exec.CommandContext(ctx, spec.DockerPath, "network", "prune", "--force", "--filter", "label="+Label+"="+executionID)
		prune.Env = env
		_ = prune.Run()
		volumes := exec.CommandContext(ctx, spec.DockerPath, "volume", "ls", "--quiet", "--filter", "label="+Label+"="+executionID)
		volumes.Env = env
		if out, err := volumes.Output(); err == nil && len(strings.Fields(string(out))) > 0 {
			rm := exec.CommandContext(ctx, spec.DockerPath, append([]string{"volume", "rm", "--force"}, strings.Fields(string(out))...)...)
			rm.Env = env
			_ = rm.Run()
		}
	}()
	if len(ids) == 0 {
		return ""
	}
	remove := exec.CommandContext(ctx, spec.DockerPath, append([]string{"rm", "--force", "--volumes"}, ids...)...)
	remove.Env = env
	if err := remove.Run(); err != nil {
		return fmt.Sprintf("Cleanup failed: %d container%s of this run may still exist. Retry, or remove %s in your container engine.",
			len(ids), map[bool]string{true: "", false: "s"}[len(ids) == 1], map[bool]string{true: "it", false: "them"}[len(ids) == 1])
	}
	return ""
}
