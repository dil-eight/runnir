package server

import (
	"context"
	"sync"
	"time"

	"runnir/core/internal/analytics"
	"runnir/core/internal/ci"
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

// otherCIs maps a recognized system to its wire value and its usage counter.
var otherCIs = map[ci.Kind]struct {
	wire  corev1.OtherCi
	usage corev1.UsageEvent
}{
	ci.Jenkins:            {corev1.OtherCi_OTHER_CI_JENKINS, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_JENKINS},
	ci.GitLabCI:           {corev1.OtherCi_OTHER_CI_GITLAB_CI, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_GITLAB_CI},
	ci.AzurePipelines:     {corev1.OtherCi_OTHER_CI_AZURE_PIPELINES, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_AZURE_PIPELINES},
	ci.CircleCI:           {corev1.OtherCi_OTHER_CI_CIRCLECI, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_CIRCLECI},
	ci.BitbucketPipelines: {corev1.OtherCi_OTHER_CI_BITBUCKET_PIPELINES, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_BITBUCKET_PIPELINES},
	ci.TravisCI:           {corev1.OtherCi_OTHER_CI_TRAVIS_CI, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_TRAVIS_CI},
	ci.Drone:              {corev1.OtherCi_OTHER_CI_DRONE, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_DRONE},
	ci.Buildkite:          {corev1.OtherCi_OTHER_CI_BUILDKITE, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_BUILDKITE},
	ci.TeamCity:           {corev1.OtherCi_OTHER_CI_TEAMCITY, corev1.UsageEvent_USAGE_EVENT_ASYNC_CI_DETECTED_TEAMCITY},
}

// maxCountedCIs bounds the memory of repositories already counted.
const maxCountedCIs = 1000

// ciCounted remembers which repositories were counted this run, so showing
// the same screen twice counts once. The keys are opaque to the ledger and
// never leave this process.
type ciCounted struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (c *ciCounted) first(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	if c.seen[key] || len(c.seen) >= maxCountedCIs {
		return false
	}
	c.seen[key] = true
	return true
}

// noteOtherCI says which other CI system a repository uses, and counts it
// once per repository and run of the Core, at the Usage analytics level (the
// ledger drops it at other levels). The count carries the system and
// nothing else: not the repository, its owner or its server.
func (s *service) noteOtherCI(key string, kind ci.Kind) corev1.OtherCi {
	known, ok := otherCIs[kind]
	if !ok {
		return corev1.OtherCi_OTHER_CI_UNSPECIFIED
	}
	if s.countsUsage() && s.ciCounted.first(key) {
		s.recordUsage(known.usage)
	}
	return known.wire
}

// countsUsage says whether the ledger is at the Usage analytics level; a
// repository seen before consent is still counted once consent is given.
func (s *service) countsUsage() bool {
	if s.analytics == nil {
		return false
	}
	state, err := s.analytics.State()
	return err == nil && state.Level == analytics.Full
}

// How long a repository's root is trusted before it is read again: a working
// tree is a read of the disk, a repository on GitHub costs a request.
// They are variables only so a test can let them run out.
var (
	localRootTTL  = 30 * time.Second
	remoteRootTTL = 10 * time.Minute
)

type ciRoot struct {
	kind ci.Kind
	at   time.Time
}

// ciRoots keeps what each repository's root showed, bounded like ciCounted.
// The keys never leave this process.
type ciRoots struct {
	mu   sync.Mutex
	seen map[string]ciRoot
}

func (c *ciRoots) get(key string, ttl time.Duration) (ci.Kind, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.seen[key]
	if !ok || time.Since(entry.at) >= ttl {
		return ci.None, false
	}
	return entry.kind, true
}

func (c *ciRoots) put(key string, kind ci.Kind) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil || len(c.seen) >= maxCountedCIs {
		c.seen = map[string]ciRoot{}
	}
	c.seen[key] = ciRoot{kind: kind, at: time.Now()}
}

// otherCIOf names the other CI a repository uses. Within ttl it answers from
// memory; otherwise load reads the root, and a root that could not be read
// (ok false) is not remembered.
func (s *service) otherCIOf(key string, ttl time.Duration, load func() (ci.Kind, bool)) corev1.OtherCi {
	kind, known := s.ciRoots.get(key, ttl)
	if !known {
		var ok bool
		if kind, ok = load(); !ok {
			return corev1.OtherCi_OTHER_CI_UNSPECIFIED
		}
		s.ciRoots.put(key, kind)
	}
	return s.noteOtherCI(key, kind)
}

// remoteOtherCI reads a repository's root with one request, for one that
// has no local copy.
func (s *service) remoteOtherCI(ctx context.Context, client *github.Client, owner, name, key string) corev1.OtherCi {
	return s.otherCIOf(key, remoteRootTTL, func() (ci.Kind, bool) {
		entries, err := client.RootEntries(ctx, owner, name)
		if err != nil {
			return ci.None, false
		}
		roots := make([]ci.Entry, len(entries))
		for i, e := range entries {
			roots[i] = ci.Entry{Name: e.Name, Dir: e.Dir}
		}
		return ci.Detect(roots), true
	})
}
