package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/google/uuid"

	"runnir/core/internal/store"
)

// Index remembers which workspace id a folder has, in folders.json of the
// data folder, so the CLI and the app give one folder one database
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md). Several
// processes may use it: a change holds folders.json.lock.
type Index struct{ dataDir string }

// OpenIndex is the index of a data folder; empty keeps nothing.
func OpenIndex(dataDir string) *Index { return &Index{dataDir: dataDir} }

type indexFile struct {
	Folders map[string]string `json:"folders"`
}

func (i *Index) path() string { return filepath.Join(i.dataDir, "folders.json") }

func canonical(folder string) (string, error) {
	if !filepath.IsAbs(folder) {
		return "", errors.New("the folder must be an absolute path")
	}
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func (i *Index) read() (indexFile, error) {
	file := indexFile{Folders: map[string]string{}}
	data, err := os.ReadFile(i.path())
	if errors.Is(err, os.ErrNotExist) {
		return file, nil
	}
	if err != nil {
		return file, err
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return file, errors.New("folders.json is damaged")
	}
	if file.Folders == nil {
		file.Folders = map[string]string{}
	}
	return file, nil
}

// change reads the index under the lock, lets edit change it and writes it
// back through a temporary file.
func (i *Index) change(edit func(*indexFile)) error {
	if err := os.MkdirAll(i.dataDir, 0o700); err != nil {
		return err
	}
	lock := i.path() + ".lock"
	deadline := time.Now().Add(2 * time.Second)
	for {
		handle, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = handle.Close()
			break
		}
		// A lock older than ten seconds was left by a process that died.
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("the folder index is busy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer os.Remove(lock)
	file, err := i.read()
	if err != nil {
		return err
	}
	edit(&file)
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	temporary := i.path() + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, i.path())
}

// Lookup is the id a folder has.
func (i *Index) Lookup(folder string) (string, bool, error) {
	if i.dataDir == "" {
		return "", false, nil
	}
	resolved, err := canonical(folder)
	if err != nil {
		return "", false, err
	}
	file, err := i.read()
	if err != nil {
		return "", false, err
	}
	id, ok := file.Folders[resolved]
	return id, ok, nil
}

// FolderOf is a folder the index gives the id, for the global search to read
// a closed workspace's files. When several do (a folder that moved), the
// first that still exists, in name order.
func (i *Index) FolderOf(id string) (string, bool, error) {
	if i.dataDir == "" {
		return "", false, nil
	}
	normalized, ok := store.NormalizeWorkspaceID(id)
	if !ok {
		return "", false, nil
	}
	file, err := i.read()
	if err != nil {
		return "", false, err
	}
	var folders []string
	for folder, owner := range file.Folders {
		if owner == normalized {
			folders = append(folders, folder)
		}
	}
	sort.Strings(folders)
	for _, folder := range folders {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			return folder, true, nil
		}
	}
	if len(folders) > 0 {
		return folders[0], true, nil
	}
	return "", false, nil
}

// Assign is the folder's id; a folder without one gets a new UUID.
func (i *Index) Assign(folder string) (string, error) {
	if i.dataDir == "" {
		return uuid.NewString(), nil
	}
	resolved, err := canonical(folder)
	if err != nil {
		return "", err
	}
	var id string
	err = i.change(func(file *indexFile) {
		if id = file.Folders[resolved]; id == "" {
			id = uuid.NewString()
			file.Folders[resolved] = id
		}
	})
	return id, err
}

// Record gives a folder the id the app chose for it.
func (i *Index) Record(folder, id string) error {
	normalized, ok := store.NormalizeWorkspaceID(id)
	if !ok {
		return errors.New("the workspace id must be a UUID")
	}
	if i.dataDir == "" {
		return nil
	}
	resolved, err := canonical(folder)
	if err != nil {
		return err
	}
	return i.change(func(file *indexFile) { file.Folders[resolved] = normalized })
}
