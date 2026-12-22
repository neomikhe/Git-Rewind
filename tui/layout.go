package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/neomikhe/git-rewind/core/i18n"
)

const (
	ellipsis         = "…"
	tabAsSpaces      = "    "
	widestEmojiRatio = 4
)

func (m model) fit(content string) string {
	lines := m.layOut(content)
	if !m.overflows(lines) {
		return strings.Join(lines, "\n")
	}

	hidden := len(lines) - m.height + 1
	notice := i18n.TuiLinesHidden
	if m.screen == screenConfirm {
		notice = i18n.TuiLinesHiddenConfirm
	}
	lines = lines[hidden-1:]
	lines[0] = m.clipRow(warnStyle.Render(m.say(notice, hidden)))
	return strings.Join(lines, "\n")
}

func (m model) layOut(content string) []string {
	lines := m.wrap(content)
	if m.overflows(lines) {
		return withoutBlankLines(lines)
	}
	return lines
}

func (m model) overflows(lines []string) bool {
	return m.height > 0 && len(lines) > m.height
}

func (m model) wrap(content string) []string {
	lines := strings.Split(strings.ReplaceAll(content, "\t", tabAsSpaces), "\n")
	if m.width <= 0 {
		return lines
	}

	wrapped := make([]string, 0, len(lines))
	for _, line := range lines {
		if displayWidth(line) <= m.width {
			wrapped = append(wrapped, line)
			continue
		}
		indent := indentation(line, m.width)
		limit := narrowed(line, m.width-len(indent))
		body := ansi.Hardwrap(lipgloss.Wrap(line, limit, " "), limit, true)
		for i, part := range strings.Split(body, "\n") {
			if i > 0 {
				part = indent + part
			}
			wrapped = append(wrapped, part)
		}
	}
	return wrapped
}

func withoutBlankLines(lines []string) []string {
	var kept []string
	for _, line := range lines {
		if strings.TrimSpace(ansi.Strip(line)) != "" {
			kept = append(kept, line)
		}
	}
	return kept
}

func displayWidth(s string) int {
	return max(ansi.StringWidth(s), ansi.StringWidthWc(s))
}

func narrowed(s string, width int) int {
	uncertain := displayWidth(s) - ansi.StringWidth(s)
	return max(width-uncertain, width/widestEmojiRatio, 1)
}

func indentation(line string, width int) string {
	plain := ansi.Strip(line)
	indent := plain[:len(plain)-len(strings.TrimLeft(plain, " "))]
	if len(indent) > width/2 {
		return ""
	}
	return indent
}

func (m model) clipRow(row string) string {
	row = strings.ReplaceAll(row, "\t", tabAsSpaces)
	if m.width <= 0 || displayWidth(row) <= m.width {
		return row
	}
	return ansi.Truncate(row, narrowed(row, m.width), ellipsis)
}
