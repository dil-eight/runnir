// Package ci recognizes the other CI system a repository uses, from the
// files in its root. Runnir works with GitHub Actions only; saying which
// system a repository has instead is the first step of asking for it.
package ci

import (
	"os"
	"path/filepath"
)

// Kind is a CI system Runnir recognizes.
type Kind int

const (
	None Kind = iota
	Jenkins
	GitLabCI
	AzurePipelines
	CircleCI
	BitbucketPipelines
	TravisCI
	Drone
	Buildkite
	TeamCity
)

// Name is how the system names itself.
func (k Kind) Name() string {
	switch k {
	case Jenkins:
		return "Jenkins"
	case GitLabCI:
		return "GitLab CI"
	case AzurePipelines:
		return "Azure Pipelines"
	case CircleCI:
		return "CircleCI"
	case BitbucketPipelines:
		return "Bitbucket Pipelines"
	case TravisCI:
		return "Travis CI"
	case Drone:
		return "Drone"
	case Buildkite:
		return "Buildkite"
	case TeamCity:
		return "TeamCity"
	}
	return ""
}

// Entry is one name in a repository's root.
type Entry struct {
	Name string
	Dir  bool
}

// marker is what a system leaves in the root: a file, or a folder.
type marker struct {
	kind Kind
	name string
	dir  bool
}

// markers in the order a repository that has several is told about: the
// first that matches wins.
var markers = []marker{
	{Jenkins, "Jenkinsfile", false},
	{GitLabCI, ".gitlab-ci.yml", false},
	{AzurePipelines, "azure-pipelines.yml", false},
	{CircleCI, ".circleci", true},
	{BitbucketPipelines, "bitbucket-pipelines.yml", false},
	{TravisCI, ".travis.yml", false},
	{Drone, ".drone.yml", false},
	{Buildkite, ".buildkite", true},
	{TeamCity, ".teamcity", true},
}

// Detect names the CI system a root's entries show, None when no marker
// is there. A folder marker needs a folder, a file marker a file.
func Detect(entries []Entry) Kind {
	for _, m := range markers {
		for _, e := range entries {
			if e.Name == m.name && e.Dir == m.dir {
				return m.kind
			}
		}
	}
	return None
}

// Root reads the entries of a working tree's root. A .circleci folder
// counts only with its config.yml, as CircleCI needs it. An unreadable root
// has no entries.
func Root(dir string) []Entry {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]Entry, 0, len(items))
	for _, item := range items {
		isDir := item.IsDir()
		if item.Type()&os.ModeSymlink != 0 {
			// A link is judged by what it points at, without leaving the tree's own files unread.
			if info, err := os.Stat(filepath.Join(dir, item.Name())); err == nil {
				isDir = info.IsDir()
			}
		}
		if item.Name() == ".circleci" && isDir {
			if info, err := os.Stat(filepath.Join(dir, ".circleci", "config.yml")); err != nil || info.IsDir() {
				continue
			}
		}
		out = append(out, Entry{Name: item.Name(), Dir: isDir})
	}
	return out
}
