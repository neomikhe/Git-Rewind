package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/neomikhe/git-rewind/core/gitexec"
	"github.com/neomikhe/git-rewind/core/i18n"
	"github.com/neomikhe/git-rewind/core/search"
	"github.com/neomikhe/git-rewind/core/timeline"
)

const (
	maxMatchLineLen = 100
	rescuePrefix    = "rescued/"
)

func runFind(args []string, dir string, stdout io.Writer, p *i18n.Printer) error {
	fs := quietFlags("find")
	messagesOnly := fs.Bool("messages", false, "")
	limit := fs.Int("limit", search.DefaultMaxCommits, "")
	asJSON := fs.Bool("json", false, "")

	words, err := searchWords(fs, args, p)
	if err != nil {
		return err
	}

	query := strings.TrimSpace(strings.Join(words, " "))
	if query == "" {
		return errors.New(p.T(i18n.FindNoQuery))
	}

	result, err := search.Find(context.Background(), gitexec.New(dir), query, search.Options{
		MessagesOnly: *messagesOnly,
		MaxCommits:   *limit,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, jsonFind{
			Schema:    jsonSchema,
			Command:   "find",
			Query:     result.Query,
			Orphans:   result.Orphans,
			Inspected: result.Inspected,
			Truncated: result.Truncated(),
			Damaged:   result.Damaged,
			Matches:   toJSONMatches(result.Matches),
		})
	}
	return flush(stdout, describeSearch(p, result))
}

func searchWords(fs *flag.FlagSet, args []string, p *i18n.Printer) ([]string, error) {
	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, flagError(p, err)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return words, nil
		}
		if followsTerminator(args, rest) {
			return append(words, rest...), nil
		}
		words = append(words, rest[0])
		args = rest[1:]
	}
}

func followsTerminator(args, rest []string) bool {
	i := len(args) - len(rest) - 1
	return i >= 0 && args[i] == "--"
}

func describeSearch(p *i18n.Printer, r search.Result) string {
	report := describeMatches(p, r)
	if r.Damaged {
		report += "\n" + p.T(i18n.RepositoryDamaged)
	}
	return report
}

func describeMatches(p *i18n.Printer, r search.Result) string {
	if len(r.Matches) == 0 {
		return nothingFound(p, r)
	}

	var b strings.Builder
	b.WriteString(p.T(i18n.FindHeading,
		r.Query,
		timeline.CommitCount(p, len(r.Matches)),
		timeline.CommitCount(p, r.Inspected)))

	for _, m := range r.Matches {
		b.WriteString("\n" + matchHeading(m) + "\n")
		if m.InMessage {
			b.WriteString(p.T(i18n.FindMessageMatches))
		}
		for _, hit := range m.InFiles {
			fmt.Fprintf(&b, "      %s:%d  %s\n", gitexec.Printable(hit.Path), hit.Line, clip(gitexec.Printable(strings.TrimSpace(hit.Text))))
		}
		b.WriteString(p.T(i18n.FindKeepWith, rescuePrefix+shortHash(m.Commit.Hash), m.Commit.Hash))
	}

	b.WriteString(p.T(i18n.FindOnlyAddsBranch))
	if r.Truncated() {
		b.WriteString(p.T(i18n.FindTruncated, r.Inspected, r.Orphans))
	}
	return b.String()
}

func nothingFound(p *i18n.Printer, r search.Result) string {
	if r.Orphans == 0 {
		return p.T(i18n.FindNoOrphans)
	}
	return p.T(i18n.FindNoMatch, r.Query, unreachableCount(p, r.Inspected))
}

func unreachableCount(p *i18n.Printer, n int) string {
	if n == 1 {
		return p.T(i18n.FindUnreachableSingular, n)
	}
	return p.T(i18n.FindUnreachablePlural, n)
}

func matchHeading(m search.Match) string {
	return fmt.Sprintf("  %s  %s  %s  %q",
		shortHash(m.Commit.Hash),
		m.Commit.When.Format("2006-01-02 15:04"),
		gitexec.Printable(m.Commit.Author),
		m.Commit.Subject)
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= maxMatchLineLen {
		return s
	}
	return string([]rune(s)[:maxMatchLineLen]) + "..."
}

func shortHash(hash string) string {
	if len(hash) > shortHashLen {
		return hash[:shortHashLen]
	}
	return hash
}
