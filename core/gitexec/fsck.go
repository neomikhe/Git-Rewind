package gitexec

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"

	"strconv"
	"strings"
	"time"
)

const (
	danglingCommitPrefix = "dangling commit "
	stashRef             = "refs/stash"
	lostCommitMinFields  = 2
	gitFatalExitCode     = 128
)

// LostCommit is a commit that no branch, tag or stash reaches, and the parents it was built on.
type LostCommit struct {
	Hash    string
	Parents []string
	When    time.Time
}

// LostCommits returns every commit that no branch, tag or stash reaches but that still exists, newest first.
func (r *Runner) LostCommits(ctx context.Context) ([]LostCommit, error) {
	tips, err := r.lostTips(ctx)
	if err != nil {
		return nil, err
	}

	var lost []LostCommit
	seen := make(map[string]bool)
	for start := 0; start < len(tips); start += batchSize {
		end := min(start+batchSize, len(tips))

		batch, err := r.unreachableFrom(ctx, tips[start:end]...)
		if err != nil {
			return nil, err
		}
		for _, commit := range batch {
			if !seen[commit.Hash] {
				seen[commit.Hash] = true
				lost = append(lost, commit)
			}
		}
	}
	sort.SliceStable(lost, func(i, j int) bool { return lost[i].When.After(lost[j].When) })
	return lost, nil
}

// LostInReflogs returns the lost commits some reflog still records; unlike LostCommits, it never scans the repository.
func (r *Runner) LostInReflogs(ctx context.Context) ([]LostCommit, error) {
	return r.unreachableFrom(ctx, "--reflog")
}

func (r *Runner) unreachableFrom(ctx context.Context, starts ...string) ([]LostCommit, error) {
	args := append([]string{"rev-list", "--timestamp", "--parents"}, starts...)
	out, err := r.run(ctx, append(args, "--not", "--all", "--")...)
	if err != nil {
		return nil, err
	}
	return parseLostCommits(out)
}

func (r *Runner) lostTips(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, "fsck", "--no-reflogs", "--connectivity-only")
	if err != nil && !reportsDamage(err) {
		return nil, err
	}
	dangling := parseDanglingCommits(out)
	if len(dangling) == 0 {
		return nil, nil
	}

	stashed, err := r.stashHashes(ctx)
	if err != nil {
		return nil, err
	}
	tips := dangling[:0]
	for _, hash := range dangling {
		if !stashed[hash] {
			tips = append(tips, hash)
		}
	}
	sort.Strings(tips)
	return tips, nil
}

func reportsDamage(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() > 0 && exitErr.ExitCode() < gitFatalExitCode
}

func (r *Runner) stashHashes(ctx context.Context) (map[string]bool, error) {
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)", stashRef)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(out)) == "" {
		return nil, nil
	}
	return r.recordedHashes(ctx, stashRef)
}

func parseDanglingCommits(out []byte) []string {
	var tips []string

	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		hash, ok := strings.CutPrefix(scanner.Text(), danglingCommitPrefix)
		if !ok {
			continue
		}
		if hash = strings.TrimSpace(hash); isFullHash(hash) {
			tips = append(tips, hash)
		}
	}
	return tips
}

func parseLostCommits(out []byte) ([]LostCommit, error) {
	var commits []LostCommit

	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) < lostCommitMinFields {
			return nil, fmt.Errorf("rev-list returned %q, not a time and a commit", scanner.Text())
		}
		secs, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("rev-list commit time %q: %w", fields[0], err)
		}
		if err := requireFullHashes(fields[1:]); err != nil {
			return nil, fmt.Errorf("rev-list output: %w", err)
		}
		commits = append(commits, LostCommit{Hash: fields[1], Parents: fields[2:], When: time.Unix(secs, 0).UTC()})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading rev-list output: %w", err)
	}
	return commits, nil
}
