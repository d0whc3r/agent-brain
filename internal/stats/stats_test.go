package stats

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d0whc3r/agent-brain/internal/premise"
)

var today = time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)

func newStore(t *testing.T) (string, *premise.Store) {
	t.Helper()
	root := t.TempDir()
	store, err := premise.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, store
}

func add(t *testing.T, store *premise.Store, id, status string) {
	t.Helper()
	p := premise.Premise{ID: id, Text: "Rule " + id, Strength: "always", Scope: "*", Repos: []string{"*"}, Status: status}
	if _, err := store.Add(p); err != nil {
		t.Fatal(err)
	}
}

func session(t *testing.T, root, name, text string) {
	t.Helper()
	dir := filepath.Join(root, "memory", "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func statsByID(t *testing.T, root string) map[string]Row {
	t.Helper()
	rows, err := PremiseStats(root, today, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Row{}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out
}

func TestPremiseStatsFlags(t *testing.T) {
	root, store := newStore(t)
	for _, id := range []string{"fresh", "old", "noisy", "unused"} {
		add(t, store, id, "")
	}
	session(t, root, "2026-01-01-repo-a.md", "---\ndate: 2026-01-01\napplied:\n  - old\n  - gone\nrejected:\n  - noisy\n---\n")
	session(t, root, "2026-10-01-repo-a.md", "---\ndate: 2026-10-01\napplied:\n  - fresh\nrejected:\n  - noisy\n---\n")
	byID := statsByID(t, root)
	want := Row{ID: "fresh", Status: "active", Applied: 1, Last: "2026-10-01"}
	if byID["fresh"] != want {
		t.Errorf("fresh = %+v", byID["fresh"])
	}
	for id, flag := range map[string]string{"old": "stale", "noisy": "noisy", "unused": "unused"} {
		if byID[id].Flag != flag {
			t.Errorf("%s flag = %q, want %q", id, byID[id].Flag, flag)
		}
	}
	if _, ok := byID["gone"]; ok {
		t.Error("gone has a row")
	}
}

func TestPremiseStatsHitsAndIdle(t *testing.T) {
	root, store := newStore(t)
	add(t, store, "useful", "")
	add(t, store, "idle", "")
	for i := 10; i < 20; i++ {
		hits := ""
		if i == 10 {
			hits = "hits:\n  - useful\n"
		}
		text := fmt.Sprintf("---\ndate: 2026-10-%d\napplied:\n  - useful\n  - idle\n%srejected: []\n---\n", i, hits)
		session(t, root, fmt.Sprintf("2026-10-%d-repo-a.md", i), text)
	}
	byID := statsByID(t, root)
	if r := byID["useful"]; r.Applied != 10 || r.Hits != 1 || r.Flag != "" {
		t.Errorf("useful = %+v", r)
	}
	if r := byID["idle"]; r.Hits != 0 || r.Flag != "idle" {
		t.Errorf("idle = %+v", r)
	}
}

func TestCandidateStatsReadyAndExpired(t *testing.T) {
	root, store := newStore(t)
	cases := map[string]struct {
		seen []string
		flag string
	}{
		"two-days":      {[]string{"2026-10-20 repo-a correction", "2026-10-22 repo-a correction"}, "ready"},
		"same-day":      {[]string{"2026-10-22 repo-a correction", "2026-10-22 repo-b correction"}, ""},
		"two-defects":   {[]string{"2026-10-20 repo-a defect", "2026-10-22 repo-a defect"}, ""},
		"three-defects": {[]string{"2026-10-20 repo-a defect", "2026-10-21 repo-a defect", "2026-10-22 repo-b defect"}, "ready"},
		"old":           {[]string{"2026-09-01 repo-a correction"}, "expired"},
		// Two corrections on one day and a defect on another day reach no threshold.
		"mixed": {[]string{"2026-10-21 repo-a correction", "2026-10-21 repo-b correction", "2026-10-22 repo-a defect"}, ""},
	}
	for id, c := range cases {
		add(t, store, id, "candidate")
		for _, entry := range c.seen {
			parts := strings.Split(entry, " ")
			if _, err := store.See(id, parts[0], parts[1], parts[2]); err != nil {
				t.Fatal(err)
			}
		}
	}
	byID := statsByID(t, root)
	if r := byID["two-days"]; r.Status != "candidate" || r.Seen != 2 || r.Last != "2026-10-22" {
		t.Errorf("two-days = %+v", r)
	}
	for id, c := range cases {
		if byID[id].Flag != c.flag {
			t.Errorf("%s flag = %q, want %q", id, byID[id].Flag, c.flag)
		}
	}
}

func TestStatsWarnsOnce(t *testing.T) {
	root, _ := newStore(t)
	if err := os.WriteFile(filepath.Join(root, "memory", "premises", "broken.md"), []byte("no frontmatter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	if _, err := PremiseStats(root, today, &warn); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(warn.String(), "\n"); n != 1 {
		t.Errorf("warnings = %q", warn.String())
	}
}

func TestStatsCountsScalarApplied(t *testing.T) {
	root, store := newStore(t)
	add(t, store, "single", "")
	session(t, root, "2026-10-01-repo-a.md", "---\ndate: 2026-10-01\napplied: single\n---\n")
	if r := statsByID(t, root)["single"]; r.Applied != 1 || r.Last != "2026-10-01" {
		t.Errorf("single = %+v", r)
	}
}
