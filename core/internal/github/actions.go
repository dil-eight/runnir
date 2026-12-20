package github

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// CancelRun asks GitHub to cancel a run. GitHub accepts it (202) and cancels
// asynchronously; a finished run is refused with *RejectedError.
func (c *Client) CancelRun(ctx context.Context, owner, name string, runID int64) error {
	return c.post(ctx, repoPath(owner, name, fmt.Sprintf("/actions/runs/%d/cancel", runID)), runID)
}

// RerunRun starts a new attempt of a finished run: every job, or with
// failedOnly the failed and cancelled jobs and what depends on them. Neither
// call is retried here, so a lost answer cannot start two attempts.
func (c *Client) RerunRun(ctx context.Context, owner, name string, runID int64, failedOnly bool) error {
	suffix := "/rerun"
	if failedOnly {
		suffix = "/rerun-failed-jobs"
	}
	return c.post(ctx, repoPath(owner, name, fmt.Sprintf("/actions/runs/%d%s", runID, suffix)), runID)
}

// RerunJob starts a new attempt of one job of a finished run and of the jobs
// that need it. Like RerunRun it is not retried, so a lost answer cannot
// start two attempts.
func (c *Client) RerunJob(ctx context.Context, owner, name string, jobID int64) error {
	return c.post(ctx, repoPath(owner, name, fmt.Sprintf("/actions/jobs/%d/rerun", jobID)), jobID)
}

// Environments lists the names of the repository's environments (up to 300).
func (c *Client) Environments(ctx context.Context, owner, name string) ([]string, error) {
	var out []string
	for page := 1; page <= 3; page++ {
		var body struct {
			TotalCount   int `json:"total_count"`
			Environments []struct {
				Name string `json:"name"`
			} `json:"environments"`
		}
		query := url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}
		if err := c.get(ctx, repoPath(owner, name, "/environments"), query, &body); err != nil {
			return nil, err
		}
		for _, environment := range body.Environments {
			out = append(out, environment.Name)
		}
		if len(body.Environments) < 100 || len(out) >= body.TotalCount {
			break
		}
	}
	return out, nil
}

// PendingDeployment is an environment a run waits on for approval.
type PendingDeployment struct {
	EnvironmentID int64
	Environment   string
	// CanApprove: the signed-in user is one of its required reviewers.
	CanApprove bool
	// Reviewers may approve it: a user's login, a team's name.
	Reviewers []string
}

// PendingDeployments lists the environments a waiting run needs approved.
func (c *Client) PendingDeployments(ctx context.Context, owner, name string, runID int64) ([]PendingDeployment, error) {
	if runID <= 0 {
		return nil, ErrInvalid
	}
	var body []struct {
		Environment struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"environment"`
		CanApprove bool `json:"current_user_can_approve"`
		Reviewers  []struct {
			Reviewer struct {
				Login string `json:"login"`
				Name  string `json:"name"`
			} `json:"reviewer"`
		} `json:"reviewers"`
	}
	if err := c.get(ctx, repoPath(owner, name, fmt.Sprintf("/actions/runs/%d/pending_deployments", runID)), nil, &body); err != nil {
		return nil, err
	}
	out := make([]PendingDeployment, 0, len(body))
	for _, item := range body {
		deployment := PendingDeployment{EnvironmentID: item.Environment.ID, Environment: item.Environment.Name, CanApprove: item.CanApprove}
		for _, r := range item.Reviewers {
			if who := cmp.Or(r.Reviewer.Login, r.Reviewer.Name); who != "" {
				deployment.Reviewers = append(deployment.Reviewers, who)
			}
		}
		out = append(out, deployment)
	}
	return out, nil
}

// ApproveDeployments approves a waiting run's deployments to the given
// environments, once; the jobs waiting on them start.
func (c *Client) ApproveDeployments(ctx context.Context, owner, name string, runID int64, environmentIDs []int64) error {
	if runID <= 0 || len(environmentIDs) == 0 {
		return ErrInvalid
	}
	body, err := json.Marshal(map[string]any{"environment_ids": environmentIDs, "state": "approved", "comment": "Approved in Runnir"})
	if err != nil {
		return err
	}
	_, _, err = c.send(ctx, http.MethodPost, repoPath(owner, name, fmt.Sprintf("/actions/runs/%d/pending_deployments", runID)),
		nil, body, "application/vnd.github+json")
	return err
}

func (c *Client) post(ctx context.Context, path string, id int64) error {
	if id <= 0 {
		return ErrInvalid
	}
	_, _, err := c.send(ctx, http.MethodPost, path, nil, []byte("{}"), "application/vnd.github+json")
	return err
}

// ActionsEnabled asks whether GitHub Actions is turned on for the repository.
// known is false when GitHub does not say (the read needs admin rights on
// the repository) or cannot be asked.
func (c *Client) ActionsEnabled(ctx context.Context, owner, name string) (enabled, known bool) {
	var permissions struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.get(ctx, repoPath(owner, name, "/actions/permissions"), nil, &permissions); err != nil || permissions.Enabled == nil {
		return false, false
	}
	return *permissions.Enabled, true
}

// RootEntry is a name in a repository's root folder.
type RootEntry struct {
	Name string
	Dir  bool
}

// RootEntries lists the repository's root folder on its default branch with
// one request.
func (c *Client) RootEntries(ctx context.Context, owner, name string) ([]RootEntry, error) {
	var items []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := c.get(ctx, repoPath(owner, name, "/contents/"), nil, &items); err != nil {
		return nil, err
	}
	out := make([]RootEntry, 0, len(items))
	for _, item := range items {
		out = append(out, RootEntry{Name: item.Name, Dir: item.Type == "dir"})
	}
	return out, nil
}
