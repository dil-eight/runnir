package flow

import (
	"slices"
	"strings"
	"time"
)

// LongQueue is how long a job on a GitHub-hosted runner may stay queued
// before Runnir says that it does not know why.
const LongQueue = 5 * time.Minute

// WaitKind says why a run, or a job of it, has not started.
type WaitKind int

const (
	// WaitConcurrency: its concurrency group is held, by the run named or
	// by one Runnir has not read.
	WaitConcurrency WaitKind = iota + 1
	// WaitApproval: an environment waits for approval. GitHub says which;
	// ExplainWaits does not give it.
	WaitApproval
	// WaitSelfHosted: its runs-on names no GitHub-hosted runner.
	WaitSelfHosted
	// WaitNotKnown: GitHub does not say, and the file does not tell.
	WaitNotKnown
	// WaitIncident: GitHub Actions has an incident; githubstatus.com says.
	WaitIncident
)

// Holder is a run that holds a concurrency group.
type Holder struct {
	RunID, RunNumber int64
	Workflow, Branch string
}

// Wait says why the run, or one job of the file, has not started.
type Wait struct {
	// JobID is the job of the file; empty for the whole run.
	JobID string
	Kind  WaitKind
	// Group is the concurrency group as the run's facts make it; as
	// written when it reads what Runnir does not know, named in Unknown.
	Group   string
	Holder  *Holder
	Unknown []string
	// Labels are the job's runs-on as written.
	Labels      []string
	QueuedSince time.Time
	Note        string
}

// WaitingRun is the run whose waits are told.
type WaitingRun struct {
	ID        int64
	Status    string
	CreatedAt time.Time
	Facts     RunFacts
}

// WaitingJob is a job of the run as GitHub lists it.
type WaitingJob struct {
	Name, Status string
	QueuedSince  time.Time
}

// ActiveRun is another run of the repository that goes on, with the file
// at its commit and its facts: it may hold a concurrency group.
type ActiveRun struct {
	ID, Number       int64
	Workflow, Branch string
	File             Workflow
	Facts            RunFacts
	// Holding are the ids in File of its jobs that are queued, waiting or
	// in progress: only they hold a job-level group. Nil when its jobs
	// were not read; then it holds no job-level group Runnir can name.
	Holding []string
}

const (
	// NotHeld: no run Runnir read holds the group.
	NotHeld = "No run Runnir has read holds this group; it may be an older run or one of another workflow."
	// ByExpression: a job's runs-on is an expression.
	ByExpression = "Its runs-on is set by an expression, so Runnir cannot tell which runner it waits for."
	// SameRun: another job of the run itself holds the group.
	SameRun = "Another job of this run holds this group."
)

// ExplainWaits says why the run, and each job of the file whose run jobs
// wait, has not started: a concurrency group, a runner GitHub does not
// host, or a wait longer than LongQueue Runnir cannot explain. A wait for
// approval is GitHub's to say and is left out, as are jobs that started and
// jobs no job of the file claims. The jobs' waits come in the file's order,
// one a job: of its run jobs that wait (a matrix has several), the one that
// says most, a concurrency group before a runner before not known.
func ExplainWaits(w Workflow, run WaitingRun, jobs []WaitingJob, others []ActiveRun, now time.Time) (*Wait, []Wait) {
	var runWait *Wait
	switch {
	case run.Status == "pending" && w.Concurrency != "":
		wait := held("", w.Concurrency, run, others, nil)
		runWait = &wait
	case run.Status == "pending":
		runWait = &Wait{Kind: WaitNotKnown, Note: "GitHub holds the run before it starts, yet the file at this commit has no concurrency group: " + differs}
	case run.Status == "queued" && len(jobs) == 0 && long(run.CreatedAt, now):
		runWait = &Wait{Kind: WaitNotKnown, QueuedSince: run.CreatedAt}
	}
	names := make([]string, len(jobs))
	for i, j := range jobs {
		names[i] = j.Name
	}
	waiting := map[string][]WaitingJob{}
	// The run itself, as a holder of its jobs' groups: a job that goes on
	// may hold the group another job of the run, or entry of its matrix,
	// waits for.
	self := ActiveRun{ID: run.ID, File: w, Facts: run.Facts, Holding: []string{}}
	for i, id := range RunJobNodes(w, names) {
		if id != "" && (jobs[i].Status == "queued" || jobs[i].Status == "pending") {
			waiting[id] = append(waiting[id], jobs[i])
		}
		if s := jobs[i].Status; id != "" && (s == "queued" || s == "waiting" || s == "in_progress") && !slices.Contains(self.Holding, id) {
			self.Holding = append(self.Holding, id)
		}
	}
	var out []Wait
	for _, j := range w.Jobs {
		var best *Wait
		for _, job := range waiting[j.ID] {
			if wait, ok := jobWait(j, job, run, others, &self, now); ok && (best == nil || waitRank[wait.Kind] > waitRank[best.Kind]) {
				best = &wait
			}
		}
		if best != nil {
			out = append(out, *best)
		}
	}
	return runWait, out
}

// waitRank orders the waits of one job's run jobs by how much they say.
var waitRank = map[WaitKind]int{WaitNotKnown: 1, WaitSelfHosted: 2, WaitConcurrency: 3}

func jobWait(j Job, job WaitingJob, run WaitingRun, others []ActiveRun, self *ActiveRun, now time.Time) (Wait, bool) {
	if job.Status == "pending" {
		if j.Concurrency == "" {
			return Wait{JobID: j.ID, Kind: WaitNotKnown, QueuedSince: job.QueuedSince,
				Note: "GitHub holds it before it starts, yet the file at this commit gives it no concurrency group: " + differs}, true
		}
		wait := held(j.ID, j.Concurrency, run, others, self)
		wait.QueuedSince = job.QueuedSince
		return wait, true
	}
	wait := Wait{JobID: j.ID, Labels: j.RunsOn, QueuedSince: job.QueuedSince}
	switch {
	case byExpression(j.RunsOn):
		if !long(job.QueuedSince, now) {
			return Wait{}, false
		}
		wait.Kind, wait.Note = WaitNotKnown, ByExpression
	case len(j.RunsOn) > 0 && !githubHosted(j.RunsOn):
		wait.Kind = WaitSelfHosted
	case long(job.QueuedSince, now):
		wait.Kind = WaitNotKnown
	default:
		return Wait{}, false
	}
	return wait, true
}

// held is a wait for a concurrency group: a job of the run itself that
// goes on (self, for a job's wait), else the other run that holds the same
// group (GitHub compares groups without regard to case), or what Runnir
// lacks to tell.
func held(jobID, group string, run WaitingRun, others []ActiveRun, self *ActiveRun) Wait {
	wait := Wait{JobID: jobID, Kind: WaitConcurrency, Group: group}
	text := Interpolate(group, run.Facts.Context)
	if !text.Known {
		wait.Unknown = append(append([]string{}, text.Unknown...), text.Unsupported...)
		if len(wait.Unknown) == 0 {
			wait.Note = "Runnir cannot read this group, so it cannot tell which run holds it."
		}
		return wait
	}
	wait.Group = text.Value
	if self != nil {
		for _, g := range jobGroups(*self) {
			if t := Interpolate(g, self.Facts.Context); t.Known && strings.EqualFold(t.Value, text.Value) {
				wait.Note = SameRun
				return wait
			}
		}
	}
	for _, o := range others {
		if o.ID == run.ID {
			continue
		}
		for _, g := range heldGroups(o) {
			if g == "" {
				continue
			}
			if t := Interpolate(g, o.Facts.Context); t.Known && strings.EqualFold(t.Value, text.Value) {
				wait.Holder = &Holder{RunID: o.ID, RunNumber: o.Number, Workflow: o.Workflow, Branch: o.Branch}
				return wait
			}
		}
	}
	wait.Note = NotHeld
	return wait
}

// heldGroups are the groups another run holds: its workflow's, and those of
// its jobs that go on. GitHub keeps one namespace for both levels, so a
// workflow may wait for a job's group and a job for a workflow's.
func heldGroups(o ActiveRun) []string {
	return append([]string{o.File.Concurrency}, jobGroups(o)...)
}

// jobGroups are the job-level groups of a run's file that its jobs hold:
// a job that finished, was skipped or has not entered its group yet holds
// nothing.
func jobGroups(o ActiveRun) []string {
	var out []string
	for _, j := range o.File.Jobs {
		if j.Concurrency != "" && slices.Contains(o.Holding, j.ID) {
			out = append(out, j.Concurrency)
		}
	}
	return out
}

// githubHosted: every label names a GitHub-hosted image (ubuntu-24.04,
// macos-latest, windows-2025, and their arm variants). A larger runner
// with a name of its own, which only an admin can list, reads as not
// hosted.
func githubHosted(labels []string) bool {
	for _, l := range labels {
		l = strings.ToLower(strings.TrimSpace(l))
		if !strings.HasPrefix(l, "ubuntu-") && !strings.HasPrefix(l, "macos-") && !strings.HasPrefix(l, "windows-") {
			return false
		}
	}
	return true
}

func byExpression(labels []string) bool {
	for _, l := range labels {
		if strings.Contains(l, "${{") {
			return true
		}
	}
	return false
}

// long: queued since longer than LongQueue; a time GitHub did not give is not.
func long(since, now time.Time) bool {
	return !since.IsZero() && now.Sub(since) > LongQueue
}
