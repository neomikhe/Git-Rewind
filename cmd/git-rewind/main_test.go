package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/neomikhe/git-rewind/core/gitexec"
	"github.com/neomikhe/git-rewind/core/i18n"
	"github.com/neomikhe/git-rewind/internal/scenario"
)

func TestMain(m *testing.M) {
	if err := isolateFromHost(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func isolateFromHost() error {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("unsetting %s: %w", name, err)
		}
	}
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		i18n.EnvVar:           "en",
	} {
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("setting %s: %w", name, err)
		}
	}
	return nil
}

func TestRunEmptyRepoPrintsNotice(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}

	dir := t.TempDir()
	//nolint:gosec // G204: fixed "git" command with a test-controlled directory.
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	var buf bytes.Buffer
	if err := run(nil, dir, &buf); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(buf.String(), "no repository history") {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestVersionCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		var buf bytes.Buffer
		if err := run(args, ".", &buf); err != nil {
			t.Fatalf("run %v: %v", args, err)
		}
		out := buf.String()
		for _, want := range []string{"git-rewind", version, commit, date, runtime.GOOS, runtime.GOARCH} {
			if !strings.Contains(out, want) {
				t.Errorf("run %v output %q is missing %q", args, out, want)
			}
		}
		if !strings.HasSuffix(out, "\n") {
			t.Errorf("run %v output %q does not end in a newline", args, out)
		}
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"bogus"}, ".", &buf)
	if err == nil {
		t.Fatal("expected an error for an unknown command")
	}
}

func TestLastDryRunShowsPlanWithoutApplying(t *testing.T) {
	dir, lost := resetHardRepo(t)
	before := headHash(t, dir)

	var buf bytes.Buffer
	if err := run([]string{"last"}, dir, &buf); err != nil {
		t.Fatalf("run last: %v", err)
	}

	out := buf.String()
	for _, want := range []string{"Rescue:", "git reset --hard", "Dry run"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run output missing %q\n%s", want, out)
		}
	}
	if head := headHash(t, dir); head != before {
		t.Errorf("dry run moved HEAD to %s, want unchanged %s", head, before)
	}
	if lost == before {
		t.Fatal("scenario setup error: lost commit equals HEAD")
	}
}

func TestLastYesAppliesWithBackup(t *testing.T) {
	dir, lost := resetHardRepo(t)

	var buf bytes.Buffer
	if err := run([]string{"last", "--yes"}, dir, &buf); err != nil {
		t.Fatalf("run last --yes: %v", err)
	}

	if head := headHash(t, dir); head != lost {
		t.Errorf("HEAD = %s after rescue, want recovered commit %s", head, lost)
	}
	if !strings.Contains(buf.String(), "backup/rewind-") {
		t.Errorf("output does not mention the backup branch:\n%s", buf.String())
	}
}

func TestLastNothingToUndo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	git := hermeticGit(t, dir)
	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	writeFile(t, dir, "f.txt", "only\n")
	git("add", "f.txt")
	git("commit", "-q", "-m", "only commit")

	var buf bytes.Buffer
	if err := run([]string{"last"}, dir, &buf); err != nil {
		t.Fatalf("run last: %v", err)
	}
	if !strings.Contains(buf.String(), "nothing to undo") {
		t.Errorf("unexpected output: %q", buf.String())
	}
}

func TestLastAbortsOnDirtyTree(t *testing.T) {
	t.Setenv(i18n.EnvVar, "en")
	dir, lost := resetHardRepo(t)
	before := headHash(t, dir)
	writeFile(t, dir, "file.txt", "one\ndirty\n")

	var buf bytes.Buffer
	err := run([]string{"last", "--yes"}, dir, &buf)
	if want := i18n.New(i18n.EN).T(i18n.LastAbortedDirty); err == nil || err.Error() != want {
		t.Fatalf("run last --yes on a dirty tree = %v, want %q", err, want)
	}
	if head := headHash(t, dir); head != before {
		t.Errorf("aborted rescue still moved HEAD to %s, want %s", head, before)
	}
	if backups := hermeticGit(t, dir)("branch", "--list", "backup/*"); backups != "" {
		t.Errorf("an aborted rescue created a backup branch: %q", backups)
	}

	var buf2 bytes.Buffer
	if err := run([]string{"last", "--yes", "--force"}, dir, &buf2); err != nil {
		t.Fatalf("run last --yes --force: %v", err)
	}
	if head := headHash(t, dir); head != lost {
		t.Errorf("HEAD = %s after forced rescue, want %s", head, lost)
	}
}

func TestLastYesWorksWhenTheReflogIsEmpty(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	git := hermeticGit(t, dir)
	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	writeFile(t, dir, "file.txt", "one\n")
	git("add", "file.txt")
	git("commit", "-q", "-m", "first commit")
	parent := git("rev-parse", "HEAD")
	writeFile(t, dir, "file.txt", "one\ntwo\n")
	git("commit", "-q", "-am", "second commit")
	git("reflog", "expire", "--expire=now", "--all")

	var buf bytes.Buffer
	if err := run([]string{"last", "--yes"}, dir, &buf); err != nil {
		t.Fatalf("run last --yes with an empty reflog: %v", err)
	}
	if head := headHash(t, dir); head != parent {
		t.Errorf("HEAD = %s, want the undone commit's parent %s", head, parent)
	}
}

func resetHardRepo(t *testing.T) (dir, lost string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	for _, s := range scenario.All() {
		if s.Name == "reset-hard" {
			built, err := s.Build(t.TempDir())
			if err != nil {
				t.Fatalf("build reset-hard: %v", err)
			}
			return built.Dir, built.Anchors["lost"]
		}
	}
	t.Fatal("reset-hard scenario not found")
	return "", ""
}

func hermeticGit(t *testing.T, dir string) func(args ...string) string {
	t.Helper()
	return func(args ...string) string {
		cmd := exec.Command("git", args...) //nolint:gosec // G204: fixed "git" command with test-controlled arguments.
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL="+os.DevNull,
			"GIT_CONFIG_SYSTEM="+os.DevNull,
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.invalid",
			"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
			"GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func headHash(t *testing.T, dir string) string {
	t.Helper()
	out, err := gitexec.New(dir).Run(context.Background(), "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v", err)
	}
	return strings.TrimSpace(out)
}
