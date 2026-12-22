package timeline

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/neomikhe/git-rewind/core/gitexec"
	"github.com/neomikhe/git-rewind/internal/scenario"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		operation string
		want      Kind
	}{
		{"commit", KindCommit},
		{"commit (initial)", KindInitialCommit},
		{"commit (amend)", KindAmend},
		{"reset", KindReset},
		{"checkout", KindCheckout},
		{"merge feature", KindMerge},
		{"rebase (finish)", KindRebase},
		{"rebase -i (finish)", KindRebase},
		{"pull", KindPull},
		{"pull --rebase", KindPull},
		{"clone", KindClone},
		{"branch", KindBranch},
		{"cherry-pick", KindCherryPick},
		{"revert", KindRevert},
		{"gc", KindOther},
		{"", KindOther},
	}
	for _, c := range cases {
		if got := classify(c.operation); got != c.want {
			t.Errorf("classify(%q) = %v, want %v", c.operation, got, c.want)
		}
	}
}

func TestRiskOf(t *testing.T) {
	cases := []struct {
		kind Kind
		want Risk
	}{
		{KindReset, RiskRed},
		{KindRebase, RiskRed},
		{KindAmend, RiskRed},
		{KindCheckout, RiskYellow},
		{KindMerge, RiskYellow},
		{KindPull, RiskYellow},
		{KindCommit, RiskGreen},
		{KindInitialCommit, RiskGreen},
		{KindBranch, RiskGreen},
		{KindCherryPick, RiskGreen},
		{KindRevert, RiskGreen},
		{KindOther, RiskGreen},
	}
	for _, c := range cases {
		if got := riskOf(c.kind); got != c.want {
			t.Errorf("riskOf(%v) = %v, want %v", c.kind, got, c.want)
		}
	}
}

func TestRiskString(t *testing.T) {
	cases := map[Risk]string{RiskGreen: "green", RiskYellow: "yellow", RiskRed: "red", Risk(99): "unknown"}
	for r, want := range cases {
		if got := r.String(); got != want {
			t.Errorf("Risk(%d).String() = %q, want %q", r, got, want)
		}
	}
}

func TestFromReflogPreservesOrderAndData(t *testing.T) {
	entries := []gitexec.ReflogEntry{
		{Index: 0, Operation: "reset", Hash: "aaa"},
		{Index: 1, Operation: "commit (amend)", Hash: "bbb"},
		{Index: 2, Operation: "commit", Hash: "ccc"},
	}
	events := FromReflog(entries)

	if len(events) != len(entries) {
		t.Fatalf("got %d events, want %d", len(events), len(entries))
	}
	want := []struct {
		kind Kind
		risk Risk
	}{
		{KindReset, RiskRed},
		{KindAmend, RiskRed},
		{KindCommit, RiskGreen},
	}
	for i, w := range want {
		if events[i].Kind != w.kind || events[i].Risk != w.risk {
			t.Errorf("event %d = {%v, %v}, want {%v, %v}", i, events[i].Kind, events[i].Risk, w.kind, w.risk)
		}
		if events[i].Entry.Hash != entries[i].Hash {
			t.Errorf("event %d dropped its entry: hash %q, want %q", i, events[i].Entry.Hash, entries[i].Hash)
		}
	}
}

func TestKindAndRiskNamesAreStable(t *testing.T) {
	kinds := map[Kind]string{
		KindOther:         "other",
		KindCommit:        "commit",
		KindInitialCommit: "initial-commit",
		KindAmend:         "amend",
		KindReset:         "reset",
		KindCheckout:      "checkout",
		KindMerge:         "merge",
		KindRebase:        "rebase",
		KindPull:          "pull",
		KindBranch:        "branch",
		KindClone:         "clone",
		KindCherryPick:    "cherry-pick",
		KindRevert:        "revert",
	}
	seen := make(map[string]Kind, len(kinds))
	for kind, want := range kinds {
		if got := kind.String(); got != want {
			t.Errorf("Kind(%d).String() = %q, want %q", int(kind), got, want)
		}
		if previous, duplicate := seen[want]; duplicate {
			t.Errorf("kinds %d and %d share the name %q", int(kind), int(previous), want)
		}
		seen[want] = kind
	}
	if got := Kind(len(kinds) + 1).String(); got != "other" {
		t.Errorf("an unknown Kind renders %q, want the safe fallback %q", got, "other")
	}

	risks := map[Risk]string{RiskGreen: "green", RiskYellow: "yellow", RiskRed: "red"}
	for risk, want := range risks {
		if got := risk.String(); got != want {
			t.Errorf("Risk(%d).String() = %q, want %q", int(risk), got, want)
		}
	}
	if got := Risk(99).String(); got != "unknown" {
		t.Errorf("an unknown Risk renders %q, want %q", got, "unknown")
	}
}

func TestAttachOrphans(t *testing.T) {
	events := FromReflog([]gitexec.ReflogEntry{
		{Index: 0, Operation: "reset", Hash: "newhead"},
		{Index: 1, Operation: "commit", Hash: "lostcommit"},
		{Index: 2, Operation: "commit (initial)", Hash: "base"},
	})

	AttachOrphans(events, []gitexec.LostCommit{{Hash: "lostcommit", Parents: []string{"base"}}})

	if got := events[0].Orphaned; len(got) != 1 || got[0] != "lostcommit" {
		t.Errorf("reset event Orphaned = %v, want [lostcommit]", got)
	}
	if events[1].Orphaned != nil {
		t.Errorf("commit event Orphaned = %v, want nil", events[1].Orphaned)
	}
	if events[2].Orphaned != nil {
		t.Errorf("oldest event Orphaned = %v, want nil", events[2].Orphaned)
	}
}

func TestAttachOrphansIgnoresUnorphanedPrevious(t *testing.T) {
	events := FromReflog([]gitexec.ReflogEntry{
		{Index: 0, Operation: "reset", Hash: "newhead"},
		{Index: 1, Operation: "commit", Hash: "stillreachable"},
	})

	AttachOrphans(events, []gitexec.LostCommit{{Hash: "somethingelse"}})
	if events[0].Orphaned != nil {
		t.Errorf("Orphaned = %v, want nil when previous value is not orphaned", events[0].Orphaned)
	}
}

func TestAttachOrphansGivesEachEventTheCommitsItLeftBehind(t *testing.T) {
	events := FromReflog([]gitexec.ReflogEntry{
		{Index: 0, Operation: "reset", Hash: "one"},
		{Index: 1, Operation: "reset", Hash: "three"},
		{Index: 2, Operation: "commit (amend)", Hash: "four-amended"},
		{Index: 3, Operation: "commit", Hash: "four"},
	})
	AttachOrphans(events, []gitexec.LostCommit{
		{Hash: "four-amended", Parents: []string{"three"}},
		{Hash: "four", Parents: []string{"three"}},
		{Hash: "three", Parents: []string{"two"}},
		{Hash: "two", Parents: []string{"one"}},
	})

	for i, want := range [][]string{{"three", "two"}, {"four-amended"}, {"four"}, nil} {
		if got := events[i].Orphaned; !slices.Equal(got, want) {
			t.Errorf("event %d left behind %v, want %v", i, got, want)
		}
	}
}

func TestFromReflogOnRealResetHard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}

	built := buildResetHard(t)

	runner := gitexec.New(built.Dir)
	entries, err := runner.Reflog(context.Background(), 0)
	if err != nil {
		t.Fatalf("Reflog: %v", err)
	}

	events := FromReflog(entries)
	if len(events) == 0 {
		t.Fatal("expected reflog events, got none")
	}
	if events[0].Kind != KindReset {
		t.Errorf("most recent event Kind = %v, want %v", events[0].Kind, KindReset)
	}
	if events[0].Risk != RiskRed {
		t.Errorf("most recent event Risk = %v, want %v", events[0].Risk, RiskRed)
	}

	scan, err := runner.LostCommits(context.Background())
	if err != nil {
		t.Fatalf("LostCommits: %v", err)
	}
	AttachOrphans(events, scan.Commits)

	lost := built.Anchors["lost"]
	if got := events[0].Orphaned; len(got) != 1 || got[0] != lost {
		t.Errorf("reset event Orphaned = %v, want [%s]", got, lost)
	}
}

func TestLoadWithHeadReturnsTheHeadTheEventsWereReadAgainst(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	git := gitexec.New(buildResetHard(t).Dir)

	head, events, err := LoadWithHead(context.Background(), git, 0)
	if err != nil {
		t.Fatalf("LoadWithHead: %v", err)
	}
	if len(events) == 0 || head.Hash != events[0].Entry.Hash || head.Branch != "main" {
		t.Errorf("head = %+v with %d events, want main at the newest event's commit", head, len(events))
	}
}

func TestLoadSurvivesAPrunedCommitTheReflogStillLists(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	built := buildResetHard(t)
	lost := built.Anchors["lost"]
	object := filepath.Join(built.Dir, ".git", "objects", lost[:2], lost[2:])
	if err := os.Chmod(object, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := os.Remove(object); err != nil {
		t.Fatalf("remove: %v", err)
	}

	events, err := Load(context.Background(), gitexec.New(built.Dir), 0)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(events) == 0 || len(events[0].Orphaned) != 0 {
		t.Errorf("events = %+v, want the reset without a recoverable commit", events)
	}
}

func TestLoadWithHeadOnAnEmptyRepository(t *testing.T) {

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", "main", dir).CombinedOutput(); err != nil { //nolint:gosec // G204: fixed "git" command with a test-created directory.
		t.Fatalf("git init: %v\n%s", err, out)
	}

	head, events, err := LoadWithHead(context.Background(), gitexec.New(dir), 0)
	if err != nil || len(events) != 0 || head != (gitexec.Head{Branch: "main"}) {
		t.Errorf("LoadWithHead on an empty repo = %+v, %d events, %v; want only the branch name and no error", head, len(events), err)
	}

}

func buildResetHard(t *testing.T) scenario.Built {
	t.Helper()
	for _, s := range scenario.All() {
		if s.Name != "reset-hard" {
			continue
		}
		built, err := s.Build(t.TempDir())
		if err != nil {
			t.Fatalf("build reset-hard: %v", err)
		}
		return built
	}
	t.Fatal("reset-hard scenario not found in registry")
	return scenario.Built{}
}

func TestLoadWithHeadKeepsTheHeadWhenTheReflogIsEmpty(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	git := gitexec.New(buildResetHard(t).Dir)
	if _, err := git.Mutate(context.Background(), "reflog", "expire", "--expire=now", "--all"); err != nil {
		t.Fatal(err)
	}

	head, events, err := LoadWithHead(context.Background(), git, 0)
	if err != nil {
		t.Fatalf("LoadWithHead: %v", err)
	}
	if len(events) != 0 || head.Hash == "" || head.Branch != "main" {
		t.Errorf("head = %+v with %d events, want main's commit even with no reflog", head, len(events))
	}
}
