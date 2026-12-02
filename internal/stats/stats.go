// Package stats counts how reviews apply each premise.
package stats

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/frontmatter"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premise"
)

const (
	// A premise with no use in this window is stale.
	staleDays = 90
	// A premise checked this many times with no finding is idle.
	idleChecks = 10
	// A candidate is ready for the user after this many repeats on at least readyDays distinct days.
	readyCorrections = 2
	readyDefects     = 3
	readyDays        = 2
	// A candidate with no repeat in this window expires.
	candidateDays = 30
)

// Row is the stats of one premise. Applied, Hits, and Rejected count for an active premise,
// and Seen for a candidate.
type Row struct {
	ID       string
	Status   string
	Applied  int
	Hits     int
	Rejected int
	Seen     int
	Last     string
	Flag     string
}

// Run prints id, status, applied, hits, rejected, seen, last date, and a flag.
// Active: unused (never applied), stale (not applied in 90 days), noisy (often rejected),
// or idle (applied 10 times or more with no hit). Candidate: ready (enough repeats) or expired.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("stats takes no arguments")
	}
	rows, err := PremiseStats(paths.Home(), time.Now(), stderr)
	if err != nil {
		return 2, err
	}
	for _, r := range rows {
		cells := []string{r.ID, r.Status, "-", "-", "-", strconv.Itoa(r.Seen)}
		if r.Status == "active" {
			cells = []string{r.ID, r.Status, strconv.Itoa(r.Applied), strconv.Itoa(r.Hits), strconv.Itoa(r.Rejected), "-"}
		}
		cells = append(cells, dash(r.Last), dash(r.Flag))
		fmt.Fprintln(stdout, strings.Join(cells, "\t"))
	}
	return 0, nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// PremiseStats counts, for each active premise, the reviews that applied it, the findings
// it produced (hits), and the findings the user rejected, from memory/sessions notes.
// It also measures each candidate from its seen list. Active rows come first, each group by id.
// warn gets one line for each note it skips.
func PremiseStats(root string, now time.Time, warn io.Writer) ([]Row, error) {
	store, err := premise.Open(root)
	if err != nil {
		return nil, err
	}
	store.Warn = warn
	all, err := store.List(premise.Filter{})
	if err != nil {
		return nil, err
	}
	active := []*Row{}
	byID := map[string]*Row{}
	for _, p := range all {
		if p.Status == "active" {
			row := &Row{ID: p.ID, Status: "active"}
			active = append(active, row)
			byID[p.ID] = row
		}
	}
	notes, err := sessionNotes(root, warn)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		countNote(byID, n)
	}
	rows := []Row{}
	for _, row := range active {
		row.Flag = activeFlag(*row, now)
		rows = append(rows, *row)
	}
	for _, p := range all {
		if p.Status == "candidate" {
			rows = append(rows, candidateRow(p, now))
		}
	}
	return rows, nil
}

type sessionNote struct {
	date     string
	applied  []string
	hits     []string
	rejected []string
}

// countNote adds one session note to the rows of the premises it names. The last date
// comes from the notes that applied the premise.
func countNote(byID map[string]*Row, n sessionNote) {
	for _, id := range n.applied {
		if row := byID[id]; row != nil {
			row.Applied++
			row.Last = max(row.Last, n.date)
		}
	}
	for _, id := range n.hits {
		if row := byID[id]; row != nil {
			row.Hits++
		}
	}
	for _, id := range n.rejected {
		if row := byID[id]; row != nil {
			row.Rejected++
		}
	}
}

func candidateRow(p premise.Premise, now time.Time) Row {
	days := []string{}
	byOrigin := map[string][]string{}
	for _, entry := range p.Seen {
		parts := strings.Split(entry, " ")
		days = append(days, parts[0])
		if len(parts) > 2 {
			byOrigin[parts[2]] = append(byOrigin[parts[2]], parts[0])
		}
	}
	last := ""
	if len(days) > 0 {
		last = slices.Max(days)
	}
	flag := ""
	switch {
	case last == "" || olderThan(last, now, candidateDays):
		flag = "expired"
	case reached(byOrigin["correction"], readyCorrections) || reached(byOrigin["defect"], readyDefects):
		flag = "ready"
	}
	return Row{ID: p.ID, Status: "candidate", Seen: len(p.Seen), Last: last, Flag: flag}
}

// reached tells whether the dates of one origin meet the count on readyDays distinct days.
func reached(dates []string, count int) bool {
	distinct := slices.Compact(slices.Sorted(slices.Values(dates)))
	return len(dates) >= count && len(distinct) >= readyDays
}

func activeFlag(r Row, now time.Time) string {
	switch {
	case r.Rejected >= 2 && r.Rejected >= r.Applied:
		return "noisy"
	case r.Last == "":
		return "unused"
	case olderThan(r.Last, now, staleDays):
		return "stale"
	case r.Applied >= idleChecks && r.Hits == 0:
		return "idle"
	}
	return ""
}

// olderThan tells whether date is more than days before now. A date that does not parse is
// never old, as a NaN date compares in the JS version.
func olderThan(date string, now time.Time, days int) bool {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		if t, err = time.Parse(time.RFC3339, date); err != nil {
			return false
		}
	}
	return now.Sub(t) > time.Duration(days)*24*time.Hour
}

func sessionNotes(root string, warn io.Writer) ([]sessionNote, error) {
	dir := filepath.Join(root, "memory", "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	notes := []sessionNote{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		fields := frontmatter.ReadFields(filepath.Join(dir, e.Name()), warn)
		notes = append(notes, sessionNote{
			date:     frontmatter.Scalar(fields["date"]),
			applied:  frontmatter.List(fields["applied"]),
			hits:     frontmatter.List(fields["hits"]),
			rejected: frontmatter.List(fields["rejected"]),
		})
	}
	return notes, nil
}
