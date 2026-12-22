package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/neomikhe/git-rewind/core/recipes"
)

func jsonShape(path string, value any) []string {
	switch v := value.(type) {
	case map[string]any:
		var lines []string
		for key, child := range v {
			lines = append(lines, jsonShape(path+"."+key, child)...)
		}
		return lines
	case []any:
		if len(v) == 0 {
			return []string{path + "[]"}
		}
		return jsonShape(path+"[]", v[0])
	case string:
		return []string{path + " string"}
	case float64:
		return []string{path + " number"}
	case bool:
		return []string{path + " bool"}
	default:
		return []string{path + " null"}
	}
}

func documentShape(t *testing.T, args []string, dir string) string {
	t.Helper()
	lines := jsonShape("", decode[map[string]any](t, args, dir))
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func emptyRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	hermeticGit(t, dir)("init", "-q", "-b", "main")
	return dir
}

const lastShape = `.applied bool
.backupBranch string
.command string
.commands[].args[] string
.commands[].explain string
.commands[].preview string
.discardsChanges bool
.dryRun bool
.rescue.name string
.rescue.title string
.schema number
.warnings[] string
.workingTreeClean bool`

const lastNothingShape = `.applied bool
.backupBranch string
.command string
.commands[]
.discardsChanges bool
.dryRun bool
.rescue null
.schema number
.warnings[]
.workingTreeClean bool`

const findShape = `.command string
.damaged bool
.inspected number
.matches[].author string
.matches[].files[].line number
.matches[].files[].path string
.matches[].files[].text string
.matches[].hash string
.matches[].inMessage bool
.matches[].keepCommand[] string
.matches[].shortHash string
.matches[].subject string
.matches[].time string
.orphanCommits number
.query string
.schema number
.truncated bool`

const findNothingShape = `.command string
.damaged bool
.inspected number
.matches[]
.orphanCommits number
.query string
.schema number
.truncated bool`

const explainShape = `.command string
.damaged bool
.head.branch string
.head.detached bool
.head.hash string
.lastEvent.description string
.lastEvent.hash string
.lastEvent.kind string
.lastEvent.orphaned[] string
.lastEvent.risk string
.lastEvent.time string
.rescue.name string
.rescue.title string
.schema number
.unreachableCommits number
.workingTree.changes number
.workingTree.clean bool`

const explainNothingShape = `.command string
.damaged bool
.head.branch string
.head.detached bool
.head.hash string
.lastEvent null
.rescue null
.schema number
.unreachableCommits number
.workingTree.changes number
.workingTree.clean bool`

func TestJSONSchemaOneNeverChangesShape(t *testing.T) {
	broken, _ := resetHardRepo(t)
	healthy := healthyRepo(t)
	empty := emptyRepo(t)

	cases := []struct {
		name string
		args []string
		dir  string
		want string
	}{
		{"last with a rescue", []string{"last", "--json"}, broken, lastShape},
		{"last on a healthy repository", []string{"last", "--json"}, healthy, lastNothingShape},
		{"last --yes on a healthy repository", []string{"last", "--yes", "--json"}, healthy, lastNothingShape},
		{"last on an empty repository", []string{"last", "--json"}, empty, lastNothingShape},
		{"find with a match", []string{"find", "two", "--json"}, broken, findShape},
		{"find without a match", []string{"find", "nothing-like-this", "--json"}, broken, findNothingShape},
		{"find on an empty repository", []string{"find", "two", "--json"}, empty, findNothingShape},
		{"explain", []string{"explain", "--json"}, broken, explainShape},
		{"explain on an empty repository", []string{"explain", "--json"}, empty, explainNothingShape},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := documentShape(t, c.args, c.dir); got != c.want {
				t.Errorf("shape changed\n--- got\n%s\n--- want\n%s", got, c.want)
			}
		})
	}
	if jsonSchema != 1 {
		t.Errorf("jsonSchema = %d; a new schema needs its own pinned shapes", jsonSchema)
	}
}

func TestNothingToUndoReportsTheRealWorkingTree(t *testing.T) {
	for name, build := range map[string]func(*testing.T) string{"healthy": healthyRepo, "empty": emptyRepo} {
		t.Run(name, func(t *testing.T) {
			dir := build(t)
			if !decode[jsonLast](t, []string{"last", "--json"}, dir).WorkingTreeClean {
				t.Error("last: workingTreeClean = false in a clean working tree")
			}
			if tree := decode[jsonExplain](t, []string{"explain", "--json"}, dir).WorkingTree; !tree.Clean || tree.Changes != 0 {
				t.Errorf("explain: workingTree = %+v in a clean working tree", tree)
			}

			if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if decode[jsonLast](t, []string{"last", "--json"}, dir).WorkingTreeClean {
				t.Error("last: workingTreeClean = true with an untracked file")
			}
			if tree := decode[jsonExplain](t, []string{"explain", "--json"}, dir).WorkingTree; tree.Clean || tree.Changes != 1 {
				t.Errorf("explain: workingTree = %+v with an untracked file", tree)
			}
		})
	}
}

func TestRescueNamesArePartOfTheContract(t *testing.T) {
	want := []string{
		"undo-amend",
		"recover-after-reset-hard",
		"restore-deleted-branch",
		"undo-merge",
		"undo-rebase",
		"restore-dropped-stash",
		"undo-last-commit",
		"undo-last-commit-hard",
	}
	registered := make(map[string]bool)
	for _, r := range recipes.All() {
		registered[r.Name()] = true
	}
	for _, name := range want {
		if !registered[name] {
			t.Errorf("rescue %q is gone; scripts match on rescue.name", name)
		}
	}
}

func TestPublishedFlagsAreAccepted(t *testing.T) {
	dir := healthyRepo(t)
	for _, args := range [][]string{
		{"last", "--yes", "--force", "--json"},
		{"find", "text", "--messages", "--limit", "5", "--json"},
		{"explain", "--json"},
		{"version"},
	} {
		var buf bytes.Buffer
		if err := run(args, dir, &buf); err != nil {
			t.Errorf("run %v: %v", args, err)
		}
	}
}

func TestAFlagMistakeLeavesStdoutEmpty(t *testing.T) {
	dir := healthyRepo(t)
	for _, args := range [][]string{
		{"last", "--json", "--nope"},
		{"find", "text", "--json", "--limit", "many"},
		{"explain", "--json", "--nope"},
		{"nope", "--json"},
		{"last", "HEAD~1", "--json"},
		{"last", "--json", "extra"},
		{"explain", "extra", "--json"},
		{"version", "extra"},
		{"version", "--nope"},
		{"find", "--json"},
	} {
		var buf bytes.Buffer
		if err := run(args, dir, &buf); err == nil {
			t.Errorf("run %v succeeded", args)
		}
		if buf.Len() != 0 {
			t.Errorf("run %v wrote to stdout, which must be a document or empty: %q", args, buf.String())
		}
	}
}

func TestACommandLineMistakePointsToTheHelp(t *testing.T) {
	dir := healthyRepo(t)
	for _, args := range [][]string{{"nope"}, {"last", "--nope"}, {"last", "extra"}, {"find", "text", "--limit", "many"}} {
		err := run(args, dir, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "git rewind -h") {
			t.Errorf("run %v: error %v does not point to the help", args, err)
		}
	}
}

func TestTheTimelineRefusesToOpenWithoutATerminal(t *testing.T) {
	dir := healthyRepo(t)
	file, err := os.Create(filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	var buf bytes.Buffer
	for name, stdout := range map[string]io.Writer{"a buffer": &buf, "a redirected file": file} {
		if err := run(nil, dir, stdout); err == nil || !strings.Contains(err.Error(), "needs a terminal") {
			t.Errorf("writing to %s: error = %v, want a pointer to the other commands", name, err)
		}
	}
	if written, err := file.Seek(0, io.SeekEnd); err != nil || written != 0 || buf.Len() != 0 {
		t.Errorf("stdout must stay empty, got %d and %d bytes (%v)", written, buf.Len(), err)
	}
}

func TestExplainAndLastAgreeWhenTheReflogIsEmpty(t *testing.T) {
	dir := healthyRepo(t)
	git := hermeticGit(t, dir)
	writeFile(t, dir, "f.txt", "second\n")
	git("commit", "-q", "-a", "-m", "second commit")
	git("reflog", "expire", "--expire=now", "--all")

	var buf bytes.Buffer
	if err := run([]string{"explain"}, dir, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "nothing in the reflog") {
		t.Errorf("explain does not describe the repository:\n%s", buf.String())
	}
	if strings.Contains(buf.String(), "interactively") {
		t.Errorf("explain recommends a timeline that has nothing to show:\n%s", buf.String())
	}

	var timeline bytes.Buffer
	if err := run(nil, dir, &timeline); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(timeline.String(), "the reflog is empty") {
		t.Errorf("the timeline does not say why it is empty: %q", timeline.String())
	}

	explained := decode[jsonExplain](t, []string{"explain", "--json"}, dir)
	offered := decode[jsonLast](t, []string{"last", "--json"}, dir)
	if explained.LastEvent != nil {
		t.Errorf("lastEvent = %+v with an empty reflog", explained.LastEvent)
	}
	if explained.Rescue == nil || offered.Rescue == nil || explained.Rescue.Name != offered.Rescue.Name {
		t.Fatalf("explain offers %+v and last offers %+v", explained.Rescue, offered.Rescue)
	}
	if !strings.Contains(buf.String(), explained.Rescue.Title) {
		t.Errorf("explain leaves out the rescue it reports in JSON, %q:\n%s", explained.Rescue.Title, buf.String())
	}
}

func TestHelpIsAnsweredEverywhere(t *testing.T) {
	dir := emptyRepo(t)
	common := []string{"last", "find", "explain", "version", "--yes", "--force", "--json", "--messages", "--limit", "200"}
	for lang, heading := range map[string]string{"en": "Usage:", "es": "Uso:"} {
		t.Setenv("GIT_REWIND_LANG", lang)
		mentions := append([]string{heading}, common...)
		for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}, {"last", "-h"}, {"find", "--help"}, {"find", "text", "-h"}, {"explain", "-h"}, {"version", "-h"}} {
			var buf bytes.Buffer
			if err := run(args, dir, &buf); err != nil {
				t.Errorf("%s: run %v: %v", lang, args, err)
			}
			for _, want := range mentions {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("%s: run %v does not mention %q:\n%s", lang, args, want, buf.String())
				}
			}
		}
	}
}

func TestExplainNamesTheBranchBeforeItsFirstCommit(t *testing.T) {
	dir := emptyRepo(t)
	writeFile(t, dir, "HEAD", "a file named like the ref\n")

	head := decode[jsonExplain](t, []string{"explain", "--json"}, dir).Head
	if want := (jsonHead{Branch: "main"}); head != want {
		t.Errorf("head = %+v, want %+v", head, want)
	}
}

func TestABareRepositoryHasNoWorkingTreeToReport(t *testing.T) {

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	hermeticGit(t, dir)("init", "-q", "--bare")

	for _, args := range [][]string{{"last", "--json"}, {"explain", "--json"}} {
		var buf bytes.Buffer
		if err := run(args, dir, &buf); err == nil {
			t.Errorf("run %v succeeded in a bare repository, which has no working tree to report", args)
		}
		if buf.Len() != 0 {
			t.Errorf("run %v wrote to stdout after failing: %q", args, buf.String())
		}
	}
	for _, args := range [][]string{{"last"}, {"explain"}} {
		var buf bytes.Buffer
		if err := run(args, dir, &buf); err != nil {
			t.Errorf("run %v: %v; with no history there is nothing to undo", args, err)
		}
	}
}
