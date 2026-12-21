package workflowsearch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"runnir/core/internal/runsearch"
)

const ci = `name: CI
on: push
jobs:
  build:
    name: Build app
    runs-on: ubuntu-latest
    steps:
      - run: make build
  test:
    runs-on: ubuntu-latest
    with:
      build: yes
    steps:
      - run: go test ./...
`

func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestJobsByIDAndName(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, err := Search(context.Background(), root, runsearch.Parse("build"), 8)
	if err != nil {
		t.Fatal(err)
	}
	if hits.JobsMatched != 1 || hits.Jobs[0] != (Job{Path: ".github/workflows/ci.yml", WorkflowName: "CI", JobID: "build", JobName: "Build app", Line: 4}) {
		t.Fatalf("jobs = %+v", hits)
	}
	hits, _ = Search(context.Background(), root, runsearch.Parse("test"), 8)
	if hits.JobsMatched != 1 || hits.Jobs[0].JobID != "test" || hits.Jobs[0].Line != 9 {
		t.Fatalf("by id = %+v", hits.Jobs)
	}
}

func TestLinesWithNumbers(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, _ := Search(context.Background(), root, runsearch.Parse("go test"), 8)
	if hits.LinesMatched != 1 || hits.Lines[0] != (Line{Path: ".github/workflows/ci.yml", Line: 14, Text: "- run: go test ./..."}) {
		t.Fatalf("lines = %+v", hits.Lines)
	}
}

func TestQualifiersOnlyFindNothing(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, err := Search(context.Background(), root, runsearch.Parse("branch:main"), 8)
	if err != nil || hits.JobsMatched+hits.LinesMatched != 0 {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
}

func TestLargeFileSkippedAndBrokenFileGivesLines(t *testing.T) {
	big := "name: Big\n" + strings.Repeat("# needle\n", MaxFileBytes/9+1)
	root := folder(t, map[string]string{"big.yml": big, "broken.yaml": "jobs: [needle\n"})
	hits, err := Search(context.Background(), root, runsearch.Parse("needle"), 8)
	if err != nil {
		t.Fatal(err)
	}
	if hits.JobsMatched != 0 || hits.LinesMatched != 1 || hits.Lines[0].Path != ".github/workflows/broken.yaml" {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestLimitsCountEveryMatch(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, _ := Search(context.Background(), root, runsearch.Parse("runs-on"), 1)
	if len(hits.Lines) != 1 || hits.LinesMatched != 2 {
		t.Fatalf("lines = %+v", hits)
	}
}

func TestLongLineIsCutAroundTheWord(t *testing.T) {
	line := "      - run: echo " + strings.Repeat("a", 300) + " needle " + strings.Repeat("b", 300)
	root := folder(t, map[string]string{"ci.yml": "name: CI\n" + line + "\n"})
	hits, _ := Search(context.Background(), root, runsearch.Parse("needle"), 8)
	text := hits.Lines[0].Text
	if !strings.Contains(text, "needle") || len([]rune(text)) > 202 || !strings.HasPrefix(text, "…") || !strings.HasSuffix(text, "…") {
		t.Fatalf("text = %q", text)
	}
}

func TestMissingFolderIsAnError(t *testing.T) {
	if _, err := Search(context.Background(), filepath.Join(t.TempDir(), "gone"), runsearch.Parse("x"), 8); err == nil {
		t.Fatal("a missing folder must be an error")
	}
}

func TestShortLineWithBytesThatAreNotUTF8IsMadeValid(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": "name: CI\n      - run: echo needle \xff\n"})
	hits, _ := Search(context.Background(), root, runsearch.Parse("needle"), 8)
	if len(hits.Lines) != 1 || !utf8.ValidString(hits.Lines[0].Text) || !strings.Contains(hits.Lines[0].Text, "needle") {
		t.Fatalf("lines = %+v", hits.Lines)
	}
}
