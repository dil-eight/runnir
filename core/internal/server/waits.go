package server

import (
	"context"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"runnir/core/internal/flow"
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

// maxHolders bounds the other runs whose files are read, each once, to
// find the holder of a concurrency group.
const maxHolders = 20

// runRead is what explainSkips read of a run: the run and its jobs, the
// workspace's saved runs, and the run's facts, for its waits.
type runRead struct {
	run           github.Run
	jobs          []github.Job
	saved         []github.Run
	facts         flow.RunFacts
	repository    string
	defaultBranch string
	refs          func() (map[string]bool, map[string]bool)
}

// explainWaits says why a run that goes on, or a job of it, has not
// started (B36): what the file and the other active runs tell (flow), the
// environments waiting for approval (GitHub), and, when asked for a
// github.com repository, an incident on githubstatus.com in place of a
// run-level reason Runnir does not know.
func (s *service) explainWaits(ctx context.Context, request *corev1.GetRunWorkflowRequest, target githubRepo, file workflowFile,
	read *runRead) (*corev1.RunWait, []*corev1.JobWait) {
	if read == nil || read.run.Status == "completed" {
		return nil, nil
	}
	run := flow.WaitingRun{ID: read.run.ID, Status: read.run.Status, CreatedAt: read.run.CreatedAt, Facts: read.facts}
	jobs := make([]flow.WaitingJob, 0, len(read.jobs))
	held := run.Status == "pending"
	for _, j := range read.jobs {
		jobs = append(jobs, flow.WaitingJob{Name: j.Name, Status: j.Status, QueuedSince: queuedSince(j, read.run)})
		held = held || j.Status == "pending"
	}
	var others []flow.ActiveRun
	if held {
		others = s.activeRuns(ctx, target, read)
	}
	runWait, waits := flow.ExplainWaits(file.workflow, run, jobs, others, time.Now())
	var found []*corev1.JobWait
	for _, w := range waits {
		found = append(found, jobWaitMessage(w))
	}
	out := mergeWaits(found, s.approvals(ctx, target, file.workflow, read))
	var line *corev1.RunWait
	if runWait != nil {
		line = runWaitMessage(*runWait)
	}
	if (line == nil || line.Kind == corev1.WaitKind_WAIT_KIND_NOT_KNOWN) && s.statusPage != nil &&
		wantsStatus(request.GetCheckGithubStatus(), target.account.Server) && notStarted(read) {
		if status, err := s.statusPage.Actions(ctx); err == nil && !status.Operational {
			line = &corev1.RunWait{Kind: corev1.WaitKind_WAIT_KIND_INCIDENT, IncidentTitle: status.Title, IncidentUrl: status.URL}
		}
	}
	return line, out
}

// mergeWaits keeps one wait a job: a job whose matrix entries wait for an
// environment's approval tells that, the wait the user can act on, in
// place of what another entry of it waits for.
func mergeWaits(found, approvals []*corev1.JobWait) []*corev1.JobWait {
	out := make([]*corev1.JobWait, 0, len(found)+len(approvals))
	for _, w := range found {
		if !slices.ContainsFunc(approvals, func(a *corev1.JobWait) bool { return a.JobId == w.JobId }) {
			out = append(out, w)
		}
	}
	return append(out, approvals...)
}

// wantsStatus: the user turned the check on and the server is github.com;
// an Enterprise server has its own status, which Runnir does not read.
func wantsStatus(check bool, server github.Server) bool { return check && server.ID == "" }

// notStarted: the run, or a job of it, waits to start.
func notStarted(read *runRead) bool {
	if read.run.Status != "in_progress" {
		return true
	}
	return slices.ContainsFunc(read.jobs, func(j github.Job) bool {
		return j.Status == "queued" || j.Status == "pending" || j.Status == "waiting"
	})
}

// queuedSince is when a job was queued: GitHub's started_at, which it sets
// when the job is queued; the run's creation when it does not say.
func queuedSince(j github.Job, run github.Run) time.Time {
	if !j.StartedAt.IsZero() {
		return j.StartedAt
	}
	return run.CreatedAt
}

// activeRuns are the workspace's other saved runs that go on, with the
// file at each one's commit (read once and kept) and its facts.
func (s *service) activeRuns(ctx context.Context, target githubRepo, read *runRead) []flow.ActiveRun {
	var out []flow.ActiveRun
	tried := 0
	for _, r := range read.saved {
		if r.ID == read.run.ID || (r.Status != "in_progress" && r.Status != "queued" && r.Status != "waiting") {
			continue
		}
		if tried == maxHolders {
			break
		}
		tried++
		file, _, _, err := s.runWorkflowFile(ctx, target, r.ID)
		if err != nil || file.workflow.ParseError != "" {
			continue
		}
		out = append(out, flow.ActiveRun{ID: r.ID, Number: r.RunNumber, Workflow: r.Name, Branch: r.Branch, File: file.workflow,
			Facts: runFacts(r, read.repository, read.defaultBranch, nil, read.refs), Holding: s.holdingJobs(ctx, target, r.ID, file.workflow)})
	}
	return out
}

// holdingJobs are the jobs of another run that hold their job-level group:
// queued, waiting or in progress. Its jobs are read only when its file has
// a job-level group; nil when it has none or they cannot be read.
func (s *service) holdingJobs(ctx context.Context, target githubRepo, runID int64, w flow.Workflow) []string {
	if !slices.ContainsFunc(w.Jobs, func(j flow.Job) bool { return j.Concurrency != "" }) {
		return nil
	}
	jobs, err := target.account.Client.Jobs(ctx, target.owner, target.name, runID)
	if err != nil {
		return nil
	}
	names := make([]string, len(jobs))
	for i, j := range jobs {
		names[i] = j.Name
	}
	holding := []string{}
	for i, id := range flow.RunJobNodes(w, names) {
		if s := jobs[i].Status; id != "" && (s == "queued" || s == "waiting" || s == "in_progress") && !slices.Contains(holding, id) {
			holding = append(holding, id)
		}
	}
	return holding
}

// approvals are the waits of the jobs GitHub holds for an environment's
// approval, with the environments as pending_deployments gives them.
func (s *service) approvals(ctx context.Context, target githubRepo, w flow.Workflow, read *runRead) []*corev1.JobWait {
	names := make([]string, len(read.jobs))
	for i, j := range read.jobs {
		names[i] = j.Name
	}
	nodes := flow.RunJobNodes(w, names)
	var waiting []string
	since := map[string]time.Time{}
	for i, j := range read.jobs {
		if id := nodes[i]; id != "" && j.Status == "waiting" && !slices.Contains(waiting, id) {
			waiting = append(waiting, id)
			since[id] = queuedSince(j, read.run)
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	pending, err := target.account.Client.PendingDeployments(ctx, target.owner, target.name, read.run.ID)
	environments := map[string]string{}
	for _, j := range w.Jobs {
		environments[j.ID] = j.Environment
	}
	var out []*corev1.JobWait
	for _, id := range waiting {
		m := &corev1.JobWait{JobId: id, Kind: corev1.WaitKind_WAIT_KIND_APPROVAL, QueuedSince: stamp(since[id])}
		if err != nil {
			m.Note = "Runnir could not read from GitHub which environments wait for approval."
		}
		for _, p := range forEnvironment(pending, environments[id]) {
			m.Environments = append(m.Environments, &corev1.WaitEnvironment{Name: p.Environment, CanApprove: p.CanApprove, Reviewers: p.Reviewers})
		}
		out = append(out, m)
	}
	return out
}

// forEnvironment is the pending deployments of a job's environment; all of
// them when the file names none, names it by an expression, or names one
// GitHub does not list.
func forEnvironment(pending []github.PendingDeployment, name string) []github.PendingDeployment {
	var out []github.PendingDeployment
	if name != "" && !strings.Contains(name, "${{") {
		for _, p := range pending {
			if strings.EqualFold(p.Environment, name) {
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		return pending
	}
	return out
}

var waitKinds = map[flow.WaitKind]corev1.WaitKind{
	flow.WaitConcurrency: corev1.WaitKind_WAIT_KIND_CONCURRENCY, flow.WaitApproval: corev1.WaitKind_WAIT_KIND_APPROVAL,
	flow.WaitSelfHosted: corev1.WaitKind_WAIT_KIND_SELF_HOSTED, flow.WaitNotKnown: corev1.WaitKind_WAIT_KIND_NOT_KNOWN,
	flow.WaitIncident: corev1.WaitKind_WAIT_KIND_INCIDENT,
}

func runWaitMessage(w flow.Wait) *corev1.RunWait {
	m := &corev1.RunWait{Kind: waitKinds[w.Kind], Group: w.Group, Unknown: w.Unknown, Note: w.Note, QueuedSince: stamp(w.QueuedSince)}
	if h := w.Holder; h != nil {
		m.HolderRunId, m.HolderRunNumber, m.HolderWorkflow, m.HolderBranch = h.RunID, h.RunNumber, h.Workflow, h.Branch
	}
	return m
}

func jobWaitMessage(w flow.Wait) *corev1.JobWait {
	m := &corev1.JobWait{JobId: w.JobID, Kind: waitKinds[w.Kind], Group: w.Group, Unknown: w.Unknown, Labels: w.Labels,
		Note: w.Note, QueuedSince: stamp(w.QueuedSince)}
	if h := w.Holder; h != nil {
		m.HolderRunId, m.HolderRunNumber, m.HolderWorkflow, m.HolderBranch = h.RunID, h.RunNumber, h.Workflow, h.Branch
	}
	return m
}

// stamp is a time for the contract; unset when it is not known.
func stamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
