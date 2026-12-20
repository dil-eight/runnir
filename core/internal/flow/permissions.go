package flow

import "runnir/core/internal/permissions"

// JobPermissions is what a job of w gets and, when it calls a reusable
// workflow, what that workflow asks for beyond it (nil for a job that calls
// none). byPath holds the repository's workflows by path; the called
// workflow's own calls are not followed.
func JobPermissions(w Workflow, j Job, byPath map[string]Workflow) (permissions.Effective, *permissions.Called) {
	own := permissions.Resolve(w.Permissions, j.Permissions)
	if j.Uses == "" {
		return own, nil
	}
	called, readable := byPath[permissions.LocalPath(j.Uses)]
	readable = readable && called.ParseError == ""
	jobs := make([]permissions.Effective, 0, len(called.Jobs))
	for _, cj := range called.Jobs {
		jobs = append(jobs, permissions.Resolve(called.Permissions, cj.Permissions))
	}
	check := permissions.Check(own, j.Uses, jobs, readable)
	return own, &check
}
