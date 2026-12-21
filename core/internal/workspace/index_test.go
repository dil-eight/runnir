package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIndexAssignsOnceAndRemembers(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	first, err := OpenIndex(data).Assign(folder)
	if err != nil || len(first) != 36 {
		t.Fatalf("assign: %q, %v", first, err)
	}
	again, err := OpenIndex(data).Assign(folder)
	if err != nil || again != first {
		t.Fatalf("a second process got %q, want %q (%v)", again, first, err)
	}
	found, ok, err := OpenIndex(data).Lookup(folder)
	if err != nil || !ok || found != first {
		t.Fatalf("lookup: %q %v %v", found, ok, err)
	}
}

func TestIndexResolvesSymlinks(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skip("no symlinks here")
	}
	index := OpenIndex(data)
	id, _ := index.Assign(folder)
	if found, ok, _ := index.Lookup(link); !ok || found != id {
		t.Fatalf("through the link: %q %v", found, ok)
	}
}

func TestIndexRecordReplaces(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	index := OpenIndex(data)
	_, _ = index.Assign(folder)
	const app = "0b6f1f0e-6f0a-4a57-9a39-0d2f6f3c1a11"
	if err := index.Record(folder, app); err != nil {
		t.Fatal(err)
	}
	if found, _, _ := index.Lookup(folder); found != app {
		t.Fatalf("got %q", found)
	}
	if err := index.Record(folder, "not-a-uuid"); err == nil {
		t.Fatal("a malformed id was recorded")
	}
}

func TestIndexWithoutDataDirWritesNothing(t *testing.T) {
	folder := t.TempDir()
	index := OpenIndex("")
	if _, ok, _ := index.Lookup(folder); ok {
		t.Fatal("found an id without a data folder")
	}
	if id, err := index.Assign(folder); err != nil || len(id) != 36 {
		t.Fatalf("assign: %q %v", id, err)
	}
}

func TestIndexUnreadableFileIsAnError(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "folders.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenIndex(data).Assign(t.TempDir()); err == nil {
		t.Fatal("a damaged index was overwritten")
	}
}

func TestFolderOfFindsTheRecordedFolder(t *testing.T) {
	index := OpenIndex(t.TempDir())
	folder := t.TempDir()
	id := "7ce88ff0-5c16-43b3-8f20-8e33e852b019"
	if err := index.Record(folder, id); err != nil {
		t.Fatal(err)
	}
	got, ok, err := index.FolderOf(id)
	resolved, _ := filepath.EvalSymlinks(folder)
	if err != nil || !ok || got != resolved {
		t.Fatalf("FolderOf = %q, %v, %v", got, ok, err)
	}
	if _, ok, _ := index.FolderOf("8ce88ff0-5c16-43b3-8f20-8e33e852b019"); ok {
		t.Fatal("an id without a folder has none")
	}
	if _, ok, _ := OpenIndex("").FolderOf(id); ok {
		t.Fatal("an index in memory keeps nothing")
	}
}
