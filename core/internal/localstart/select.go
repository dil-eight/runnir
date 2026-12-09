// Package localstart starts a local run from names: the workflows and jobs
// a caller names, the values it gives and those saved, and the rules for
// macOS jobs. The MCP tool and the CLI start runs through it, with the app
// or without (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
package localstart

import (
	"path"
	"slices"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
)

func refuse(text string) error { return mcpbridge.Refusal(text) }

// key names a job across workflows.
func key(workflowID, jobID string) string { return workflowID + "\x1f" + jobID }

func tickable(job *corev1.LocalRunJob) bool {
	return job.GetSupport() != corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_UNSUPPORTED
}

func isHost(job *corev1.LocalRunJob) bool {
	return job.GetSupport() == corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_HOST
}

func jobOf(lane *corev1.LocalRunLane, id string) *corev1.LocalRunJob {
	for _, job := range lane.GetJobs() {
		if job.GetId() == id {
			return job
		}
	}
	return nil
}

// tick adds a job and every job it needs, all the way down.
func tick(id string, lane *corev1.LocalRunLane, ticks map[string]bool) {
	queue := []string{id}
	for len(queue) > 0 {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		job := jobOf(lane, next)
		if ticks[next] || job == nil {
			continue
		}
		ticks[next] = true
		queue = append(queue, job.GetNeeds()...)
	}
}

func ids(lane *corev1.LocalRunLane) string {
	var out []string
	for _, job := range lane.GetJobs() {
		out = append(out, job.GetId())
	}
	return strings.Join(out, ", ")
}

// selection turns the workflows a caller names into ticks: each workflow
// by path, file name or name; its jobs by id, or every job that can run
// here except macOS jobs and the jobs that need one. A named job that
// needs a macOS job the caller did not name is refused. macOS holds the
// macOS jobs it named (key). Every lane has an entry, so lanes not named
// are unticked.
func selection(asked []Workflow, lanes []*corev1.LocalRunLane) (ticks map[string][]string, macOS map[string]bool, err error) {
	chosen := map[string]map[string]bool{}
	macOS = map[string]bool{}
	for _, lane := range lanes {
		chosen[lane.GetWorkflowId()] = map[string]bool{}
	}
	for _, entry := range asked {
		wanted := strings.TrimSpace(entry.Workflow)
		var matches []*corev1.LocalRunLane
		for _, lane := range lanes {
			id := lane.GetWorkflowId()
			if id == wanted || id == ".github/workflows/"+wanted || path.Base(id) == wanted || strings.EqualFold(lane.GetWorkflowName(), wanted) {
				matches = append(matches, lane)
			}
		}
		if len(matches) != 1 {
			if len(matches) > 1 {
				return nil, nil, refuse("Several workflows match " + wanted + "; give the path.")
			}
			var all []string
			for _, lane := range lanes {
				all = append(all, lane.GetWorkflowId())
			}
			return nil, nil, refuse("No workflow matches " + wanted + ". The workspace's workflows: " + strings.Join(all, ", ") + ".")
		}
		lane := matches[0]
		if lane.GetParseError() != "" {
			return nil, nil, refuse(lane.GetWorkflowId() + " does not parse: " + lane.GetParseError())
		}
		ticked := map[string]bool{}
		if len(entry.Jobs) == 0 {
			for _, job := range lane.GetJobs() {
				if !tickable(job) || isHost(job) {
					continue
				}
				brought := map[string]bool{}
				tick(job.GetId(), lane, brought)
				needsHost := false
				for id := range brought {
					needsHost = needsHost || isHost(jobOf(lane, id))
				}
				if !needsHost {
					for id := range brought {
						ticked[id] = true
					}
				}
			}
			if len(ticked) == 0 {
				return nil, nil, refuse("No job of " + lane.GetWorkflowId() + " can run here without being named; macOS jobs, and the jobs that need one, run only when named.")
			}
		}
		for _, id := range entry.Jobs {
			job := jobOf(lane, id)
			if job == nil {
				return nil, nil, refuse(lane.GetWorkflowId() + " has no job " + id + ". Its jobs: " + ids(lane) + ".")
			}
			if !tickable(job) {
				reason := job.GetReason()
				if reason == "" {
					reason = "act does not support it"
				}
				return nil, nil, refuse("The job " + id + " cannot run here: " + reason)
			}
			tick(id, lane, ticked)
		}
		var unnamed []string
		for id := range ticked {
			if isHost(jobOf(lane, id)) {
				if slices.Contains(entry.Jobs, id) {
					macOS[key(lane.GetWorkflowId(), id)] = true
				} else {
					unnamed = append(unnamed, id)
				}
			}
		}
		if len(unnamed) > 0 {
			sort.Strings(unnamed)
			runs, it := "run", "them"
			if len(unnamed) == 1 {
				runs, it = "runs", "it"
			}
			return nil, nil, refuse("The jobs named need " + strings.Join(unnamed, ", ") + ", which " + runs + " on this Mac. macOS jobs run only when named: name " + it + " too.")
		}
		for id := range ticked {
			chosen[lane.GetWorkflowId()][id] = true
		}
	}
	ticks = map[string][]string{}
	for workflow, set := range chosen {
		list := make([]string, 0, len(set))
		for id := range set {
			list = append(list, id)
		}
		sort.Strings(list)
		ticks[workflow] = list
	}
	return ticks, macOS, nil
}

// ticksOf are a plan's ticks, as selection gives them.
func ticksOf(lanes []*corev1.LocalRunLane) map[string][]string {
	out := map[string][]string{}
	for _, lane := range lanes {
		list := []string{}
		for _, job := range lane.GetJobs() {
			if job.GetSelected() {
				list = append(list, job.GetId())
			}
		}
		sort.Strings(list)
		out[lane.GetWorkflowId()] = list
	}
	return out
}
