package gitexec

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	danglingCommitPrefix = "dangling commit "
	unreadableTipPrefix  = "dangling unknown "
	missingObjectPrefix  = "missing "
	missingEmptyTree     = "missing tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	missingEmptyTree256  = "missing tree 6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	stashRef             = "refs/stash"
	untranslatedOutput   = "LC_ALL=C"
	lostCommitMinFields  = 2
	gitFatalExitCode     = 128
	stashBaseField       = 1
)

// LostCommit is a commit that no branch or tag reaches, and the parents it was built on.
type LostCommit struct {
	Hash    string
	Parents []string
	When    time.Time
}

// LostScan is what a scan of the whole repository found: the lost commits, and whether objects are damaged.
type LostScan struct {
	Commits []LostCommit
	Damaged bool
}

type fsckReport struct {
	tips      []string
	damaged   bool
	emptyTree bool
}

// LostCommits scans the repository for the commits no branch or tag reaches, newest first, leaving out live stashes.
func (r *Runner) LostCommits(ctx context.Context) (LostScan, error) {
	report, err := r.inspectObjects(ctx)
	if err != nil {
		return LostScan{}, err
	}
	stashed, err := r.stashedCommits(ctx)
	if err != nil {
		return LostScan{}, err
	}

	scan := LostScan{Damaged: report.damaged}
	starts := slices.Concat(report.tips, slices.Sorted(maps.Keys(stashed)))
	seen := make(map[string]bool)
	for start := 0; start < len(starts); start += batchSize {
		end := min(start+batchSize, len(starts))

		batch, err := r.chainsOrTips(ctx, starts[start:end])
		if err != nil {
			return LostScan{}, err
		}
		for _, commit := range withoutCommits(batch, stashed) {
			if !seen[commit.Hash] {
				seen[commit.Hash] = true
				scan.Commits = append(scan.Commits, commit)
			}
		}
	}
	sort.SliceStable(scan.Commits, func(i, j int) bool { return scan.Commits[i].When.After(scan.Commits[j].When) })
	return scan, nil
}

// LostInReflogs returns the lost commits some reflog still records; unlike LostCommits, it scans only a damaged repository.
func (r *Runner) LostInReflogs(ctx context.Context) ([]LostCommit, error) {
	lost, err := r.unreachableFrom(ctx, "--reflog")
	if isFatal(err) {
		scan, scanErr := r.LostCommits(ctx)
		if scanErr != nil {
			return nil, err
		}
		return scan.Commits, nil
	}
	if err != nil || len(lost) == 0 {
		return nil, err
	}

	stashed, err := r.stashedCommits(ctx)
	if err != nil {
		return nil, err
	}
	return withoutCommits(lost, stashed), nil
}

func (r *Runner) unreachableFrom(ctx context.Context, starts ...string) ([]LostCommit, error) {
	args := append([]string{"rev-list", "--timestamp", "--parents", "--ignore-missing", "--missing=allow-any"}, starts...)
	out, err := r.run(ctx, append(args, "--not", "--exclude="+stashRef, "--all", "--")...)
	if err != nil {
		return nil, err
	}
	return parseLostCommits(out)
}

func (r *Runner) chainsOrTips(ctx context.Context, tips []string) ([]LostCommit, error) {
	lost, err := r.unreachableFrom(ctx, tips...)
	if !isFatal(err) {
		return lost, err
	}

	commits, metaErr := r.CommitMetas(ctx, tips)
	if metaErr != nil {
		return nil, err
	}
	lost = make([]LostCommit, len(commits))
	for i, c := range commits {
		lost[i] = LostCommit{Hash: c.Hash, Parents: c.Parents, When: c.When}
	}
	return lost, nil
}

func (r *Runner) inspectObjects(ctx context.Context) (fsckReport, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	out, err := r.invoke(ctx, []string{untranslatedOutput}, "fsck", "--no-reflogs", "--connectivity-only")
	if err != nil && !reportsDamage(err) {
		return fsckReport{}, err
	}
	report := parseFsck(out)
	report.damaged = report.damaged || (err != nil && !report.emptyTree)
	slices.Sort(report.tips)
	return report, nil
}

func (r *Runner) stashedCommits(ctx context.Context) (map[string]bool, error) {
	out, err := r.run(ctx, "for-each-ref", "--format=%(refname)", stashRef)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(out)) == "" {
		return nil, nil
	}
	return r.recordedStashes(ctx)
}

func (r *Runner) recordedStashes(ctx context.Context) (map[string]bool, error) {
	out, err := r.run(ctx, "reflog", "show", "--no-show-signature", "--format=%H %P", stashRef, "--")
	if err != nil {
		return nil, err
	}
	stashed := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		hashes := strings.Fields(line)
		if err := requireFullHashes(hashes); err != nil {
			return nil, fmt.Errorf("stash reflog: %w", err)
		}
		for i, hash := range hashes {
			if i != stashBaseField {
				stashed[hash] = true
			}
		}
	}
	return stashed, nil
}

func reportsDamage(err error) bool {
	code := exitCode(err)
	return code > 0 && code < gitFatalExitCode
}

func isFatal(err error) bool {
	return exitCode(err) == gitFatalExitCode
}

func exitCode(err error) int {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return 0
	}
	return exitErr.ExitCode()
}

func withoutCommits(commits []LostCommit, excluded map[string]bool) []LostCommit {
	kept := commits[:0]
	for _, commit := range commits {
		if !excluded[commit.Hash] {
			kept = append(kept, commit)
		}
	}
	return kept
}

func parseFsck(out []byte) fsckReport {
	var report fsckReport

	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == missingEmptyTree || line == missingEmptyTree256:
			report.emptyTree = true
		case strings.HasPrefix(line, missingObjectPrefix) || strings.HasPrefix(line, unreadableTipPrefix):
			report.damaged = true
		case strings.HasPrefix(line, danglingCommitPrefix):
			if hash := strings.TrimPrefix(line, danglingCommitPrefix); isFullHash(hash) {
				report.tips = append(report.tips, hash)
			}
		}
	}
	return report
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
