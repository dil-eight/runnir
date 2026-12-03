package localrun

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"runnir/core/internal/execution"
)

var fakeDir string

func TestMain(m *testing.M) {
	// Tests read macOS runners as on Linux unless they say otherwise, so
	// they pass on every system.
	hostOS = "linux"
	dir, err := os.MkdirTemp("", "runnir-fake-")
	if err != nil {
		panic(err)
	}
	fakeDir = dir
	for _, name := range []string{"act", "docker", "sandbox-exec"} {
		out := filepath.Join(dir, name)
		if runtime.GOOS == "windows" {
			out += ".exe"
		}
		build := exec.Command("go", "build", "-o", out, "./testdata/fake")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if output, err := build.CombinedOutput(); err != nil {
			panic(string(output))
		}
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeTools copies the fake act and docker into a fresh directory with the
// given act script, so tests do not share recordings.
func fakeTools(t *testing.T, script map[string]any) (actPath, dockerPath, dir string) {
	t.Helper()
	dir = t.TempDir()
	for _, name := range []string{"act", "docker", "sandbox-exec"} {
		file := name
		if runtime.GOOS == "windows" {
			file += ".exe"
		}
		data, err := os.ReadFile(filepath.Join(fakeDir, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	encoded, _ := json.Marshal(script)
	if err := os.WriteFile(filepath.Join(dir, "act.json"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	actPath, dockerPath = filepath.Join(dir, "act"), filepath.Join(dir, "docker")
	if runtime.GOOS == "windows" {
		actPath += ".exe"
		dockerPath += ".exe"
	}
	return actPath, dockerPath, dir
}

type recorded struct {
	Args []string `json:"args"`
	Env  []string `json:"env"`
	Dir  string   `json:"dir"`
}

func invocations(t *testing.T, dir, name string) []recorded {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, name+".invocations"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []recorded
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		var r recorded
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func testSpec(t *testing.T, actPath, dockerPath string) *Spec {
	repo := t.TempDir()
	return &Spec{
		ActPath: actPath, DockerPath: dockerPath, DockerHost: "unix:///tmp/engine.sock",
		UserHome: t.TempDir(), RepositoryPath: repo, CacheDir: filepath.Join(t.TempDir(), "cache"),
		Plan: Plan{
			Lanes: []Lane{lane(".github/workflows/ci.yml", "push",
				JobPlan{ID: "lint", Support: Supported},
				JobPlan{ID: "build-ios", Support: Unsupported, Reason: "Not supported locally: macOS runner"})},
			Limits: Limits{CPUs: 2, MemoryBytes: 1 << 30, Timeout: time.Minute},
		},
	}
}

// lane is a direct lane of a workflow with every job given ticked, its copy
// naming them and a payload naming its event.
func lane(workflow, event string, jobs ...JobPlan) Lane {
	copied := "on: " + event + "\njobs:\n"
	for i := range jobs {
		jobs[i].Selected = true
		copied += "  " + jobs[i].ID + ":\n    runs-on: ubuntu-latest\n    steps: [{run: echo}]\n"
	}
	return Lane{WorkflowID: workflow, WorkflowName: strings.TrimSuffix(filepath.Base(workflow), ".yml"), Kind: Direct, Event: event,
		Jobs: jobs, Copy: []byte(copied), Payload: []byte(`{"event":"` + event + `"}`)}
}

func startRun(t *testing.T, spec *Spec) (*Runner, *Outputs, execution.Job) {
	outputs := NewOutputs()
	runner := NewRunner(outputs)
	job := execution.Job{ExecutionID: "exec_test", RepositoryID: "repo", RepositoryPath: spec.RepositoryPath, Spec: spec}
	outputs.Create(job.ExecutionID, job.RepositoryID, spec.Plan, "0.2.89", false, "OrbStack")
	return runner, outputs, job
}

const (
	startLine  = `{"level":"info","job":"CI/lint","jobID":"lint","msg":"🚀  Start image=catthehacker/ubuntu:act-latest","time":"2026-10-20T10:00:00Z"}`
	outputLine = `{"level":"info","job":"CI/lint","jobID":"lint","raw_output":true,"msg":"\u001b[32mok\u001b[0m\n"}`
	doneLine   = `{"level":"info","job":"CI/lint","jobID":"lint","jobResult":"success","msg":"🏁  Job succeeded"}`
	failLine   = `{"level":"info","job":"CI/lint","jobID":"lint","jobResult":"failure","msg":"🏁  Job failed"}`
)

func TestSuccessfulRunRecordsOutputAndJobs(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "ghp_should_not_leak")
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"lines": []string{startLine, outputLine, doneLine}, "stderr": []string{"plain text"}})
	spec := testSpec(t, actPath, dockerPath)
	runner, outputs, job := startRun(t, spec)

	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	if snap.ExitCode != 0 || snap.CleanupProblem != "" {
		t.Fatalf("exit=%d cleanup=%q", snap.ExitCode, snap.CleanupProblem)
	}
	texts := []string{}
	for _, line := range snap.Lines {
		texts = append(texts, line.Text)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"[CI/lint] 🚀  Start image=catthehacker/ubuntu:act-latest", "[CI/lint]   | ok", "plain text"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("output lacks %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "\x1b") {
		t.Fatal("ANSI escape kept")
	}
	if snap.Jobs[0].State != JobSucceeded || snap.Jobs[1].State != JobUnsupported {
		t.Fatalf("jobs = %+v", snap.Jobs)
	}

	calls := invocations(t, dir, "act")
	if len(calls) != 1 {
		t.Fatalf("act ran %d times", len(calls))
	}
	call := calls[0]
	for _, want := range []string{
		"--directory=" + spec.RepositoryPath, "--json", "--rm", "--pull=false", "--network=bridge",
		"--no-cache-server", "--use-new-action-cache", "--container-daemon-socket=-",
		"--container-options=--label=com.runnir.execution=exec_test --cpus=2 --memory=1073741824",
		"--platform=ubuntu-latest=catthehacker/ubuntu:act-latest",
	} {
		if indexOf(call.Args, want) < 0 {
			t.Fatalf("act args lack %q: %v", want, call.Args)
		}
	}
	if n := len(call.Args); n < 2 || call.Args[n-2] != "--" || call.Args[n-1] != "push" {
		t.Fatalf("the event does not follow --: %v", call.Args)
	}
	for _, arg := range call.Args {
		if strings.HasPrefix(arg, "--job") {
			t.Fatalf("a lane runs its copy, not a chosen job: %v", call.Args)
		}
	}
	// act runs the lane's copy of the workflow with the scenario's event,
	// both in the lane's scratch directory.
	for flag, file := range map[string]string{"--workflows=": filepath.Join("workflows", "ci.yml"), "--eventpath=": "event.json"} {
		at := slices.IndexFunc(call.Args, func(arg string) bool { return strings.HasPrefix(arg, flag) })
		if at < 0 || !strings.HasSuffix(call.Args[at], string(filepath.Separator)+filepath.Base(call.Dir)+string(filepath.Separator)+file) {
			t.Fatalf("%s is not the lane's %s: %v", flag, file, call.Args)
		}
	}
	for _, flag := range []string{"--env-file=", "--secret-file=", "--var-file=", "--input-file="} {
		value := ""
		for _, arg := range call.Args {
			if v, ok := strings.CutPrefix(arg, flag); ok {
				value = v
			}
		}
		// The scratch directory is gone by now, so compare names.
		if value == "" || filepath.Base(filepath.Dir(value)) != filepath.Base(call.Dir) {
			t.Fatalf("%s points at %v", flag, call.Args)
		}
	}
	env := strings.Join(call.Env, "\n")
	if strings.Contains(env, "ghp_should_not_leak") || strings.Contains(env, "HOME="+spec.UserHome) {
		t.Fatalf("act environment leaks: %s", env)
	}
	for _, want := range []string{"DOCKER_HOST=unix:///tmp/engine.sock", "ACT_DISABLE_VERSION_CHECK=1", "XDG_CACHE_HOME=" + spec.CacheDir} {
		if !strings.Contains(env, want) {
			t.Fatalf("act environment lacks %q: %s", want, env)
		}
	}
	if sameDir(call.Dir, spec.RepositoryPath) {
		t.Fatal("act ran in the repository, where it would read .actrc")
	}
	if _, err := os.Stat(call.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("scratch directory kept: %v", err)
	}

	docker := invocations(t, dir, "docker")
	if len(docker) != 1 || strings.Join(docker[0].Args, " ") != "ps --all --quiet --filter label=com.runnir.execution=exec_test" {
		t.Fatalf("docker calls = %+v", docker)
	}
}

func TestFailedRunReportsTheExitCode(t *testing.T) {
	actPath, dockerPath, _ := fakeTools(t, map[string]any{"lines": []string{startLine, failLine}, "exit": 1})
	runner, outputs, job := startRun(t, testSpec(t, actPath, dockerPath))
	err := runner.Run(context.Background(), job)
	if err == nil || err.Error() != "act exited with code 1" {
		t.Fatalf("Run = %v", err)
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	if snap.ExitCode != 1 || snap.Jobs[0].State != JobFailed {
		t.Fatalf("exit=%d jobs=%+v", snap.ExitCode, snap.Jobs)
	}
}

func waitForLine(t *testing.T, outputs *Outputs, id string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if snap, _ := outputs.Since(id, 0); len(snap.Lines) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("act wrote nothing")
}

func TestCancelStopsActAndRemovesContainers(t *testing.T) {
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"lines": []string{startLine}, "waitForSignal": true})
	if err := os.WriteFile(filepath.Join(dir, "containers"), []byte("abc123\ndef456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner, outputs, job := startRun(t, testSpec(t, actPath, dockerPath))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx, job) }()
	waitForLine(t, outputs, job.ExecutionID)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	docker := invocations(t, dir, "docker")
	if len(docker) != 2 || strings.Join(docker[1].Args, " ") != "rm --force --volumes abc123 def456" {
		t.Fatalf("docker calls = %+v", docker)
	}
	if snap, _ := outputs.Since(job.ExecutionID, 0); snap.CleanupProblem != "" {
		t.Fatalf("cleanup problem %q", snap.CleanupProblem)
	}
}

func TestActThatIgnoresTheInterruptIsKilled(t *testing.T) {
	actPath, dockerPath, _ := fakeTools(t, map[string]any{"lines": []string{startLine}, "waitForSignal": true, "ignoreInterrupt": true})
	runner, outputs, job := startRun(t, testSpec(t, actPath, dockerPath))
	runner.grace = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx, job) }()
	waitForLine(t, outputs, job.ExecutionID)
	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return after the grace period")
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	if snap.ExitCode != -1 && runtime.GOOS != "windows" {
		t.Fatalf("exit code = %d, want -1 for a killed act", snap.ExitCode)
	}
	if runtime.GOOS != "windows" && !strings.Contains(snap.CleanupProblem, "force-stopped") {
		t.Fatalf("cleanup problem = %q", snap.CleanupProblem)
	}
}

func TestRunsStopAtTheirTimeLimit(t *testing.T) {
	actPath, dockerPath, _ := fakeTools(t, map[string]any{"lines": []string{startLine}, "waitForSignal": true})
	spec := testSpec(t, actPath, dockerPath)
	spec.Plan.Limits.Timeout = 300 * time.Millisecond
	runner, _, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); !errors.Is(err, ErrTimedOut) {
		t.Fatalf("Run = %v", err)
	}
}

func TestFailedCleanupIsReported(t *testing.T) {
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"lines": []string{startLine, doneLine}})
	_ = os.WriteFile(filepath.Join(dir, "containers"), []byte("abc123\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "rm-fails"), nil, 0o600)
	runner, outputs, job := startRun(t, testSpec(t, actPath, dockerPath))
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	if !strings.Contains(snap.CleanupProblem, "1 container of this run may still exist") {
		t.Fatalf("cleanup problem %q", snap.CleanupProblem)
	}
}

func TestJobWithoutAPlanIsRefused(t *testing.T) {
	runner := NewRunner(NewOutputs())
	if err := runner.Run(context.Background(), execution.Job{ExecutionID: "exec_x"}); !errors.Is(err, execution.ErrEngineUnavailable) {
		t.Fatalf("Run = %v", err)
	}
}

func indexOf(list []string, value string) int {
	for i, item := range list {
		if item == value {
			return i
		}
	}
	return -1
}

func sameDir(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func TestArgsNameTheEnterpriseInstance(t *testing.T) {
	spec := &Spec{RepositoryPath: "/repo"}
	ci := lane(".github/workflows/ci.yml", "push")
	for _, arg := range Args(spec, ci, "e1", "/scratch") {
		if strings.HasPrefix(arg, "--github-instance") {
			t.Fatalf("a github.com run has %q", arg)
		}
	}
	spec.GitHubInstance = "github.company.com"
	args := Args(spec, ci, "e1", "/scratch")
	at := slices.Index(args, "--github-instance=github.company.com")
	if at < 0 {
		t.Fatalf("args = %v", args)
	}
	if at > slices.Index(args, "--") {
		t.Fatal("the flag comes after --")
	}
}

func TestValuesReachActThroughPipesOnly(t *testing.T) {
	if !PassesValues {
		t.Skip("values are not passed on this platform")
	}
	secretLine := `{"level":"info","job":"CI/lint","jobID":"lint","raw_output":true,"msg":"token s3cr3t-value and second-line here\n"}`
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"copyValueFiles": true, "lines": []string{startLine, secretLine, doneLine}})
	spec := testSpec(t, actPath, dockerPath)
	spec.Secrets = map[string]string{"NPM_TOKEN": "s3cr3t-value", "CERT": "first-line\nsecond-line"}
	spec.Variables = map[string]string{"REGION": "eu-west-1"}
	runner, outputs, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "act.files"))
	if err != nil {
		t.Fatal(err)
	}
	var files map[string]string
	if err := json.Unmarshal(data, &files); err != nil {
		t.Fatal(err)
	}
	var secrets, variables map[string]string
	if err := json.Unmarshal([]byte(files["--secret-file="]), &secrets); err != nil {
		t.Fatalf("secret file %q: %v", files["--secret-file="], err)
	}
	if err := json.Unmarshal([]byte(files["--var-file="]), &variables); err != nil {
		t.Fatalf("var file %q: %v", files["--var-file="], err)
	}
	if secrets["NPM_TOKEN"] != "s3cr3t-value" || secrets["CERT"] != "first-line\nsecond-line" || secrets["GITHUB_TOKEN"] != "" || len(secrets) != 3 {
		t.Fatalf("secrets = %v", secrets)
	}
	if variables["REGION"] != "eu-west-1" || len(variables) != 1 {
		t.Fatalf("variables = %v", variables)
	}

	call := invocations(t, dir, "act")[0]
	recorded := strings.Join(append(call.Args, call.Env...), "\n")
	for _, value := range []string{"s3cr3t-value", "first-line", "eu-west-1"} {
		if strings.Contains(recorded, value) {
			t.Fatalf("%q in act's arguments or environment", value)
		}
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	for _, line := range snap.Lines {
		if strings.Contains(line.Text, "s3cr3t-value") || strings.Contains(line.Text, "second-line") {
			t.Fatalf("secret kept in output: %q", line.Text)
		}
	}
	if spec.Secrets != nil || spec.Variables != nil {
		t.Fatal("values kept after the run")
	}
}

func TestRunWithoutValuesStillPassesGitHubToken(t *testing.T) {
	if !PassesValues {
		t.Skip("values are not passed on this platform")
	}
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"copyValueFiles": true})
	spec := testSpec(t, actPath, dockerPath)
	runner, _, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "act.files"))
	var files map[string]string
	_ = json.Unmarshal(data, &files)
	if files["--secret-file="] != `{"GITHUB_TOKEN":""}` || files["--var-file="] != `{}` {
		t.Fatalf("files = %v", files)
	}
}

func TestLanesRunOneAfterAnotherAndAChainNeedsItsSource(t *testing.T) {
	if !PassesValues {
		t.Skip("act's files are recorded on macOS and Linux")
	}
	// ci.yml succeeds, core.yml fails, so notify.yml after it does not run
	// while docs.yml, independent, still does.
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"copyValueFiles": true, "exits": []int{0, 1, 0}})
	spec := testSpec(t, actPath, dockerPath)
	notify := lane(".github/workflows/notify.yml", "workflow_run", JobPlan{ID: "tell", Support: Supported})
	notify.Kind, notify.After = Chained, ".github/workflows/core.yml"
	skipped := lane(".github/workflows/release.yml", "push", JobPlan{ID: "publish", Support: Supported})
	skipped.Jobs[0].Selected = false
	spec.Plan.Lanes = append(spec.Plan.Lanes,
		lane(".github/workflows/core.yml", "pull_request", JobPlan{ID: "lint", Support: Supported}),
		notify, skipped,
		lane(".github/workflows/docs.yml", "push", JobPlan{ID: "build", Support: Supported}))
	runner, outputs, job := startRun(t, spec)
	err := runner.Run(context.Background(), job)
	if err == nil || err.Error() != "1 of 4 workflows failed" {
		t.Fatalf("Run = %v", err)
	}
	calls := invocations(t, dir, "act")
	if len(calls) != 3 {
		t.Fatalf("act ran %d times", len(calls))
	}
	for i, want := range []string{"push", "pull_request", "push"} {
		if args := calls[i].Args; args[len(args)-1] != want {
			t.Fatalf("run %d event = %v", i, args)
		}
	}
	data, _ := os.ReadFile(filepath.Join(dir, "act.files"))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var core map[string]string
	if len(lines) != 3 || json.Unmarshal([]byte(lines[1]), &core) != nil {
		t.Fatalf("files = %s", data)
	}
	if core["--eventpath="] != `{"event":"pull_request"}` || !strings.Contains(core["--workflows="], "lint:") {
		t.Fatalf("core.yml got %v", core)
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	byWorkflow := map[string]JobStatus{}
	for _, status := range snap.Jobs {
		byWorkflow[status.Workflow+"/"+status.ID] = status
	}
	if len(snap.Jobs) != 5 || byWorkflow[".github/workflows/notify.yml/tell"].State != JobNotRun ||
		byWorkflow[".github/workflows/notify.yml/tell"].Reason != "Not run: core did not succeed" {
		t.Fatalf("jobs = %+v", snap.Jobs)
	}
	if _, ok := byWorkflow[".github/workflows/release.yml/publish"]; ok {
		t.Fatal("a lane without ticks has jobs")
	}
}

func TestMacJobsRunInTheSandboxWithTheShims(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the macOS sandbox is a Mac's")
	}
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"copyValueFiles": true})
	saved := SandboxExec
	SandboxExec = filepath.Join(dir, "sandbox-exec")
	defer func() { SandboxExec = saved }()
	spec := testSpec(t, actPath, dockerPath)
	spec.HostNode = "/opt/homebrew/bin/node"
	mac := lane(".github/workflows/app.yml", "push", JobPlan{ID: "build", Support: Host, RunsOn: []string{"macos-26"}})
	mac.HostLabels = []string{"macos-26"}
	spec.Plan.Lanes = []Lane{spec.Plan.Lanes[0], mac}
	runner, _, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	sandboxed := invocations(t, dir, "sandbox-exec")
	calls := invocations(t, dir, "act")
	if len(calls) != 2 || len(sandboxed) != 1 {
		t.Fatalf("act ran %d times, %d in the sandbox", len(calls), len(sandboxed))
	}
	// The Linux lane runs act as before; the Mac lane runs it in the sandbox.
	if slices.Contains(calls[0].Args, "--platform=macos-26=-self-hosted") || !slices.Contains(calls[1].Args, "--platform=macos-26=-self-hosted") {
		t.Fatalf("platforms = %v / %v", calls[0].Args, calls[1].Args)
	}
	if args := sandboxed[0].Args; args[0] != "-f" || filepath.Base(args[1]) != "sandbox.sb" || args[2] != actPath {
		t.Fatalf("sandbox-exec args = %v", args)
	}
	env := strings.Join(calls[1].Env, "\n")
	for _, want := range []string{"CFFIXED_USER_HOME=", "PATH=" + filepath.Join(filepath.Dir(sandboxed[0].Args[1]), "bin") + ":/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:",
		"XDG_CACHE_HOME=" + filepath.Join(spec.CacheDir, "sandboxed") + string(filepath.Separator)} {
		if !strings.Contains(env, want) {
			t.Fatalf("act's environment lacks %q: %s", want, env)
		}
	}
	// act in the sandbox runs no container, and its jobs learn of no engine.
	if strings.Contains(env, "DOCKER_HOST=") || !strings.Contains(strings.Join(calls[0].Env, "\n"), "DOCKER_HOST=unix:///tmp/engine.sock") {
		t.Fatalf("DOCKER_HOST: sandboxed %v / container lane %v", calls[1].Env, calls[0].Env)
	}
	profile, _ := os.ReadFile(filepath.Join(dir, "sandbox.profile"))
	for _, want := range []string{"(deny file-write*)", "(deny file-read* (subpath ", "com.apple.securityd.xpc", realPath(spec.RepositoryPath), realPath(filepath.Dir(actPath))} {
		if !strings.Contains(string(profile), want) {
			t.Fatalf("profile lacks %q:\n%s", want, profile)
		}
	}
}

func TestTheSandboxProfileClosesTheHomeButForWhatTheRunNeeds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS jobs run on a Mac")
	}
	profile := sandboxProfile(sandboxRoots{Home: "/Users/me", Readable: []string{"/Users/me/code/app", `/Users/me/odd "name"`},
		Writable: []string{"/private/var/folders/x/T/runnir-act-1/0"}, Sockets: []string{"/private/var/folders/x/T/podman/podman.sock"}})
	for _, want := range []string{
		"(deny file-write*)\n(allow file-write*\n  (subpath \"/private/var/folders/x/T/runnir-act-1/0\")",
		"(deny file-read* (subpath \"/Users/me\"))",
		"(subpath \"/Users/me/code/app\")",
		`(subpath "/Users/me/odd \"name\"")`,
		"(literal \"/Users/me/code\")", "(literal \"/Users/me\")",
		"(global-name \"com.apple.SecurityServer\")", "(global-name \"com.apple.pasteboard.1\")",
		"(deny lsopen)\n(deny appleevent-send)\n(deny job-creation)\n",
		"(deny network-outbound\n  (remote unix-socket (subpath \"/Users/me\"))\n",
		`(remote unix-socket (regex #"^/private/(var/run|tmp)/com\.apple\.launchd\.[^/]+/"))`,
		"(remote unix-socket (path-literal \"/private/var/folders/x/T/podman/podman.sock\")))",
	} {
		if !strings.Contains(profile, want) {
			t.Fatalf("profile lacks %q:\n%s", want, profile)
		}
	}
}

func TestMacJobsAskedToRunWithoutTheSandboxRunAsActAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS jobs run on a Mac")
	}
	actPath, dockerPath, dir := fakeTools(t, map[string]any{})
	saved := SandboxExec
	SandboxExec = filepath.Join(dir, "sandbox-exec")
	defer func() { SandboxExec = saved }()
	spec := testSpec(t, actPath, dockerPath)
	mac := lane(".github/workflows/app.yml", "push", JobPlan{ID: "build", Support: Host, RunsOn: []string{"macos-26"}})
	mac.HostLabels = []string{"macos-26"}
	spec.Plan.Lanes = []Lane{mac}
	spec.Plan.HostUnsandboxed = true
	runner, _, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	calls := invocations(t, dir, "act")
	if len(invocations(t, dir, "sandbox-exec")) != 0 || len(calls) != 1 || !slices.Contains(calls[0].Args, "--platform=macos-26=-self-hosted") {
		t.Fatalf("act calls = %+v", calls)
	}
	path := ""
	for _, entry := range calls[0].Env {
		if v, ok := strings.CutPrefix(entry, "PATH="); ok {
			path = v
		}
	}
	shims := strings.SplitN(path, ":", 2)[0]
	if filepath.Base(shims) != "bin" || !strings.Contains(path, "/opt/homebrew/bin") {
		t.Fatalf("PATH = %s", path)
	}
}

// act runs a step on this Mac from a script in its cache folder and splits
// the script's path at spaces, so a lane with Mac jobs keeps act's cache off
// a path with one ("Runnir Local") and on the run's own folder. A lane in
// the macOS sandbox gets its workspace's own cache: what a job there writes
// into the tool cache reaches no run outside the sandbox and no other
// workspace.
func TestLaneCachesKeepTheSandboxApart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS jobs run on a Mac")
	}
	scratch := "/tmp/runnir-act-1"
	spec := &Spec{CacheDir: "/Users/me/Library/Caches/Runnir Local/act", RepositoryPath: "/Users/me/code/app", DockerHost: "unix:///tmp/engine.sock"}
	if got := laneCache(spec, scratch, true, true); got != "/tmp/runnir-act-1/cache" {
		t.Fatalf("a host lane's act cache has a space: %s", got)
	}
	if got := laneCache(spec, scratch, false, false); got != spec.CacheDir {
		t.Fatalf("a container lane lost the shared cache: %s", got)
	}
	spec.CacheDir = "/Users/me/Library/Caches/Runnir/act"
	shared, sandboxed := laneCache(spec, scratch, true, false), laneCache(spec, scratch, true, true)
	other := laneCache(&Spec{CacheDir: spec.CacheDir, RepositoryPath: "/Users/me/code/other"}, scratch, true, true)
	if shared != spec.CacheDir || !strings.HasPrefix(sandboxed, spec.CacheDir+"/sandboxed/") || other == sandboxed || laneCache(spec, scratch, true, true) != sandboxed {
		t.Fatalf("shared %s, sandboxed %s, another workspace's %s", shared, sandboxed, other)
	}
	env := strings.Join(hostEnv(actEnv(spec, scratch, sandboxed), scratch, "", true), "\n")
	if !strings.Contains(env, "XDG_CACHE_HOME="+sandboxed+"\n") || strings.Contains(env, "DOCKER_HOST") {
		t.Fatalf("sandboxed env = %s", env)
	}
	if env := strings.Join(hostEnv(actEnv(spec, scratch, shared), scratch, "", false), "\n"); !strings.Contains(env, "DOCKER_HOST=unix:///tmp/engine.sock") {
		t.Fatalf("a lane without the sandbox lost its engine: %s", env)
	}
}

// The folders the sandbox opens never include the home folder or one that
// holds it: not through a separate git folder, a worktree's, nor Node.js in
// ~/bin.
func TestTheSandboxNeverOpensTheHomeFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS jobs run on a Mac")
	}
	home := realPath(t.TempDir())
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	// A repository made with --separate-git-dir, and Node.js in ~/bin.
	repo := filepath.Join(home, "code", "app")
	write(filepath.Join(repo, ".git"), "gitdir: ../../gits/app.git\n", 0o644)
	write(filepath.Join(home, "gits", "app.git", "HEAD"), "ref: refs/heads/main\n", 0o644)
	write(filepath.Join(home, "bin", "node"), "#!/bin/sh\n", 0o755)
	// A linked worktree of another repository.
	worktree := filepath.Join(home, "code", "wt")
	common := filepath.Join(home, "code", "main", ".git")
	write(filepath.Join(worktree, ".git"), "gitdir: "+filepath.Join(common, "worktrees", "wt")+"\n", 0o644)
	write(filepath.Join(common, "worktrees", "wt", "commondir"), "../..\n", 0o644)
	write(filepath.Join(common, "worktrees", "wt", "gitdir"), filepath.Join(worktree, ".git")+"\n", 0o644)
	// nvm's Node.js: its whole folder opens, for npm.
	nvm := filepath.Join(home, ".nvm", "versions", "node", "v24.1.0")
	write(filepath.Join(nvm, "bin", "node"), "#!/bin/sh\n", 0o755)
	write(filepath.Join(nvm, "lib", "node_modules", "npm", "package.json"), "{}", 0o644)
	write(filepath.Join(nvm, "LICENSE"), "", 0o644)

	profileOf := func(repository, node string, allowExternal ...bool) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "lane")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		spec := &Spec{UserHome: home, RepositoryPath: repository, ActPath: "/opt/act/act", HostNode: node, DockerHost: "unix://" + filepath.Join(home, ".orbstack", "run", "docker.sock"),
			AllowExternalGitDir: len(allowExternal) > 0 && allowExternal[0]}
		path, err := prepareHost(spec, dir, filepath.Join(home, "Library", "Caches", "Runnir", "act", "sandboxed", "x"), true)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		return string(data)
	}
	readable := func(profile string) []string {
		allow := profile[strings.Index(profile, "(allow file-read*\n"):]
		allow = allow[:strings.Index(allow, "\n(")]
		var out []string
		for _, match := range regexp.MustCompile(`\(subpath "([^"]*)"\)`).FindAllStringSubmatch(allow, -1) {
			out = append(out, match[1])
		}
		return out
	}
	// A separate git folder is closed until the user allows it.
	if got := readable(profileOf(repo, "")); slices.Contains(got, filepath.Join(home, "gits", "app.git")) || slices.Contains(got, filepath.Join(home, "gits")) {
		t.Fatalf("a separate git folder opened without the user's permission: %v", got)
	}
	profile := profileOf(repo, filepath.Join(home, "bin", "node"), true)
	got := readable(profile)
	for _, path := range got {
		if opensHome(path, home) {
			t.Fatalf("the profile opens %s:\n%s", path, profile)
		}
	}
	for _, want := range []string{repo, filepath.Join(home, "gits", "app.git"), filepath.Join(home, "bin", "node")} {
		if !slices.Contains(got, want) {
			t.Fatalf("readable %v lacks %s", got, want)
		}
	}
	if slices.Contains(got, filepath.Join(home, "bin")) {
		t.Fatalf("node in ~/bin opens the whole folder: %v", got)
	}
	got = readable(profileOf(worktree, filepath.Join(nvm, "bin", "node")))
	for _, want := range []string{worktree, filepath.Join(common, "worktrees", "wt"), common, nvm} {
		if !slices.Contains(got, want) {
			t.Fatalf("readable %v lacks %s", got, want)
		}
	}
	// A commondir that names another folder opens nothing more.
	write(filepath.Join(common, "worktrees", "wt", "commondir"), "../../../..\n", 0o644)
	if got := readable(profileOf(worktree, "")); slices.Contains(got, common) || !slices.Contains(got, filepath.Join(common, "worktrees", "wt")) {
		t.Fatalf("readable = %v", got)
	}
	// A .git file that names a folder that is not this worktree's own opens
	// nothing, allowed or not: one that holds no back-reference, and the
	// folder of another worktree (whose gitdir names another .git file).
	stranger := filepath.Join(home, "code", "stranger")
	write(filepath.Join(stranger, ".git"), "gitdir: "+filepath.Join(common, "worktrees", "wt")+"\n", 0o644)
	if got := readable(profileOf(stranger, "")); slices.Contains(got, filepath.Join(common, "worktrees", "wt")) || slices.Contains(got, common) {
		t.Fatalf("a worktree opened another worktree's git folder: %v", got)
	}
	outside := filepath.Join(home, "code", "outside")
	write(filepath.Join(outside, ".git"), "gitdir: "+filepath.Join(home, "Documents")+"\n", 0o644)
	write(filepath.Join(home, "Documents", "note.txt"), "x", 0o644)
	if got := readable(profileOf(outside, "")); slices.Contains(got, filepath.Join(home, "Documents")) {
		t.Fatalf("an unrelated folder opened without the user's permission: %v", got)
	}
	// The home folder itself is no repository to run in the sandbox.
	if _, err := prepareHost(&Spec{UserHome: home, RepositoryPath: home, ActPath: "/opt/act/act"}, t.TempDir(), t.TempDir(), true); err == nil {
		t.Fatal("a repository that is the home folder ran in the sandbox")
	}
}

// In the macOS sandbox, jobs on this Mac run in acts of their own, without
// the container engine; a job that needs one on the other side runs in a
// later act, with its copy no longer naming what ran before.
func TestSandboxedLaneRunsMacJobsInActsOfTheirOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS jobs run on a Mac")
	}
	result := func(id, outcome string) string {
		return `{"level":"info","job":"CI/` + id + `","jobID":"` + id + `","jobResult":"` + outcome + `","msg":"done"}`
	}
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"copyValueFiles": true, "runLines": [][]string{
		{result("lint", "success")}, {result("solo", "success")}, {result("build", "success")}, {result("publish", "success")}}})
	saved := SandboxExec
	SandboxExec = filepath.Join(dir, "sandbox-exec")
	defer func() { SandboxExec = saved }()
	spec := testSpec(t, actPath, dockerPath)
	ci := lane(".github/workflows/ci.yml", "push",
		JobPlan{ID: "lint", Support: Supported},
		JobPlan{ID: "build", Support: Host, RunsOn: []string{"macos-26"}, Needs: []string{"lint"}},
		JobPlan{ID: "publish", Support: Supported, Needs: []string{"build"}},
		JobPlan{ID: "solo", Support: Host, RunsOn: []string{"macos-26"}})
	ci.Copy = []byte("on: push\njobs:\n  lint: {runs-on: ubuntu-latest, steps: [{run: a}]}\n" +
		"  build: {needs: lint, runs-on: macos-26, steps: [{run: b}]}\n" +
		"  publish: {needs: [build], runs-on: ubuntu-latest, steps: [{run: c}]}\n" +
		"  solo: {runs-on: macos-26, steps: [{run: d}]}\n")
	ci.HostLabels = []string{"macos-26"}
	spec.Plan.Lanes = []Lane{ci}
	runner, outputs, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	calls := invocations(t, dir, "act")
	if len(calls) != 4 || len(invocations(t, dir, "sandbox-exec")) != 2 {
		t.Fatalf("act ran %d times, %d in the sandbox", len(calls), len(invocations(t, dir, "sandbox-exec")))
	}
	data, _ := os.ReadFile(filepath.Join(dir, "act.files"))
	copies := strings.Split(strings.TrimSpace(string(data)), "\n")
	for i, want := range []struct {
		job     string
		onMac   bool
		without []string
	}{{"lint", false, []string{"build", "solo"}}, {"solo", true, []string{"lint", "build"}}, {"build", true, []string{"lint", "publish", "needs"}}, {"publish", false, []string{"lint", "build", "needs"}}} {
		var files map[string]string
		if err := json.Unmarshal([]byte(copies[i]), &files); err != nil {
			t.Fatal(err)
		}
		copied := files["--workflows="]
		env := strings.Join(calls[i].Env, "\n")
		if !strings.Contains(copied, want.job+":") || slices.Contains(calls[i].Args, "--platform=macos-26=-self-hosted") != want.onMac ||
			strings.Contains(env, "DOCKER_HOST=") == want.onMac {
			t.Fatalf("act %d: args %v\n%s", i, calls[i].Args, copied)
		}
		for _, other := range want.without {
			if strings.Contains(copied, other) {
				t.Fatalf("act %d's copy has %s:\n%s", i, other, copied)
			}
		}
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	for _, status := range snap.Jobs {
		if status.State != JobSucceeded {
			t.Fatalf("jobs = %+v", snap.Jobs)
		}
	}
}

// A job whose needs in an earlier act failed does not run, nor do the jobs
// that need it; the other acts still run.
func TestLaterActsRunOnlyWhatTheirNeedsLetThrough(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS jobs run on a Mac")
	}
	actPath, dockerPath, dir := fakeTools(t, map[string]any{"exits": []int{1, 0}, "runLines": [][]string{
		{`{"level":"info","job":"CI/lint","jobID":"lint","jobResult":"failure","msg":"done"}`},
		{`{"level":"info","job":"CI/solo","jobID":"solo","jobResult":"success","msg":"done"}`}}})
	saved := SandboxExec
	SandboxExec = filepath.Join(dir, "sandbox-exec")
	defer func() { SandboxExec = saved }()
	spec := testSpec(t, actPath, dockerPath)
	ci := lane(".github/workflows/ci.yml", "push",
		JobPlan{ID: "lint", Support: Supported},
		JobPlan{ID: "build", Support: Host, RunsOn: []string{"macos-26"}, Needs: []string{"lint"}},
		JobPlan{ID: "publish", Support: Supported, Needs: []string{"build"}},
		JobPlan{ID: "solo", Support: Host, RunsOn: []string{"macos-26"}})
	ci.HostLabels = []string{"macos-26"}
	spec.Plan.Lanes = []Lane{ci}
	runner, outputs, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err == nil || err.Error() != "act exited with code 1" {
		t.Fatalf("Run = %v", err)
	}
	if calls := invocations(t, dir, "act"); len(calls) != 2 {
		t.Fatalf("act ran %d times", len(calls))
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	states := map[string]JobStatus{}
	for _, status := range snap.Jobs {
		states[status.ID] = status
	}
	if states["lint"].State != JobFailed || states["solo"].State != JobSucceeded ||
		states["build"].State != JobNotRun || states["build"].Reason != "Not run: lint did not succeed" ||
		states["publish"].State != JobNotRun || states["publish"].Reason != "Not run: build did not run" {
		t.Fatalf("jobs = %+v", snap.Jobs)
	}
}

// A job on this Mac in the real sandbox writes in its own temporary space and
// in the user's cache folder, but not in a neighbouring temporary folder, in
// /tmp or in the folder that holds the temporary folders of other runs.
func TestTheSandboxWritesOnlyInTheRunsOwnTemporarySpace(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the macOS sandbox is a Mac's")
	}
	probe := filepath.Join(realPath(t.TempDir()), "probe.sb")
	if err := os.WriteFile(probe, []byte("(version 1)\n(allow default)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(SandboxExec, "-f", probe, "/usr/bin/true").Run(); err != nil {
		t.Skipf("sandbox-exec does not run here: %v", err)
	}
	root, err := os.MkdirTemp("", "runnir-act-")
	if err != nil {
		t.Fatal(err)
	}
	root = realPath(root)
	defer os.RemoveAll(root)
	neighbour, err := os.MkdirTemp("", "runnir-neighbour-")
	if err != nil {
		t.Fatal(err)
	}
	neighbour = realPath(neighbour)
	defer os.RemoveAll(neighbour)
	dir := filepath.Join(root, "0")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	repo := realPath(t.TempDir())
	cache := filepath.Join(root, "cache")
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	spec := &Spec{UserHome: realPath(t.TempDir()), RepositoryPath: repo, ActPath: "/bin/sh"}
	profile, err := prepareHost(spec, dir, cache, true)
	if err != nil {
		t.Fatal(err)
	}
	userCache := darwinUserCacheDir()
	cacheFile := filepath.Join(userCache, fmt.Sprintf("runnir-test-%d", os.Getpid()))
	defer os.Remove(cacheFile)
	script := `
touch "$TMPDIR/own" 2>/dev/null && echo own=open || echo own=closed
touch "$OWN_CACHE" 2>/dev/null && echo cache=open || echo cache=closed
touch "$NEIGHBOUR/x" 2>/dev/null && echo neighbour=open || echo neighbour=closed
touch /private/tmp/runnir-probe-$$ 2>/dev/null && { echo tmp=open; rm -f /private/tmp/runnir-probe-$$; } || echo tmp=closed
touch "$ROOT/x" 2>/dev/null && echo root=open || echo root=closed
`
	cmd := exec.Command(SandboxExec, "-f", profile, "/bin/sh", "-c", script)
	cmd.Env = append(os.Environ(), "TMPDIR="+dir, "OWN_CACHE="+cacheFile, "NEIGHBOUR="+neighbour, "ROOT="+root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the sandboxed shell failed: %v\n%s", err, out)
	}
	want := []string{"own=open", "neighbour=closed", "tmp=closed", "root=closed"}
	if userCache != "" {
		want = append(want, "cache=open")
	}
	for _, line := range want {
		if !strings.Contains(string(out), line+"\n") {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
	if _, err := os.Stat(filepath.Join(neighbour, "x")); err == nil {
		t.Error("the job wrote in a neighbouring temporary folder")
	}
}

// A line longer than the limit is passed over; the lines after it, however
// short, are still read.
func TestReadLinesGoOnAfterAnOverlongLine(t *testing.T) {
	const limit = 1 << 20
	input := "first\n" + strings.Repeat("x", limit+500) + "\nsecond\r\n" + strings.Repeat("y", limit) + "\n" +
		strings.Repeat("z", 3*64*1024) + "\nlast diagnostic"
	type got struct {
		length  int
		head    string
		skipped int
	}
	var lines []got
	readLines(strings.NewReader(input), limit, func(line string, skipped int) {
		lines = append(lines, got{len(line), line[:min(len(line), 6)], skipped})
	})
	want := []got{{5, "first", 0}, {0, "", limit + 500}, {6, "second", 0}, {limit, "yyyyyy", 0}, {3 * 64 * 1024, "zzzzzz", 0}, {15, "last d", 0}}
	if len(lines) != len(want) {
		t.Fatalf("lines = %v", lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %v, want %v", i, lines[i], want[i])
		}
	}
}

func TestReadLinesKeepsTheFinalLineAfterALongOne(t *testing.T) {
	var lines []string
	var skipped []int
	readLines(strings.NewReader(strings.Repeat("x", 3000)+"\nfinal diagnostic"), 1000, func(line string, n int) {
		lines, skipped = append(lines, line), append(skipped, n)
	})
	if len(lines) != 2 || lines[1] != "final diagnostic" || skipped[0] != 3000 || lines[0] != "" {
		t.Fatalf("lines %q, skipped %v", lines, skipped)
	}
	// A long line that ends the stream without a line ending.
	lines, skipped = nil, nil
	readLines(strings.NewReader("a\n"+strings.Repeat("x", 2500)), 1000, func(line string, n int) {
		lines, skipped = append(lines, line), append(skipped, n)
	})
	if len(lines) != 2 || lines[0] != "a" || skipped[1] != 2500 {
		t.Fatalf("lines %q, skipped %v", lines, skipped)
	}
}

// A line over the 1 MiB limit is left out with a note; what act writes after
// it, on either stream, still reaches the run's output, the final diagnostic
// included.
func TestARunKeepsReadingAfterAnOverlongLine(t *testing.T) {
	long := strings.Repeat("x", maxScanLine+100)
	actPath, dockerPath, _ := fakeTools(t, map[string]any{
		"lines":  []string{startLine, long, outputLine, doneLine},
		"stderr": []string{"warning before", long, "Error: final diagnostic after the long line"},
	})
	spec := testSpec(t, actPath, dockerPath)
	runner, outputs, job := startRun(t, spec)
	if err := runner.Run(context.Background(), job); err != nil {
		t.Fatalf("Run = %v", err)
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	var texts []string
	for _, line := range snap.Lines {
		texts = append(texts, line.Text)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"[CI/lint]   | ok", "warning before", "Error: final diagnostic after the long line", "was left out"} {
		if !strings.Contains(joined, want) {
			t.Errorf("output lacks %q:\n%.2000s", want, joined)
		}
	}
	if strings.Contains(joined, "xxxxxxxxxx") {
		t.Error("the overlong line was kept")
	}
	if snap.Jobs[0].State != JobSucceeded {
		t.Errorf("jobs = %+v", snap.Jobs)
	}
}
