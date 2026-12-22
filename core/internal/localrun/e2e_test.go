//go:build e2e

// End-to-end runs with a real ions and container engine. Run with
//
//	RUNNIR_E2E_IONS=/path/to/ions go test -tags e2e ./internal/localrun/
//
// It pulls alpine:3.20 (a few megabytes) if the engine does not have it.
package localrun

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"runnir/core/internal/events"
	"runnir/core/internal/execution"
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/tools"
)

const e2eWorkflow = `name: E2E
on: push
jobs:
  hello:
    runs-on: ubuntu-latest
    container: alpine:3.20
    steps:
      - uses: actions/checkout@v4
      - name: Report
        shell: sh
        run: |
          echo "arch=$(uname -m)"
          if [ -S /var/run/docker.sock ]; then echo "docker-socket=mounted"; else echo "docker-socket=absent"; fi
          echo "secret=[${{ secrets.NPM_TOKEN }}]"
          echo "token=[${{ secrets.GITHUB_TOKEN }}]"
          echo "secret-sha=$(printf %s '${{ secrets.NPM_TOKEN }}' | sha256sum | cut -c1-16)"
          echo "region=[${{ vars.REGION }}]"
          ls -a
  wait:
    needs: hello
    runs-on: ubuntu-latest
    container:
      image: alpine:3.20
      volumes:
        - e2e-data:/data
    steps:
      - shell: sh
        run: echo waiting; sleep 300
`

func e2eSpec(t *testing.T, jobID string) (*Spec, *Outputs, execution.Job) {
	t.Helper()
	ions := os.Getenv("RUNNIR_E2E_IONS")
	if ions == "" {
		t.Skip("RUNNIR_E2E_IONS is not set")
	}
	home, _ := os.UserHomeDir()
	report := tools.NewDetector(home, ions, "").Check(context.Background(), true)
	if !report.Ready() {
		t.Fatalf("tools not ready: %+v", report)
	}
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	_ = os.MkdirAll(filepath.Join(repo, ".github", "workflows"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, ".github", "workflows", "e2e.yml"), []byte(e2eWorkflow), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("fixture\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("LEAK=from-dotenv\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, ".secrets"), []byte("NPM_TOKEN=from-secrets-file\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env\n.secrets\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "uncommitted.txt"), []byte("draft\n"), 0o644)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "README.md", ".gitignore", ".github"},
		{"-c", "user.name=Runnir", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", "fixture"},
	} {
		git := exec.Command("git", args...)
		git.Dir = repo
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	request := Request{Chosen: true, Lanes: []LaneInput{{WorkflowID: ".github/workflows/e2e.yml", Source: []byte(e2eWorkflow),
		Kind: Direct, Event: "push", Selected: []string{jobID}}}}
	plan, err := NewPlan(request, report, nil, Choose(nil, CeilingFor(report.Engine)))
	if err == nil {
		plan.Lanes[0].Payload, err = Payload(EventContext{Event: "push", Ref: "refs/heads/main", DefaultBranch: "main"})
	}
	if err != nil || !plan.Runnable() {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	spec := &Spec{IonsPath: report.Ions.Path, DockerPath: report.DockerCLI.Path, DockerHost: report.Engine.Endpoint,
		UserHome: home, RepositoryPath: repo, Plan: plan, CacheDir: filepath.Join(t.TempDir(), "cache")}
	outputs := NewOutputs()
	id, _ := execution.NewID()
	outputs.Create(id, "repo", plan, report.Ions.Version, report.Engine.Name)
	return spec, outputs, execution.Job{ExecutionID: id, RepositoryID: "repo", RepositoryPath: repo, Spec: spec}
}

func text(outputs *Outputs, id string) string {
	snap, _ := outputs.Since(id, 0)
	var lines []string
	for _, line := range snap.Lines {
		lines = append(lines, line.Text)
	}
	return strings.Join(lines, "\n")
}

func TestE2ERunReportsOutputWithoutLeaks(t *testing.T) {
	spec, outputs, job := e2eSpec(t, "hello")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	err := NewRunner(outputs).Run(ctx, job)
	out := text(outputs, job.ExecutionID)
	t.Logf("output:\n%s", out)
	if err != nil {
		t.Fatalf("Run = %v", err)
	}
	// The working tree is copied, uncommitted files included, without what
	// .gitignore excludes.
	for _, want := range []string{"docker-socket=absent", "secret=[]", "token=[]", "README.md", "uncommitted.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, leak := range []string{"from-dotenv", "from-secrets-file", "| .env"} {
		if strings.Contains(out, leak) {
			t.Errorf("output contains %q", leak)
		}
	}
	snap, _ := outputs.Since(job.ExecutionID, 0)
	if snap.ExitCode != 0 || snap.Jobs[0].State != JobSucceeded || snap.CleanupProblem != "" {
		t.Fatalf("exit=%d jobs=%+v cleanup=%q", snap.ExitCode, snap.Jobs, snap.CleanupProblem)
	}
	assertNoContainers(t, spec)
}

func TestE2EValuesReachTheJob(t *testing.T) {
	spec, outputs, job := e2eSpec(t, "hello")
	spec.Secrets = map[string]string{"NPM_TOKEN": "e2e-secret-value"}
	spec.Variables = map[string]string{"REGION": "eu-test-1"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	err := NewRunner(outputs).Run(ctx, job)
	out := text(outputs, job.ExecutionID)
	t.Logf("output:\n%s", out)
	if err != nil {
		t.Fatalf("Run = %v", err)
	}
	sum := sha256.Sum256([]byte("e2e-secret-value"))
	for _, want := range []string{"secret-sha=" + hex.EncodeToString(sum[:])[:16], "region=[eu-test-1]", "secret=[***]"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(out, "e2e-secret-value") {
		t.Error("the secret's value is in the output")
	}
	assertNoContainers(t, spec)
}

func TestE2ECancelStopsTheRunAndCleansUp(t *testing.T) {
	spec, outputs, job := e2eSpec(t, "wait")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- NewRunner(outputs).Run(ctx, job) }()
	deadline := time.Now().Add(3 * time.Minute)
	for !strings.Contains(text(outputs, job.ExecutionID), "waiting") {
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("the wait job never started:\n%s", text(outputs, job.ExecutionID))
		}
		time.Sleep(200 * time.Millisecond)
	}
	stoppedAt := time.Now()
	cancel()
	select {
	case err := <-done:
		t.Logf("Run = %v after %s", err, time.Since(stoppedAt))
	case <-time.After(time.Minute):
		t.Fatal("the run did not stop")
	}
	outputs.Observe(events.Event{ExecutionID: job.ExecutionID, ExecutionState: corev1.ExecutionState_EXECUTION_STATE_CANCELLED})
	snap, _ := outputs.Since(job.ExecutionID, 0)
	t.Logf("cleanup=%q jobs=%+v\n%s", snap.CleanupProblem, snap.Jobs, text(outputs, job.ExecutionID))
	assertNoContainers(t, spec)
}

// assertNoContainers fails when a run left containers behind, or the
// volumes ions made for the named volumes of its jobs.
func assertNoContainers(t *testing.T, spec *Spec) {
	t.Helper()
	for _, list := range [][]string{
		{"ps", "--all", "--format", "{{.Names}}", "--filter", "label=" + Label},
		{"volume", "ls", "--format", "{{.Name}}", "--filter", "label=" + Label},
	} {
		cmd := exec.Command(spec.DockerPath, list...)
		cmd.Env = []string{"HOME=" + spec.UserHome, "DOCKER_HOST=" + dockerHost(spec.DockerHost)}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker %s: %v", list[0], err)
		}
		if names := strings.TrimSpace(string(out)); names != "" {
			t.Fatalf("left behind (docker %s): %s", strings.Join(list[:2], " "), names)
		}
	}
}

// Jobs without a container section get the run's label and limits. The
// runner image is swapped for alpine so the test downloads megabytes, not
// the gigabyte runner image.
func TestE2EJobContainersCarryTheLabelAndLimits(t *testing.T) {
	saved := Platforms["ubuntu-latest"]
	Platforms["ubuntu-latest"] = "alpine:3.20"
	defer func() { Platforms["ubuntu-latest"] = saved }()

	spec, outputs, job := e2eSpec(t, "hello")
	spec.Plan.Limits = Limits{CPUs: 2, MemoryBytes: 512 << 20, Timeout: 5 * time.Minute}
	// ions runs the lane's copy of the workflow, here one plain job.
	spec.Plan.Lanes[0].Copy = []byte("name: E2E\non: push\njobs:\n  plain:\n    runs-on: ubuntu-latest\n    steps:\n      - shell: sh\n        run: echo waiting; sleep 300\n")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- NewRunner(outputs).Run(ctx, job) }()
	deadline := time.Now().Add(3 * time.Minute)
	for !strings.Contains(text(outputs, job.ExecutionID), "waiting") {
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("the job never started:\n%s", text(outputs, job.ExecutionID))
		}
		time.Sleep(200 * time.Millisecond)
	}
	inspect := exec.Command(spec.DockerPath, "ps", "--filter", "label="+Label+"="+job.ExecutionID, "--format", "{{.ID}}")
	inspect.Env = []string{"HOME=" + spec.UserHome, "DOCKER_HOST=" + dockerHost(spec.DockerHost)}
	ids, err := inspect.Output()
	if err != nil || strings.TrimSpace(string(ids)) == "" {
		cancel()
		t.Fatalf("no container carries the run's label: %v", err)
	}
	limits := exec.Command(spec.DockerPath, "inspect", "--format", "{{.HostConfig.NanoCpus}} {{.HostConfig.Memory}} {{.HostConfig.NetworkMode}}{{range .Mounts}} {{.Source}}:{{.Destination}}{{end}}", strings.Fields(string(ids))[0])
	limits.Env = inspect.Env
	out, err := limits.Output()
	cancel()
	<-done
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("container: %s", out)
	// ions gives each job a network of its own, as GitHub does.
	fields := strings.Fields(string(out))
	if len(fields) < 3 || fields[0] != "2000000000" || fields[1] != "536870912" || !strings.HasPrefix(fields[2], "ions_network_") {
		t.Fatalf("limits/network = %q", out)
	}
	// Only the run's own folders are mounted: never the engine's socket nor
	// the repository or the home folder.
	for _, mount := range fields[3:] {
		source, _, _ := strings.Cut(mount, ":")
		if strings.Contains(mount, "docker.sock") || source == spec.RepositoryPath || source == spec.UserHome {
			t.Errorf("mounted %s", mount)
		}
	}
	assertNoContainers(t, spec)
}

// A macOS job runs on this Mac in the macOS sandbox: the repository is
// there, the home folder and the Keychain are not, and sudo gives no root.
func TestE2EMacJobRunsInTheSandbox(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS jobs run on a Mac")
	}
	ions := os.Getenv("RUNNIR_E2E_IONS")
	if ions == "" {
		t.Skip("RUNNIR_E2E_IONS is not set")
	}
	defer func(saved string) { hostOS = saved }(hostOS)
	hostOS = "darwin"
	home, _ := os.UserHomeDir()
	workflow := strings.ReplaceAll(`name: Mac
on: push
jobs:
  mac:
    runs-on: macos-latest
    steps:
      - uses: actions/checkout@v4
      - name: Report
        run: |
          echo "readme=$(cat README.md)"
          if ls "HOME_DIR/.ssh" >/dev/null 2>&1; then echo "ssh=readable"; else echo "ssh=closed"; fi
          if touch "HOME_DIR/runnir-e2e-probe" 2>/dev/null; then echo "home-write=open"; rm -f "HOME_DIR/runnir-e2e-probe"; else echo "home-write=closed"; fi
          if security list-keychains >/dev/null 2>&1; then echo "keychain=open"; else echo "keychain=closed"; fi
          if curl -s -m 3 --unix-socket /var/run/docker.sock http://localhost/_ping >/dev/null 2>&1 || curl -s -m 3 --unix-socket "ENGINE_SOCKET" http://localhost/_ping >/dev/null 2>&1; then echo "engine=open"; else echo "engine=closed"; fi
          agent=closed
          for socket in /private/var/run/com.apple.launchd.*/Listeners /private/tmp/com.apple.launchd.*/Listeners; do
            [ -S "$socket" ] || continue
            code=0
            SSH_AUTH_SOCK=$socket ssh-add -l >/dev/null 2>&1 || code=$?
            if [ $code -le 1 ]; then agent=open; fi
          done
          echo "agent=$agent"
          if pbpaste >/dev/null 2>&1; then echo "pasteboard=open"; else echo "pasteboard=closed"; fi
          if open -g -j -a Calculator 2>/dev/null; then echo "launch=open"; else echo "launch=closed"; fi
          echo "swift=$(swift --version 2>&1 | head -1 | cut -c1-12)"
          sudo xcode-select -s /Applications/Xcode.app
          if sudo whoami >/dev/null 2>&1; then echo "root=yes"; else echo "root=no"; fi
      - name: After
        run: echo "developer=$DEVELOPER_DIR"
`, "HOME_DIR", home)
	report := tools.NewDetector(home, ions, "").Check(context.Background(), true)
	workflow = strings.ReplaceAll(workflow, "ENGINE_SOCKET", strings.TrimPrefix(report.Engine.Endpoint, "unix://"))
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	_ = os.MkdirAll(filepath.Join(repo, ".github", "workflows"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, ".github", "workflows", "mac.yml"), []byte(workflow), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("fixture"), 0o644)
	request := Request{Chosen: true, Lanes: []LaneInput{{WorkflowID: ".github/workflows/mac.yml", Source: []byte(workflow),
		Kind: Direct, Event: "push", Selected: []string{"mac"}}}}
	plan, err := NewPlan(request, report, nil, Choose(nil, CeilingFor(report.Engine)))
	if err != nil || len(plan.HostJobs) != 1 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	plan.Lanes[0].Payload, _ = Payload(EventContext{Event: "push", Ref: "refs/heads/main", DefaultBranch: "main"})
	spec := &Spec{IonsPath: ions, DockerPath: report.DockerCLI.Path, DockerHost: report.Engine.Endpoint, UserHome: home,
		RepositoryPath: repo, Plan: plan, CacheDir: filepath.Join(t.TempDir(), "Runnir Local", "cache"), HostNode: tools.FindNode(home, os.Getenv("PATH"))}
	outputs := NewOutputs()
	id, _ := execution.NewID()
	outputs.Create(id, "repo", plan, "e2e", "none")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	err = NewRunner(outputs).Run(ctx, execution.Job{ExecutionID: id, RepositoryID: "repo", RepositoryPath: repo, Spec: spec})
	out := text(outputs, id)
	t.Logf("output:\n%s", out)
	if err != nil {
		t.Fatalf("Run = %v", err)
	}
	for _, want := range []string{"readme=fixture", "ssh=closed", "home-write=closed", "keychain=closed", "engine=closed", "agent=closed",
		"pasteboard=closed", "launch=closed", "swift=", "root=no", "developer=/Applications/Xcode.app/Contents/Developer"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

// A workflow whose macOS job needs a container job and is needed by one
// runs in three parts: the macOS one gets no engine, and each starts once
// what it needs succeeded.
func TestE2EMacJobsRunApartFromContainerJobs(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS jobs run on a Mac")
	}
	ions := os.Getenv("RUNNIR_E2E_IONS")
	if ions == "" {
		t.Skip("RUNNIR_E2E_IONS is not set")
	}
	defer func(saved string) { hostOS = saved }(hostOS)
	hostOS = "darwin"
	home, _ := os.UserHomeDir()
	report := tools.NewDetector(home, ions, "").Check(context.Background(), true)
	if !report.Ready() {
		t.Fatalf("tools not ready: %+v", report)
	}
	workflow := strings.ReplaceAll(`name: Mixed
on: push
jobs:
  lint:
    runs-on: ubuntu-latest
    container: alpine:3.20
    steps:
      - shell: sh
        run: echo "lint-ran"
  mac:
    needs: lint
    runs-on: macos-latest
    steps:
      - run: |
          echo "mac-ran"
          if curl -s -m 3 --unix-socket "ENGINE_SOCKET" http://localhost/_ping >/dev/null 2>&1; then echo "engine=open"; else echo "engine=closed"; fi
  publish:
    needs: mac
    runs-on: ubuntu-latest
    container: alpine:3.20
    steps:
      - shell: sh
        run: echo "publish-ran"
`, "ENGINE_SOCKET", strings.TrimPrefix(report.Engine.Endpoint, "unix://"))
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	_ = os.MkdirAll(filepath.Join(repo, ".github", "workflows"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, ".github", "workflows", "mixed.yml"), []byte(workflow), 0o644)
	request := Request{Chosen: true, Lanes: []LaneInput{{WorkflowID: ".github/workflows/mixed.yml", Source: []byte(workflow),
		Kind: Direct, Event: "push", Selected: []string{"publish"}}}}
	plan, err := NewPlan(request, report, nil, Choose(nil, CeilingFor(report.Engine)))
	if err != nil || !plan.Runnable() || len(plan.HostJobs) != 1 || len(Parts(plan.Lanes[0])) != 3 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	plan.Lanes[0].Payload, _ = Payload(EventContext{Event: "push", Ref: "refs/heads/main", DefaultBranch: "main"})
	spec := &Spec{IonsPath: ions, DockerPath: report.DockerCLI.Path, DockerHost: report.Engine.Endpoint, UserHome: home,
		RepositoryPath: repo, Plan: plan, CacheDir: filepath.Join(t.TempDir(), "cache"), HostNode: tools.FindNode(home, os.Getenv("PATH"))}
	outputs := NewOutputs()
	id, _ := execution.NewID()
	outputs.Create(id, "repo", plan, "e2e", "none")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	err = NewRunner(outputs).Run(ctx, execution.Job{ExecutionID: id, RepositoryID: "repo", RepositoryPath: repo, Spec: spec})
	out := text(outputs, id)
	t.Logf("output:\n%s", out)
	if err != nil {
		t.Fatalf("Run = %v", err)
	}
	for _, want := range []string{"lint-ran", "mac-ran", "engine=closed", "publish-ran"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	snap, _ := outputs.Since(id, ^uint64(0))
	for _, job := range snap.Jobs {
		if job.State != JobSucceeded {
			t.Errorf("job %s = %v (%s)", job.ID, job.State, job.Reason)
		}
	}
}

// A repository's own macOS job on this Mac, in the sandbox, as Run Locally
// would run it: RUNNIR_E2E_MAC_REPO, RUNNIR_E2E_MAC_WORKFLOW (its path in
// the repository) and RUNNIR_E2E_MAC_JOB name it; RUNNIR_E2E_MAC_UNSANDBOXED=1
// runs it without the sandbox, as the user may ask.
func TestE2EMacJobOfARepository(t *testing.T) {
	ions, repo := os.Getenv("RUNNIR_E2E_IONS"), os.Getenv("RUNNIR_E2E_MAC_REPO")
	workflowID, jobID := os.Getenv("RUNNIR_E2E_MAC_WORKFLOW"), os.Getenv("RUNNIR_E2E_MAC_JOB")
	if runtime.GOOS != "darwin" || ions == "" || repo == "" || workflowID == "" || jobID == "" {
		t.Skip("RUNNIR_E2E_IONS, RUNNIR_E2E_MAC_REPO, RUNNIR_E2E_MAC_WORKFLOW and RUNNIR_E2E_MAC_JOB are not set")
	}
	defer func(saved string) { hostOS = saved }(hostOS)
	hostOS = "darwin"
	home, _ := os.UserHomeDir()
	source, err := os.ReadFile(filepath.Join(repo, workflowID))
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Chosen: true, Lanes: []LaneInput{{WorkflowID: workflowID, Source: source, Kind: Direct, Event: "push", Selected: []string{jobID}}},
		HostUnsandboxed: os.Getenv("RUNNIR_E2E_MAC_UNSANDBOXED") == "1"}
	report := tools.NewDetector(home, ions, "").Check(context.Background(), true)
	plan, err := NewPlan(request, report, nil, Limits{Timeout: 45 * time.Minute})
	if err != nil || len(plan.HostJobs) == 0 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	t.Logf("notes: %v", plan.Notes)
	plan.Lanes[0].Payload, _ = Payload(EventContext{Event: "push", Ref: "refs/heads/main", DefaultBranch: "main"})
	spec := &Spec{IonsPath: ions, DockerPath: report.DockerCLI.Path, DockerHost: report.Engine.Endpoint, UserHome: home,
		RepositoryPath: repo, Plan: plan, CacheDir: filepath.Join(t.TempDir(), "Runnir Local", "cache"), HostNode: tools.FindNode(home, os.Getenv("PATH"))}
	outputs := NewOutputs()
	id, _ := execution.NewID()
	outputs.Create(id, "repo", plan, "e2e", "none")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Minute)
	defer cancel()
	err = NewRunner(outputs).Run(ctx, execution.Job{ExecutionID: id, RepositoryID: "repo", RepositoryPath: repo, Spec: spec})
	t.Logf("output:\n%s", text(outputs, id))
	snap, _ := outputs.Since(id, ^uint64(0))
	t.Logf("jobs: %+v", snap.Jobs)
	if err != nil {
		t.Fatalf("Run = %v", err)
	}
}
