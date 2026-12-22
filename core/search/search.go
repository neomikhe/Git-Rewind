package search

import (
	"context"
	"sort"
	"strings"

	"github.com/neomikhe/git-rewind/core/gitexec"
)

const (
	// DefaultMaxCommits bounds how many orphaned commits are inspected in one search.
	DefaultMaxCommits = 200
	// DefaultMaxFileHits bounds how many matching lines are reported per commit.
	DefaultMaxFileHits = 5
)

// Options tunes a search.
type Options struct {
	MessagesOnly bool
	MaxCommits   int
	MaxFileHits  int
}

// Match is one orphaned commit that matched, and where it matched.
type Match struct {
	Commit    gitexec.Commit
	InMessage bool
	InFiles   []gitexec.GrepMatch
}

// Result reports what a search found and how much of the repository it covered.
type Result struct {
	Query     string
	Matches   []Match
	Inspected int
	Orphans   int
	Damaged   bool
}

// Truncated reports whether orphaned commits were left uninspected because of MaxCommits.
func (r Result) Truncated() bool { return r.Inspected < r.Orphans }

// Find returns the orphaned commits whose message or tree contains query, newest first.
func Find(ctx context.Context, git *gitexec.Runner, query string, opts Options) (Result, error) {
	opts = withDefaults(opts)
	result := Result{Query: query}
	if strings.TrimSpace(query) == "" {
		return result, nil
	}

	scan, err := git.LostCommits(ctx)
	if err != nil {
		return result, err
	}
	result.Orphans, result.Damaged = len(scan.Commits), scan.Damaged

	commits, err := describeNewest(ctx, git, scan.Commits, opts.MaxCommits)
	if err != nil {
		return result, err
	}
	result.Inspected = len(commits)

	inFiles := make(map[string][]gitexec.GrepMatch)
	if !opts.MessagesOnly {
		hashes := make([]string, len(commits))
		for i, commit := range commits {
			hashes[i] = commit.Hash
		}
		if inFiles, err = git.GrepCommits(ctx, hashes, query, opts.MaxFileHits); err != nil {
			return result, err
		}
	}

	needle := strings.ToLower(query)
	for _, commit := range commits {
		match := Match{
			Commit:    commit,
			InMessage: messageContains(commit, needle),
			InFiles:   inFiles[commit.Hash],
		}
		if match.InMessage || len(match.InFiles) > 0 {
			result.Matches = append(result.Matches, match)
		}
	}
	return result, nil
}

func withDefaults(opts Options) Options {
	if opts.MaxCommits <= 0 {
		opts.MaxCommits = DefaultMaxCommits
	}
	if opts.MaxFileHits <= 0 {
		opts.MaxFileHits = DefaultMaxFileHits
	}
	return opts
}

func describeNewest(ctx context.Context, git *gitexec.Runner, lost []gitexec.LostCommit, limit int) ([]gitexec.Commit, error) {
	hashes := make([]string, min(limit, len(lost)))
	for i := range hashes {
		hashes[i] = lost[i].Hash
	}

	commits, err := git.CommitMetas(ctx, hashes)
	if err != nil {
		return nil, err
	}

	sort.SliceStable(commits, func(i, j int) bool {
		if commits[i].When.Equal(commits[j].When) {
			return commits[i].Hash < commits[j].Hash
		}
		return commits[i].When.After(commits[j].When)
	})
	return commits, nil
}

func messageContains(commit gitexec.Commit, lowercaseNeedle string) bool {
	return strings.Contains(strings.ToLower(commit.Subject), lowercaseNeedle) ||
		strings.Contains(strings.ToLower(commit.Body), lowercaseNeedle)
}
