package gitexec

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseFsckKeepsDanglingCommitsAndNoticesUnreadableObjects(t *testing.T) {
	const first, second = "1ad7e4951deafc5d36c38a5c06c02cd494f52768", "60f4edc0b1ab5048ca9f8e967c4deaeeb4228657"
	healthy := "" +
		"dangling commit " + first + "\n" +
		"dangling blob e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\n" +
		"dangling tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n" +
		"dangling commit --output=x\n" +
		"dangling commit " + second + "\n" +
		"notice: HEAD points to an unborn branch\n"

	for _, c := range []struct {
		name, out string
		damaged   bool
	}{
		{"healthy", healthy, false},
		{"an unreadable object", healthy + "dangling unknown e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\n", true},
		{"a missing object", healthy + "missing blob e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\n", true},
		{"the empty tree git has built in", healthy + missingEmptyTree + "\n" + missingEmptyTree256 + "\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := parseFsck([]byte(c.out))
			if len(got.tips) != 2 || got.tips[0] != first || got.tips[1] != second {
				t.Errorf("tips = %v, want [%s %s]", got.tips, first, second)
			}
			if got.damaged != c.damaged {
				t.Errorf("damaged = %v, want %v", got.damaged, c.damaged)
			}
		})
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

	lost := lostCommits(t, r).Commits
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

	lost := lostCommits(t, r).Commits
	if len(lost) != 0 {
		t.Fatalf("three stashes are on the list, but %d commits are reported lost: %+v", len(lost), lost)
	}

	runGit(t, dir, base.Add(5*time.Hour), "stash", "drop", "stash@{1}")
	lost = lostCommits(t, r).Commits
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
	blob := resolve(t, r, "HEAD~1:"+workFile)
	runGit(t, dir, base.Add(2*time.Hour), "commit", "--allow-empty", "-m", "lost")
	runGit(t, dir, base.Add(3*time.Hour), "reset", "--hard", "HEAD~1")

	removeObject(t, dir, blob)

	if _, err := r.Run(ctx, "fsck", "--connectivity-only"); err == nil {
		t.Fatal("fsck reports no damage, so this test proves nothing")
	}
	scan := lostCommits(t, r)
	if len(scan.Commits) != 1 {
		t.Errorf("got %d lost commits, want 1: %+v", len(scan.Commits), scan.Commits)
	}
	if !scan.Damaged {
		t.Error("the scan does not report the damage")
	}
}

func TestTheTipsAreKeptWhenGitCannotWalkTheChain(t *testing.T) {
	dir, r := newHistory(t, 4)
	ctx := context.Background()
	tip, parent := resolve(t, r, "HEAD"), resolve(t, r, "HEAD~1")
	runGit(t, dir, time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), "reset", "--hard", "HEAD~2")
	removeObject(t, dir, parent)
	if err := os.WriteFile(filepath.Join(dir, ".git", "objects", parent[:2], parent[2:]), []byte("not an object"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := r.unreachableFrom(ctx, tip); !isFatal(err) {
		t.Fatalf("unreachableFrom = %v, want git to give up on the corrupt parent", err)
	}
	lost, err := r.chainsOrTips(ctx, []string{tip})
	if err != nil {
		t.Fatalf("chainsOrTips: %v", err)
	}
	if len(lost) != 1 || lost[0].Hash != tip || len(lost[0].Parents) != 1 || lost[0].Parents[0] != parent {
		t.Errorf("lost = %+v, want %s with its parent %s", lost, tip, parent)
	}
}

func TestAnUnbornBranchIsNotDamage(t *testing.T) {
	dir, r := newHistory(t, 2)
	runGit(t, dir, time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), "switch", "--orphan", "fresh")

	if scan := lostCommits(t, r); scan.Damaged || len(scan.Commits) != 0 {
		t.Errorf("scan = %+v, want a healthy repository with nothing lost", scan)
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

	commits := lostCommits(t, r).Commits
	if len(commits) != 1 || commits[0].Hash != lost {
		t.Fatalf("LostCommits = %+v, want only %s", commits, lost)
	}

}

func TestLostCommitsIncludesTheOnesOnlyAStashHolds(t *testing.T) {
	dir, r := newHistory(t, 3)
	ctx := context.Background()
	lost := resolve(t, r, "HEAD")
	later := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

	writeFile(t, dir, "unfinished\n")
	runGit(t, dir, later, "stash")
	runGit(t, dir, later, "reset", "--hard", "HEAD~1")

	for _, stashes := range []string{"the latest stash", "an older stash"} {
		scan := lostCommits(t, r)
		if len(scan.Commits) != 1 || scan.Commits[0].Hash != lost || scan.Damaged {
			t.Errorf("under %s: scan = %+v, want only %s in a healthy repository", stashes, scan, lost)
		}
		recorded, err := r.LostInReflogs(ctx)
		if err != nil {
			t.Fatalf("LostInReflogs: %v", err)
		}
		if len(recorded) != 1 || recorded[0].Hash != lost {
			t.Errorf("under %s: LostInReflogs = %+v, want only %s", stashes, recorded, lost)
		}
		writeFile(t, dir, "something else\n")
		runGit(t, dir, later.Add(time.Hour), "stash")
	}
}

func TestLostCommitsSurvivesABrokenHistory(t *testing.T) {
	later := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name       string
		damaged    bool
		wholeChain bool
		breakIt    func(t *testing.T, dir string, r *Runner)
	}{
		{"a branch file left empty", true, true, func(t *testing.T, dir string, _ *Runner) {
			writeRef(t, dir, "broken", "")
		}},
		{"a branch on a missing commit", true, true, func(t *testing.T, dir string, _ *Runner) {
			writeRef(t, dir, "broken", strings.Repeat("1", 40)+"\n")
		}},
		{"a missing commit in the lost chain", false, false, func(t *testing.T, dir string, r *Runner) {
			removeObject(t, dir, resolve(t, r, "ORIG_HEAD~1"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, r := newHistory(t, 4)
			newest, older := resolve(t, r, "HEAD"), resolve(t, r, "HEAD~1")
			runGit(t, dir, later, "reset", "--hard", "HEAD~2")
			c.breakIt(t, dir, r)

			scan := lostCommits(t, r)
			if scan.Damaged != c.damaged {
				t.Errorf("Damaged = %v, want %v", scan.Damaged, c.damaged)
			}
			recorded, err := r.LostInReflogs(context.Background())
			if err != nil {
				t.Fatalf("LostInReflogs: %v", err)
			}
			for name, got := range map[string][]LostCommit{"LostCommits": scan.Commits, "LostInReflogs": recorded} {
				if len(got) == 0 || got[0].Hash != newest {
					t.Fatalf("%s = %+v, want %s first", name, got, newest)
				}
				if c.wholeChain && (len(got) != 2 || got[1].Hash != older) {
					t.Errorf("%s = %+v, want %s and %s", name, got, newest, older)
				}
			}
		})
	}
}

func TestLostCommitsUnderstandsATranslatedGit(t *testing.T) {
	dir, r := newHistory(t, 2)
	lost := resolve(t, r, "HEAD")
	runGit(t, dir, time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), "reset", "--hard", "HEAD~1")

	translateGit(t, "dangling %s %s", "actualizando %s %s")
	raw, err := r.Run(context.Background(), "fsck", "--no-reflogs", "--connectivity-only")
	if err != nil {
		t.Fatalf("fsck: %v", err)
	}
	if !strings.Contains(raw, "actualizando") {
		t.Skip("this git has no translations or this system has no Spanish locale")
	}
	if scan := lostCommits(t, r); len(scan.Commits) != 1 || scan.Commits[0].Hash != lost {
		t.Errorf("scan = %+v, want only %s", scan, lost)
	}
}

func lostCommits(t *testing.T, r *Runner) LostScan {
	t.Helper()
	scan, err := r.LostCommits(context.Background())
	if err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	return scan
}

func newHistory(t *testing.T, commits int) (string, *Runner) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	initRepo(t, dir)
	for i := range commits {
		writeFile(t, dir, strings.Repeat("line\n", i+1))
		runGit(t, dir, base, "add", workFile)
		runGit(t, dir, base.Add(time.Duration(i)*time.Hour), "commit", "-m", "commit "+strconv.Itoa(i+1))
	}
	return dir, New(dir)
}

func resolve(t *testing.T, r *Runner, rev string) string {
	t.Helper()
	hash, err := r.Run(context.Background(), "rev-parse", "--verify", rev)
	if err != nil {
		t.Fatalf("rev-parse %s: %v", rev, err)
	}
	return strings.TrimSpace(hash)
}

func writeRef(t *testing.T, dir, branch, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", branch), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func removeObject(t *testing.T, dir, hash string) {
	t.Helper()
	object := filepath.Join(dir, ".git", "objects", hash[:2], hash[2:])
	if err := os.Chmod(object, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := os.Remove(object); err != nil {
		t.Fatalf("remove: %v", err)
	}
}

func translateGit(t *testing.T, message, translation string) {
	t.Helper()
	domain := t.TempDir()
	catalog := filepath.Join(domain, "es", "LC_MESSAGES")
	if err := os.MkdirAll(catalog, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalog, "git.mo"), messageCatalog(message, translation), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_TEXTDOMAINDIR", domain)
	t.Setenv("LC_ALL", "es_ES.UTF-8")
	t.Setenv("LANGUAGE", "es")
}

func messageCatalog(message, translation string) []byte {
	const magic, headerSize, entrySize = 0x950412de, 28, 8
	pairs := [][2]string{{"", "Content-Type: text/plain; charset=UTF-8\n"}, {message, translation}}
	tableSize := entrySize * len(pairs)

	header := []int{magic, 0, len(pairs), headerSize, headerSize + tableSize, 0, 0}
	var texts []byte
	for side := range 2 {
		for _, pair := range pairs {
			header = append(header, len(pair[side]), headerSize+2*tableSize+len(texts))
			texts = append(append(texts, pair[side]...), 0)
		}
	}
	var catalog []byte
	for _, field := range header {
		catalog = binary.LittleEndian.AppendUint32(catalog, uint32(field)) //nolint:gosec // G115: small test constants.
	}
	return append(catalog, texts...)
}
