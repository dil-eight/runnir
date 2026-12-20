package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// StatusSummaryURL is githubstatus.com's summary of GitHub's components.
const StatusSummaryURL = "https://www.githubstatus.com/api/v2/summary.json"

// statusEvery is how long a read of the status page stands.
const statusEvery = 5 * time.Minute

// ActionsStatus is GitHub Actions' state on githubstatus.com.
type ActionsStatus struct {
	// Operational: the Actions component reports no problem.
	Operational bool
	// Title and URL are the open incident's, the first that names Actions
	// or else the first; URL is the status page without one.
	Title, URL string
}

// StatusPage reads GitHub Actions' state from githubstatus.com, at most
// once every five minutes, a failed read included. The request carries no
// token and nothing of the user. The zero value reads StatusSummaryURL.
type StatusPage struct {
	URL  string
	HTTP *http.Client
	Now  func() time.Time

	mu   sync.Mutex
	at   time.Time
	read ActionsStatus
	err  error
}

// Actions is GitHub Actions' state as last read, read again when the last
// read is older than five minutes.
func (p *StatusPage) Actions(ctx context.Context) (ActionsStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	if !p.at.IsZero() && now().Sub(p.at) < statusEvery {
		return p.read, p.err
	}
	p.read, p.err = p.fetch(ctx)
	p.at = now()
	return p.read, p.err
}

func (p *StatusPage) fetch(ctx context.Context) (ActionsStatus, error) {
	address, client := p.URL, p.HTTP
	if address == "" {
		address = StatusSummaryURL
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return ActionsStatus{}, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Runnir")
	response, err := client.Do(request)
	if err != nil {
		return ActionsStatus{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ActionsStatus{}, fmt.Errorf("githubstatus.com answered %s", response.Status)
	}
	var body struct {
		Components []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"components"`
		Incidents []struct {
			Name       string `json:"name"`
			Shortlink  string `json:"shortlink"`
			Components []struct {
				Name string `json:"name"`
			} `json:"components"`
		} `json:"incidents"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&body); err != nil {
		return ActionsStatus{}, err
	}
	found := false
	out := ActionsStatus{}
	for _, c := range body.Components {
		if strings.EqualFold(c.Name, "Actions") {
			found, out.Operational = true, c.Status == "operational"
		}
	}
	if !found {
		return ActionsStatus{}, errors.New("githubstatus.com does not list Actions")
	}
	if out.Operational {
		return out, nil
	}
	for _, incident := range body.Incidents {
		names := false
		for _, c := range incident.Components {
			names = names || strings.EqualFold(c.Name, "Actions")
		}
		if out.Title == "" || names {
			out.Title, out.URL = incident.Name, incident.Shortlink
		}
		if names {
			break
		}
	}
	if out.URL == "" {
		out.URL = "https://www.githubstatus.com"
	}
	return out, nil
}
