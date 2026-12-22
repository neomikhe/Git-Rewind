package gitexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseDanglingCommits(t *testing.T) {
	out := []byte("" +
		"dangling commit 1ad7e4951deafc5d36c38a5c06c02cd494f52768\n" +
		"dangling blob e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\n" +
		"dangling tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n" +
		"dangling commit 60f4edc0b1ab5048ca9f8e967c4deaeeb4228657\n" +
		"notice: HEAD points to an unborn branch\n")

	got := parseDanglingCommits(out)
	if len(got) != 2 {
		t.Fatalf("got %d dangling commits, want 2: %v", len(got), got)
	}
	for i, want := range []string{
		"1ad7e4951deafc5d36c38a5c06c02cd494f52768",
		"60f4edc0b1ab5048ca9f8e967c4deaeeb4228657",
	} {
		if got[i] != want {
			t.Errorf("dangling commit %d = %s, want %s", i, got[i], want)
		}
	}
}

func TestParseLostCommits(t *testing.T) {
	const child, parent = "1ad7e4951deafc5d36c38a5c06c02cd494f52768", "60f4edc0b1ab5048ca9f8e967c4deaeeb4228657"
	got, err := parseLostCommits([]byte("1767268800 " + child + " " + parent + "\n1767265200 " + parent + "\n"))
	if err != nil {
		t.Fatalf("parseLostCommits: %v", err)
	}
	if len(got) != 2 || got[0].Hash != child || got[1].Hash != parent {
		t.Fatalf("commits = %+v, want the child and then its parent", got)
	}
	if len(got[0].Parents) != 1 || got[0].Parents[0] != parent || len(got[1].Parents) != 0 {
		t.Errorf("parents = %v and %v, want [%s] and none", got[0].Parents, got[1].Parents, parent)
	}
	if want := time.Unix(1767268800, 0).UTC(); !got[0].When.Equal(want) {
		t.Errorf("When = %v, want %v", got[0].When, want)
	}

	for name, line := range map[string]string{
		"a time alone":     "1767268800\n",
		"no time":          child + " " + parent + "\n",
		"a flag as a hash": "1767268800 --output=x\n",
	} {
		if _, err := parseLostCommits([]byte(line)); err == nil {
			t.Errorf("%s: no error for %q", name, line)
		}
	}
}

func TestLostCommitsListsEveryDiscardedCommitNewestFirst(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

	initRepo(t, dir)
	for i, content := range []string{"a\n", "b\n", "c\n", "d\n"} {
		writeFile(t, dir, content)
		runGit(t, dir, base, "add", workFile)
		runGit(t, dir, base.Add(time.Duration(i)*time.Hour), "commit", "-m", content)
	}
	r := New(dir)
	entries, err := r.Reflog(context.Background(), 3)
	if err != nil {
		t.Fatalf("Reflog: %v", err)
	}
	runGit(t, dir, base.Add(5*time.Hour), "reset", "--hard", "HEAD~3")

	lost, err := r.LostCommits(context.Background())
	if err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	if len(lost) != len(entries) {
		t.Fatalf("got %d lost commits, want %d: %+v", len(lost), len(entries), lost)
	}
	for i, entry := range entries {
		if lost[i].Hash != entry.Hash {
			t.Errorf("lost commit %d = %s, want %s", i, lost[i].Hash, entry.Hash)
		}
	}
}

func TestLostCommitsLeavesOutStashesStillOnTheList(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

	initRepo(t, dir)
	writeFile(t, dir, "a\n")
	runGit(t, dir, base, "add", workFile)
	runGit(t, dir, base, "commit", "-m", "first commit")
	for i, content := range []string{"b\n", "c\n", "d\n"} {
		writeFile(t, dir, content)
		runGit(t, dir, base.Add(time.Duration(i+1)*time.Hour), "stash")
	}
	r := New(dir)

	lost, err := r.LostCommits(context.Background())
	if err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	if len(lost) != 0 {
		t.Fatalf("three stashes are on the list, but %d commits are reported lost: %+v", len(lost), lost)
	}

	runGit(t, dir, base.Add(5*time.Hour), "stash", "drop", "stash@{1}")
	if lost, err = r.LostCommits(context.Background()); err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	if len(lost) == 0 {
		t.Error("the dropped stash is not reported as lost")
	}
}

func TestLostCommitsWorksInADamagedRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

	initRepo(t, dir)
	for i, content := range []string{"a\n", "b\n"} {
		writeFile(t, dir, content)
		runGit(t, dir, base, "add", workFile)
		runGit(t, dir, base.Add(time.Duration(i)*time.Hour), "commit", "-m", content)
	}
	r := New(dir)
	ctx := context.Background()
	blob, err := r.Run(ctx, "rev-parse", "HEAD~1:"+workFile)
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	runGit(t, dir, base.Add(2*time.Hour), "commit", "--allow-empty", "-m", "lost")
	runGit(t, dir, base.Add(3*time.Hour), "reset", "--hard", "HEAD~1")

	blob = strings.TrimSpace(blob)
	object := filepath.Join(dir, ".git", "objects", blob[:2], blob[2:])
	if err := os.Chmod(object, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := os.Remove(object); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if _, err := r.Run(ctx, "fsck", "--connectivity-only"); err == nil {
		t.Fatal("fsck reports no damage, so this test proves nothing")
	}
	lost, err := r.LostCommits(ctx)
	if err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	if len(lost) != 1 {
		t.Errorf("got %d lost commits, want 1: %+v", len(lost), lost)
	}
}

func TestLostCommitsStillFailsOutsideARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	if lost, err := New(t.TempDir()).LostCommits(context.Background()); err == nil {
		t.Errorf("LostCommits = %v outside a repository, want an error", lost)
	}
}

func TestLostCommitsFindsResetHardCommit(t *testing.T) {

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}

	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

	initRepo(t, dir)
	writeFile(t, dir, "a\n")
	runGit(t, dir, base, "add", workFile)
	runGit(t, dir, base, "commit", "-m", "first commit")
	writeFile(t, dir, "a\nb\n")
	runGit(t, dir, base.Add(1*time.Hour), "commit", "-am", "second commit")

	r := New(dir)
	before, err := r.Reflog(context.Background(), 0)
	if err != nil {
		t.Fatalf("Reflog: %v", err)
	}
	lost := before[0].Hash

	runGit(t, dir, base.Add(2*time.Hour), "reset", "--hard", "HEAD~1")

	commits, err := r.LostCommits(context.Background())
	if err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	if len(commits) != 1 || commits[0].Hash != lost {
		t.Fatalf("LostCommits = %+v, want only %s", commits, lost)
	}

}
