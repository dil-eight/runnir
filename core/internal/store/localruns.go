package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Local run states, as stored.
const (
	LocalQueued      = "queued"
	LocalRunning     = "running"
	LocalSucceeded   = "succeeded"
	LocalFailed      = "failed"
	LocalCancelled   = "cancelled"
	LocalInterrupted = "interrupted"
)

const maxLocalRuns = 200

// LocalRun is the summary of one local run; its output is never stored.
type LocalRun struct {
	ExecutionID string
	// Scenario is the scenario's title: "Pull request → main".
	Scenario string
	// Workflows are the paths of the workflows it ran, in run order.
	Workflows   []string
	StartedAt   time.Time
	FinishedAt  time.Time
	State       string
	Message     string
	IonsVersion string
	Engine      string
}

// LocalTerminal reports a local run state that ends the run.
func LocalTerminal(state string) bool { return terminal(state) }

func terminal(state string) bool {
	switch state {
	case LocalSucceeded, LocalFailed, LocalCancelled, LocalInterrupted:
		return true
	}
	return false
}

const localColumns = "execution_id, scenario, workflows, started_at, finished_at, state, message, ions_version, engine"

// RecordLocalRun adds a run. When an event already created its row, only
// the details are filled in: the state and times events set are kept.
func (s *Store) RecordLocalRun(ctx context.Context, r LocalRun) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO local_runs (`+localColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (execution_id) DO UPDATE SET
	scenario = excluded.scenario, workflows = excluded.workflows,
	started_at = CASE WHEN local_runs.started_at = 0 THEN excluded.started_at ELSE local_runs.started_at END,
	ions_version = excluded.ions_version, engine = excluded.engine`,
		r.ExecutionID, r.Scenario, joinWorkflows(r.Workflows), millis(r.StartedAt), millis(r.FinishedAt), r.State, r.Message, r.IonsVersion, r.Engine)
	if err != nil {
		return err
	}
	return s.localChanged(ctx)
}

// UpdateLocalRun records a run's new state; terminal states also set when it
// finished. A run not recorded yet gets a row.
func (s *Store) UpdateLocalRun(ctx context.Context, executionID, state string, at time.Time, message string) error {
	finished := int64(0)
	if terminal(state) {
		finished = millis(at)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO local_runs (execution_id, started_at, finished_at, state, message) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (execution_id) DO UPDATE SET
	state = excluded.state,
	finished_at = CASE WHEN excluded.finished_at = 0 THEN local_runs.finished_at ELSE excluded.finished_at END,
	message = CASE WHEN excluded.message = '' THEN local_runs.message ELSE excluded.message END`,
		executionID, millis(at), finished, state, message)
	if err != nil {
		return err
	}
	return s.localChanged(ctx)
}

// LocalRuns lists recorded runs, newest first.
func (s *Store) LocalRuns(ctx context.Context, limit int) ([]LocalRun, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT `+localColumns+`
FROM local_runs ORDER BY started_at DESC, execution_id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := readLocalRuns(rows)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// readLocalRuns reads the rows of a query of localColumns, and those
// read before an error with it: a damaged file may give some of them.
func readLocalRuns(rows *sql.Rows) ([]LocalRun, error) {
	var out []LocalRun
	for rows.Next() {
		var r LocalRun
		var started, finished int64
		var workflows string
		if err := rows.Scan(&r.ExecutionID, &r.Scenario, &workflows, &started, &finished, &r.State, &r.Message, &r.IonsVersion, &r.Engine); err != nil {
			return out, err
		}
		r.Workflows = splitWorkflows(workflows)
		r.StartedAt, r.FinishedAt = fromMillis(started), fromMillis(finished)
		out = append(out, r)
	}
	return out, rows.Err()
}

// localChanged enforces the budgets and writes the backup of local data.
func (s *Store) localChanged(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
DELETE FROM local_runs WHERE execution_id IN (
	SELECT execution_id FROM local_runs ORDER BY started_at DESC, execution_id DESC LIMIT -1 OFFSET ?)`, maxLocalRuns); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
DELETE FROM dispatch_history WHERE id IN (
	SELECT id FROM dispatch_history ORDER BY sent_at DESC, id DESC LIMIT -1 OFFSET ?)`, maxDispatchRecords); err != nil {
		return err
	}
	if err := keepNewestStarts(ctx, s.db); err != nil {
		return err
	}
	return s.writeLocalBackup(ctx)
}

// Workflows are kept one path a line: a path has no line break.
func joinWorkflows(paths []string) string { return strings.Join(paths, "\n") }

func splitWorkflows(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
