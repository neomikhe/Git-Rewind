package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func screenText(m model) string {
	return ansi.Strip(m.View().Content)
}

func words(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func unspaced(s string) string {
	return strings.Join(strings.Fields(s), "")
}

func TestTheConfirmScreenNeverCutsAWarning(t *testing.T) {
	const command = "git reset --hard " + orphanHash
	warning := "Moves your branch back to the recovered commit, replacing the current state. Any uncommitted changes are discarded."

	for width := len(orphanHash) + 4; width <= 160; width++ {
		chosen := discardingRescue()
		chosen.plan.Warnings = []string{warning}
		m := atRescues(t, []rescue{chosen}, true)
		m = update(update(m, key("enter")), tea.WindowSizeMsg{Width: width, Height: 60})

		out := screenText(m)
		for _, want := range []string{warning, command, "They are NOT saved to the backup and would be lost."} {
			if !strings.Contains(words(out), want) {
				t.Errorf("width %d: the screen does not show %q\n---\n%s", width, want, out)
			}
		}
		for _, line := range strings.Split(out, "\n") {
			if lipgloss.Width(line) > width {
				t.Errorf("width %d: a line is %d columns wide: %q", width, lipgloss.Width(line), line)
			}
		}
	}
}

func TestWrappedTextKeepsItsIndentation(t *testing.T) {
	m := model{width: 30}
	got := m.fit(warnStyle.Render("  one two three four five six seven eight nine ten"))
	for _, line := range strings.Split(ansi.Strip(got), "\n") {
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			t.Errorf("line %q lost its two-column indentation", line)
		}
	}
}

func TestAShortWindowKeepsTheWarningsAndTheKeys(t *testing.T) {
	confirm := update(atRescues(t, []rescue{discardingRescue()}, true), key("enter"))
	for _, c := range []struct {
		height int
		want   string
	}{
		{8, "git reset --hard " + orphanHash},
		{5, "4 lines hidden: enlarge the window to apply the rescue"},
	} {
		out := screenText(update(confirm, tea.WindowSizeMsg{Width: 90, Height: c.height}))
		if got := strings.Count(out, "\n") + 1; got > c.height {
			t.Errorf("the screen has %d lines in a window of %d", got, c.height)
		}
		for _, want := range []string{c.want, "would be lost", "f: apply, discarding changes"} {
			if !strings.Contains(out, want) {
				t.Errorf("a window of %d lines hides %q\n---\n%s", c.height, want, out)
			}
		}
	}
}

func TestARescueIsNeverAppliedWhileItsCommandIsHidden(t *testing.T) {
	const command = "git reset --hard " + orphanHash
	for _, c := range []struct {
		name  string
		dirty bool
		key   string
	}{
		{"a clean tree", false, "y"},
		{"uncommitted changes", true, "f"},
	} {
		t.Run(c.name, func(t *testing.T) {
			confirm := update(atRescues(t, []rescue{discardingRescue()}, c.dirty), key("enter"))
			for _, width := range []int{40, 60, 80, 120} {
				applied := 0
				for height := 1; height <= 40; height++ {
					m := update(confirm, tea.WindowSizeMsg{Width: width, Height: height})
					out := screenText(m)
					if got := strings.Count(out, "\n") + 1; got > height {
						t.Fatalf("%dx%d: the screen has %d lines", width, height, got)
					}
					if _, cmd := m.Update(key(c.key)); cmd == nil {
						continue
					}
					applied++
					if !strings.Contains(unspaced(out), unspaced(command)) {
						t.Errorf("%dx%d: %q applies a command the screen does not show\n---\n%s", width, height, c.key, out)
					}
				}
				if applied == 0 {
					t.Errorf("width %d: %q never applies the rescue, however tall the window", width, c.key)
				}
			}
		})
	}
}

func TestTheSelectedEventStaysVisibleWhenTheFooterWraps(t *testing.T) {
	session := sampleSession()
	for len(session.Events) < 40 {
		session.Events = append(session.Events, session.Events[2])
	}
	for i := range session.Events {
		session.Events[i].Entry.Index = i
	}
	for _, width := range []int{24, 40, 60, 100} {
		m := update(newModel(session), tea.WindowSizeMsg{Width: width, Height: 16})
		for m.cursor < len(session.Events)-1 {
			out := screenText(m)
			if !strings.Contains(out, fmt.Sprintf("> HEAD@{%d}", m.cursor)) || !strings.Contains(out, "timeline") {
				t.Fatalf("width %d: the title or the selected event %d is missing\n---\n%s", width, m.cursor, out)
			}
			m = update(m, key("down"))
		}
	}
}

func TestTabsAndJoinedEmojiFitTheWindow(t *testing.T) {
	const developer = "\U0001F9D1\u200d\U0001F4BB"
	for width := 20; width <= 60; width++ {
		m := model{width: width}
		text := "  'On main: fix\tparser " + strings.Repeat(developer, 6) + "' " + orphanHash
		joined := ""
		for _, line := range m.wrap(text) {
			if displayWidth(line) > width {
				t.Errorf("width %d: a line takes %d columns: %q", width, displayWidth(line), line)
			}
			joined += strings.TrimSpace(ansi.Strip(line))
		}
		if !strings.Contains(joined, orphanHash) || strings.Count(joined, developer) != 6 {
			t.Errorf("width %d: the hash or an emoji was lost: %q", width, joined)
		}
		if row := m.clipRow(text); displayWidth(row) > width {
			t.Errorf("width %d: a clipped row takes %d columns: %q", width, displayWidth(row), row)
		}
	}
	if got := (model{width: 80}).fit("fix\tparser"); got != "fix"+tabAsSpaces+"parser" {
		t.Errorf("a tab is shown as %q, want spaces", got)
	}
}

func TestATimelineRowUsesOneLine(t *testing.T) {
	m := update(newModel(sampleSession()), tea.WindowSizeMsg{Width: 45, Height: 20})
	rows := strings.Split(screenText(m), "\n")[2:]
	if row := rows[0]; !strings.HasSuffix(row, ellipsis) || lipgloss.Width(row) > 45 {
		t.Errorf("a long row should end in an ellipsis within 45 columns, got %q", row)
	}
	if row := rows[1]; !strings.Contains(row, "HEAD@{1}") {
		t.Errorf("the second row should be the next event, got %q", row)
	}
}

func TestTheTimelineUsesTheAlternateScreen(t *testing.T) {
	if !newModel(sampleSession()).View().AltScreen {
		t.Error("the TUI must leave the user's scrollback untouched")
	}
}

func TestLoneDashesAreNeverPushedOutOfTheWindow(t *testing.T) {
	const command = "git stash store -m 'On feature/invoice-parser: wip - parse the totals - before the refactor of the tax module - do not merge - ask Ana first' " + orphanHash
	for width := 20; width <= 160; width++ {
		m := model{width: width}
		joined := ""
		for _, line := range m.wrap("  " + warnStyle.Render(command)) {
			if displayWidth(line) > width {
				t.Errorf("width %d: a line takes %d columns: %q", width, displayWidth(line), ansi.Strip(line))
			}
			joined += ansi.Strip(line)
		}
		if unspaced(joined) != unspaced(command) {
			t.Errorf("width %d: the wrapped command is %q", width, joined)
		}
	}
}
