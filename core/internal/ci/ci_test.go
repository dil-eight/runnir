package ci

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEveryMarkerNamesItsSystem(t *testing.T) {
	for _, m := range markers {
		if got := Detect([]Entry{{Name: m.name, Dir: m.dir}}); got != m.kind || got.Name() == "" {
			t.Errorf("%s: %v", m.name, got)
		}
		// A file where a folder is expected, or the reverse, is not the system.
		if got := Detect([]Entry{{Name: m.name, Dir: !m.dir}}); got != None {
			t.Errorf("%s with the wrong kind: %v", m.name, got)
		}
	}
	if len(markers) != 9 {
		t.Errorf("markers = %d", len(markers))
	}
}

func TestTheFirstMatchWinsAndNothingIsNone(t *testing.T) {
	entries := []Entry{{Name: "README.md"}, {Name: ".travis.yml"}, {Name: "Jenkinsfile"}, {Name: ".github", Dir: true}}
	if got := Detect(entries); got != Jenkins {
		t.Fatalf("got %v", got)
	}
	if got := Detect([]Entry{{Name: "main.go"}, {Name: ".github", Dir: true}}); got != None {
		t.Fatalf("got %v", got)
	}
	// Names are exact: a file in a subfolder is not in the root.
	if got := Detect([]Entry{{Name: "jenkinsfile"}}); got != None {
		t.Fatalf("lowercase: %v", got)
	}
}

func TestRootReadsAWorkingTree(t *testing.T) {
	dir := t.TempDir()
	write := func(path string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Jenkinsfile")
	if got := Detect(Root(dir)); got != Jenkins {
		t.Fatalf("Jenkinsfile: %v", got)
	}
	// A .circleci folder without its config.yml is not CircleCI.
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, ".circleci"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Detect(Root(other)); got != None {
		t.Fatalf("empty .circleci: %v", got)
	}
	if err := os.WriteFile(filepath.Join(other, ".circleci", "config.yml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Detect(Root(other)); got != CircleCI {
		t.Fatalf(".circleci/config.yml: %v", got)
	}
	if Root(filepath.Join(dir, "missing")) != nil {
		t.Fatal("a missing folder has no entries")
	}
}
