package github

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Deployment is one deployment of a repository to an environment.
type Deployment struct {
	ID          int64
	SHA         string
	Ref         string
	Environment string
	// Creator is the login of who created it; empty when GitHub has none.
	Creator   string
	CreatedAt time.Time
}

// DeploymentStatus is one status GitHub keeps for a deployment.
type DeploymentStatus struct {
	// State is GitHub's: error, failure, inactive, in_progress, queued,
	// pending or success.
	State          string
	Description    string
	EnvironmentURL string
	LogURL         string
	TargetURL      string
	CreatedAt      time.Time
}

// Deployments lists an environment's deployments, newest first: page
// (from 1) of perPage (at most 100).
func (c *Client) Deployments(ctx context.Context, owner, name, environment string, page, perPage int) ([]Deployment, error) {
	var body []struct {
		ID          int64     `json:"id"`
		SHA         string    `json:"sha"`
		Ref         string    `json:"ref"`
		Environment string    `json:"environment"`
		CreatedAt   time.Time `json:"created_at"`
		Creator     *struct {
			Login string `json:"login"`
		} `json:"creator"`
	}
	query := url.Values{"environment": {environment}, "per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
	if err := c.get(ctx, repoPath(owner, name, "/deployments"), query, &body); err != nil {
		return nil, err
	}
	out := make([]Deployment, 0, len(body))
	for _, d := range body {
		deployment := Deployment{ID: d.ID, SHA: d.SHA, Ref: d.Ref, Environment: d.Environment, CreatedAt: d.CreatedAt}
		if d.Creator != nil {
			deployment.Creator = d.Creator.Login
		}
		out = append(out, deployment)
	}
	return out, nil
}

// DeploymentStatuses lists a deployment's statuses, newest first, at most
// perPage of them.
func (c *Client) DeploymentStatuses(ctx context.Context, owner, name string, id int64, perPage int) ([]DeploymentStatus, error) {
	var body []struct {
		State          string    `json:"state"`
		Description    string    `json:"description"`
		EnvironmentURL string    `json:"environment_url"`
		LogURL         string    `json:"log_url"`
		TargetURL      string    `json:"target_url"`
		CreatedAt      time.Time `json:"created_at"`
	}
	query := url.Values{"per_page": {strconv.Itoa(perPage)}}
	if err := c.get(ctx, repoPath(owner, name, fmt.Sprintf("/deployments/%d/statuses", id)), query, &body); err != nil {
		return nil, err
	}
	out := make([]DeploymentStatus, 0, len(body))
	for _, s := range body {
		out = append(out, DeploymentStatus{State: s.State, Description: s.Description, EnvironmentURL: s.EnvironmentURL,
			LogURL: s.LogURL, TargetURL: s.TargetURL, CreatedAt: s.CreatedAt})
	}
	return out, nil
}

var runAddress = regexp.MustCompile(`^/([^/]+)/([^/]+)/actions/runs/([0-9]+)(?:/job/[0-9]+)?/?$`)

// RunIDFromURL is the run a deployment status links to: raw on s's web host
// over https, at /{owner}/{name}/actions/runs/{id}, optionally followed by
// /job/{id}. Any other address, another repository's run included, is 0.
func RunIDFromURL(s Server, owner, name, raw string) int64 {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || strings.ToLower(u.Hostname()) != s.WebHost {
		return 0
	}
	match := runAddress.FindStringSubmatch(u.Path)
	if match == nil || !strings.EqualFold(match[1], owner) || !strings.EqualFold(match[2], name) {
		return 0
	}
	id, err := strconv.ParseInt(match[3], 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}
