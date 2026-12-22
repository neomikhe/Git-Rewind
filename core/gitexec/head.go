package gitexec

import (
	"context"
	"strings"
)

// Head is where a repository's HEAD currently points.
type Head struct {
	Hash     string
	Branch   string
	Detached bool
}

// HeadState reports the commit HEAD points at and the branch it is on, if any.
func (r *Runner) HeadState(ctx context.Context) (Head, error) {
	hash, err := r.Run(ctx, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return Head{}, err
	}

	branch, err := r.CurrentBranch(ctx)
	if err != nil {
		return Head{}, err
	}
	return Head{Hash: strings.TrimSpace(hash), Branch: branch, Detached: branch == ""}, nil
}

// CurrentBranch names the branch HEAD is on, even before its first commit; it is empty when HEAD is detached.
func (r *Runner) CurrentBranch(ctx context.Context) (string, error) {
	branch, err := r.run(ctx, "symbolic-ref", "-q", "--short", "HEAD")
	if isNoMatch(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(branch)), nil
}
