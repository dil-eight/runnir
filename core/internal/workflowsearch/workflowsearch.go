// Package workflowsearch finds jobs and lines of a folder's workflow files
// for the global search (B43). It reads the files as they are on disk now,
// not from Git, and only by the plain words of a query.
package workflowsearch

import (
	"context"
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"runnir/core/internal/flow"
	"runnir/core/internal/runsearch"
	"runnir/core/internal/scanner"
)

// MaxFileBytes: a larger workflow file is not searched.
const MaxFileBytes = 512 << 10

// maxText bounds the text of a line hit, in characters.
const maxText = 200

type Job struct {
	Path, WorkflowName, JobID, JobName string
	// Line is where the job's key is, from 1; 0 when it was not found.
	Line int
}

type Line struct {
	Path string
	Line int
	Text string
}

type Hits struct {
	Jobs         []Job
	JobsMatched  int
	Lines        []Line
	LinesMatched int
}

// Search matches every plain word of q against the jobs (id and name) and
// the lines of the workflow files under root. A folder that is missing or
// cannot be read is an error.
func Search(ctx context.Context, root string, q runsearch.Query, perKind int) (Hits, error) {
	var hits Hits
	if info, err := os.Stat(root); err != nil {
		return hits, err
	} else if !info.IsDir() {
		return hits, errors.New("not a folder")
	}
	if len(q.Words) == 0 {
		return hits, nil
	}
	files, err := scanner.ReadWorkflowFiles(ctx, root)
	if err != nil {
		return hits, err
	}
	for _, file := range files {
		if file.Problem != "" || len(file.Data) > MaxFileBytes {
			continue
		}
		lines := strings.Split(string(file.Data), "\n")
		if workflow := flow.Parse(file.ID, file.Data); workflow.ParseError == "" {
			for _, job := range workflow.Jobs {
				if !q.MatchFields(0, job.ID, job.Name) {
					continue
				}
				hits.JobsMatched++
				if len(hits.Jobs) < perKind {
					hits.Jobs = append(hits.Jobs, Job{Path: file.ID, WorkflowName: workflow.Name, JobID: job.ID, JobName: job.Name,
						Line: jobLine(lines, job.ID)})
				}
			}
		}
		for i, text := range lines {
			text = strings.TrimRight(text, "\r")
			if !q.MatchFields(0, text) {
				continue
			}
			hits.LinesMatched++
			if len(hits.Lines) < perKind {
				hits.Lines = append(hits.Lines, Line{Path: file.ID, Line: i + 1, Text: excerpt(text, q.Words[0])})
			}
		}
	}
	return hits, nil
}

// jobLine finds a job's key: the first key at the indent of the first key
// under the top-level jobs:.
func jobLine(lines []string, id string) int {
	inJobs, jobIndent := false, -1
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		key, _, _ := strings.Cut(trimmed, ":")
		if indent == 0 {
			inJobs, jobIndent = key == "jobs", -1
			continue
		}
		if !inJobs {
			continue
		}
		if jobIndent < 0 {
			jobIndent = indent
		}
		if indent == jobIndent && strings.Trim(key, `"'`) == id {
			return i + 1
		}
	}
	return 0
}

// excerpt is the line without its indent, cut to maxText characters around
// the first place word is in it.
func excerpt(text, word string) string {
	// A file may hold bytes that are not UTF-8; protobuf strings must be.
	text = strings.ToValidUTF8(strings.TrimSpace(text), "\uFFFD")
	runes := []rune(text)
	if len(runes) <= maxText {
		return text
	}
	lowered := strings.ToLower(text)
	start := 0
	if at := strings.Index(lowered, word); at > 0 {
		start = max(0, utf8.RuneCountInString(lowered[:at])-maxText/4)
	}
	end := min(len(runes), start+maxText)
	start = max(0, end-maxText)
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}
