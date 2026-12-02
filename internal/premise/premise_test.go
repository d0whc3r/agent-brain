package premise

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func openStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	store.Warn = &bytes.Buffer{}
	return store, root
}

func mustAdd(t *testing.T, store *Store, p Premise) Premise {
	t.Helper()
	added, err := store.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ids(premises []Premise) []string {
	out := []string{}
	for _, p := range premises {
		out = append(out, p.ID)
	}
	return out
}

func wantErr(t *testing.T, err error, pattern string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error matching %q, got nil", pattern)
	}
	if !regexp.MustCompile(pattern).MatchString(err.Error()) {
		t.Fatalf("want error matching %q, got %q", pattern, err)
	}
}

func ptr(s string) *string { return &s }

var everywhere = Premise{Strength: "always", Scope: "*", Repos: []string{"*"}}

func rule(id, text string) Premise {
	p := everywhere
	p.ID, p.Text = id, text
	return p
}

func TestAddAndList(t *testing.T) {
	store, root := openStore(t)
	added := mustAdd(t, store, Premise{Text: "New RPC lands in service-a", Strength: "always", Scope: "*", Repos: []string{"repo-a"}, Status: "active"})
	if added.ID != "new-rpc-lands-in-service-a" {
		t.Fatalf("id = %q", added.ID)
	}
	writeFile(t, filepath.Join(root, "memory", "premises", ".gitkeep"), "")
	got, err := store.List(Filter{Status: "active"})
	if err != nil || len(got) != 1 || got[0].Text != "New RPC lands in service-a" {
		t.Fatalf("list = %v, %v", got, err)
	}
}

func TestDeleteMovesAndHides(t *testing.T) {
	store, root := openStore(t)
	added := mustAdd(t, store, Premise{Text: "New RPC lands in service-a", Strength: "always", Scope: "*", Repos: []string{"repo-a"}})
	deleted, err := store.Delete(added.ID)
	if err != nil || deleted.Text != "New RPC lands in service-a" {
		t.Fatalf("delete = %v, %v", deleted, err)
	}
	if got, _ := store.List(Filter{Status: "active"}); len(got) != 0 {
		t.Fatalf("list = %v", got)
	}
	dropped := readFile(t, filepath.Join(root, "memory", "dropped", added.ID+".md"))
	if !strings.Contains(dropped, "\nstatus: dropped\n") {
		t.Fatalf("dropped = %q", dropped)
	}
	if _, err := os.Stat(filepath.Join(root, "memory", "premises", added.ID+".md")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat = %v", err)
	}
}

func TestListRepoFilter(t *testing.T) {
	store, _ := openStore(t)
	mustAdd(t, store, rule("all-repos", "Applies to every repo"))
	mustAdd(t, store, Premise{ID: "cluster-only", Text: "New RPC lands in service-a", Strength: "always", Scope: "*", Repos: []string{"repo-a"}})
	got, _ := store.List(Filter{Repo: "repo-b", Status: "active"})
	if !slices.Equal(ids(got), []string{"all-repos"}) || !slices.Equal(got[0].Repos, []string{"*"}) {
		t.Fatalf("list = %v", got)
	}
}

func TestRejectPathID(t *testing.T) {
	store, root := openStore(t)
	for _, id := range []string{"../dropped", "foo/bar"} {
		p := rule(id, "Path escape")
		p.Strength = "never"
		if _, err := store.Add(p); err == nil {
			t.Fatalf("add %q succeeded", id)
		}
	}
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
}

func TestRejectSecretText(t *testing.T) {
	store, root := openStore(t)
	for _, text := range []string{
		"api_key=abcdefghij123456",
		"-----BEGIN PRIVATE KEY-----",
		"use ghp_abcdefgh1234 here",
		"use github_pat_abcdefgh1234 here",
		"use gho_abcdefgh1234 here",
		"use sk-abcdefgh1234abcdefgh1234 here",
		"use sk-ant-api03-abcdefgh1234abcd here",
		"use xoxb-abcdefgh1234 here",
		"use AKIAABCDEFGHIJKLMNOP here",
		"password: hunter2hunter2",
	} {
		_, err := store.Add(rule("", text))
		wantErr(t, err, "secret")
	}
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
}

func TestSearch(t *testing.T) {
	store, _ := openStore(t)
	mustAdd(t, store, Premise{Text: "New RPC lands in Service-A", Strength: "always", Scope: "*", Repos: []string{"repo-a"}})
	mustAdd(t, store, Premise{Text: "Keep handlers small", Strength: "prefer", Scope: "*", Repos: []string{"*"}})
	got, _ := store.Search("service-a", Filter{})
	if len(got) != 1 || got[0].Text != "New RPC lands in Service-A" {
		t.Fatalf("search = %v", got)
	}
}

func TestSearchScopeStatusAndID(t *testing.T) {
	store, root := openStore(t)
	writeFile(t, filepath.Join(root, "brain.config.json"), `{"scopes":{"personal":{},"work":{}}}`)
	for _, r := range []struct{ id, scope, repo, status string }{
		{"global-rule", "*", "*", "active"},
		{"personal-rule", "personal", "same-name", "active"},
		{"work-rule", "work", "same-name", "active"},
		{"other-rule", "personal", "other-repo", "active"},
		{"maybe-rule", "personal", "same-name", "candidate"},
	} {
		mustAdd(t, store, Premise{ID: r.id, Text: "Review before publishing", Strength: "always", Scope: r.scope, Repos: []string{r.repo}, Status: r.status})
	}
	search := func(query string, f Filter) []string {
		got, err := store.Search(query, f)
		if err != nil {
			t.Fatal(err)
		}
		return ids(got)
	}
	personal := ptr("personal")
	cases := []struct {
		query string
		f     Filter
		want  []string
	}{
		{"REVIEW", Filter{Repo: "same-name", Scope: personal}, []string{"global-rule", "maybe-rule", "personal-rule"}},
		{"Review", Filter{Repo: "same-name", Scope: personal, Status: "active"}, []string{"global-rule", "personal-rule"}},
		{"Review", Filter{Repo: "same-name", Scope: personal, Status: "candidate"}, []string{"maybe-rule"}},
		{"Review", Filter{Repo: "same-name", Scope: ptr("")}, []string{"global-rule"}},
		{"PERSONAL-RULE", Filter{}, []string{"personal-rule"}},
	}
	for _, c := range cases {
		if got := search(c.query, c.f); !slices.Equal(got, c.want) {
			t.Errorf("search %q %+v = %v, want %v", c.query, c.f, got, c.want)
		}
	}
	if got := search("Review", Filter{}); len(got) != 5 {
		t.Fatalf("search all = %v", got)
	}
}

func TestAddCollision(t *testing.T) {
	store, _ := openStore(t)
	first := Premise{Text: "New RPC lands in service-a", Strength: "always", Scope: "*", Repos: []string{"repo-a"}}
	mustAdd(t, store, first)
	if _, err := store.Add(first); err == nil {
		t.Fatal("second add succeeded")
	}
	if got, _ := store.List(Filter{Status: "active"}); len(got) != 1 {
		t.Fatalf("list = %v", got)
	}
}

func TestConcurrentAddKeepsOneRule(t *testing.T) {
	store, root := openStore(t)
	var wg sync.WaitGroup
	results := make([]error, 8)
	winners := make([]Premise, 8)
	for i := range 8 {
		wg.Go(func() {
			other, err := Open(root)
			if err != nil {
				results[i] = err
				return
			}
			winners[i], results[i] = other.Add(rule("shared-rule", "Rule from writer "+string(rune('0'+i))))
		})
	}
	wg.Wait()
	var winner Premise
	n := 0
	for i, err := range results {
		if err == nil {
			n++
			winner = winners[i]
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			t.Fatalf("error = %v", err)
		}
	}
	if n != 1 {
		t.Fatalf("winners = %d", n)
	}
	got, _ := store.Get("shared-rule")
	if got.Text != winner.Text || countFiles(t, root) != 1 {
		t.Fatalf("got %v, want %v", got, winner)
	}
}

func TestUpdateKeepsID(t *testing.T) {
	store, root := openStore(t)
	mustAdd(t, store, rule("keep-id", "Old text"))
	updated, err := store.Update("keep-id", Changes{Text: ptr("New text"), Strength: ptr("never"), Scope: ptr("*"), Repos: []string{"repo-b"}, Status: ptr("active"), Source: ptr("memory/decisions/note.md")})
	if err != nil || updated.ID != "keep-id" || updated.Text != "New text" {
		t.Fatalf("update = %v, %v", updated, err)
	}
	got, _ := store.Get("keep-id")
	if got.ID != "keep-id" || got.Text != "New text" || got.Strength != "never" {
		t.Fatalf("get = %v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "memory", "premises", "other-id.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestListSkipsForeignNotes(t *testing.T) {
	store, root := openStore(t)
	mustAdd(t, store, rule("kept", "Kept rule"))
	dir := filepath.Join(root, "memory", "premises")
	writeFile(t, filepath.Join(dir, "Untitled.md"), "")
	writeFile(t, filepath.Join(dir, "broken.md"), "no frontmatter\n")
	writeFile(t, filepath.Join(dir, "tagged.md"), "---\nid: tagged\ntext: Tagged rule\nstrength: never\nscope: \"*\"\ntags:\n  - review\nrepos:\n  - \"*\"\nstatus: active\n---\n")
	warn := &bytes.Buffer{}
	store.Warn = warn
	got, _ := store.List(Filter{Status: "active"})
	if !slices.Equal(ids(got), []string{"kept", "tagged"}) || !slices.Equal(got[1].Repos, []string{"*"}) {
		t.Fatalf("list = %v", got)
	}
	lines := strings.Split(strings.TrimSpace(warn.String()), "\n")
	slices.Sort(lines)
	want := []string{"skip Untitled.md: invalid id \"Untitled\"", "skip broken.md: missing frontmatter"}
	if !slices.Equal(lines, want) {
		t.Fatalf("warnings = %q", lines)
	}
}

func TestListSkipsInvalidPremises(t *testing.T) {
	store, root := openStore(t)
	mustAdd(t, store, rule("kept", "Kept rule"))
	dir := filepath.Join(root, "memory", "premises")
	valid := readFile(t, filepath.Join(dir, "kept.md"))
	writeFile(t, filepath.Join(dir, "capital.md"), strings.Replace(valid, "status: active", "status: Active", 1))
	writeFile(t, filepath.Join(dir, "singular.md"), strings.Replace(valid, "repos:", "repo:", 1))
	warn := &bytes.Buffer{}
	store.Warn = warn
	got, _ := store.List(Filter{})
	if !slices.Equal(ids(got), []string{"kept"}) {
		t.Fatalf("list = %v", got)
	}
	capital := `status must be active or candidate, not "Active". Use delete to drop a premise`
	singular := `repos must contain at least one repo name. Use "*" for every repo`
	if warn.String() != "skip capital.md: "+capital+"\nskip singular.md: "+singular+"\n" {
		t.Fatalf("warnings = %q", warn)
	}
	premises, problems, _ := store.Scan()
	want := []Problem{{File: "capital.md", Reason: capital}, {File: "singular.md", Reason: singular}}
	if !slices.Equal(ids(premises), []string{"kept"}) || !slices.Equal(problems, want) {
		t.Fatalf("scan = %v %v", premises, problems)
	}
}

func TestRejectEmptyText(t *testing.T) {
	store, root := openStore(t)
	_, err := store.Add(rule("blank", "  "))
	wantErr(t, err, "text")
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
	mustAdd(t, store, rule("kept", "Kept rule"))
	dir := filepath.Join(root, "memory", "premises")
	writeFile(t, filepath.Join(dir, "empty.md"), strings.Replace(readFile(t, filepath.Join(dir, "kept.md")), "Kept rule", "", 1))
	premises, problems, _ := store.Scan()
	if !slices.Equal(ids(premises), []string{"kept"}) || !slices.Equal(problems, []Problem{{File: "empty.md", Reason: "text must be one sentence, not empty"}}) {
		t.Fatalf("scan = %v %v", premises, problems)
	}
}

func TestRejectBadStrengthAndStatus(t *testing.T) {
	store, root := openStore(t)
	_, err := store.Add(Premise{Text: "Maybe rule", Strength: "maybe", Repos: []string{"*"}})
	wantErr(t, err, "strength")
	p := rule("", "Gone rule")
	p.Status = "dropped"
	_, err = store.Add(p)
	wantErr(t, err, "status")
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
}

func TestRejectSourceOutsideBrain(t *testing.T) {
	store, root := openStore(t)
	for _, source := range []string{"~/.claude/projects/x/memory/a.md", "/abs/a.md", "../a.md", "engram #12", "skills/x/SKILL.md@abc"} {
		p := rule("", "Rule")
		p.Source = source
		_, err := store.Add(p)
		wantErr(t, err, "source")
	}
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
	p := rule("", "Rule")
	p.Source = "memory/decisions/note.md"
	mustAdd(t, store, p)
}

func TestUpdateKeepsOmittedFields(t *testing.T) {
	store, _ := openStore(t)
	mustAdd(t, store, Premise{ID: "keep-fields", Text: "Old text", Strength: "always", Scope: "*", Repos: []string{"repo-b"}, Source: "memory/decisions/note.md"})
	if _, err := store.Update("keep-fields", Changes{Text: ptr("New text")}); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Get("keep-fields")
	if got.Text != "New text" || got.Strength != "always" || !slices.Equal(got.Repos, []string{"repo-b"}) || got.Source != "memory/decisions/note.md" {
		t.Fatalf("get = %v", got)
	}
	_, err := store.Update("keep-fields", Changes{Strength: ptr("maybe")})
	wantErr(t, err, "strength")
}

func TestUpdateAndDeleteKeepNotes(t *testing.T) {
	store, root := openStore(t)
	mustAdd(t, store, Premise{ID: "annotated", Text: "Old rule", Strength: "always", Scope: "*", Repos: []string{"repo-a", "repo-b"}})
	path := filepath.Join(root, "memory", "premises", "annotated.md")
	original := strings.Replace(readFile(t, path), "strength: always",
		"# Keep this metadata\ntags:\n  - review\nevidence:\n  text: Supporting evidence\n  scope: unrelated-metadata\nstrength: always", 1)
	original = strings.ReplaceAll(original+"\n# Context\n\nKeep this explanation.\n\n---\nstatus: body text\n", "\n", "\r\n")
	writeFile(t, path, original)

	if _, err := store.Update("annotated", Changes{Text: ptr("New rule")}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != strings.Replace(original, "Old rule", "New rule", 1) {
		t.Fatalf("note = %q", got)
	}
	got, _ := store.Get("annotated")
	if got.Text != "New rule" || got.Scope != "*" || got.Body != "# Context\n\nKeep this explanation.\n\n---\nstatus: body text" {
		t.Fatalf("get = %+v", got)
	}
	if _, err := store.Update("annotated", Changes{Repos: []string{"repo-c"}}); err != nil {
		t.Fatal(err)
	}
	expected := strings.Replace(strings.Replace(original, "Old rule", "New rule", 1), "  - repo-a\r\n  - repo-b", "  - repo-c", 1)
	if got := readFile(t, path); got != expected {
		t.Fatalf("note = %q", got)
	}
	if _, err := store.Delete("annotated"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(root, "memory", "dropped", "annotated.md")); got != strings.Replace(expected, "status: active", "status: dropped", 1) {
		t.Fatalf("dropped = %q", got)
	}
}

func TestDeleteKeepsEarlierArchive(t *testing.T) {
	store, root := openStore(t)
	mustAdd(t, store, rule("reused", "Original rule"))
	if _, err := store.Delete("reused"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "memory", "dropped", "reused.md")
	archive := readFile(t, path)
	p := rule("reused", "Replacement rule")
	p.Strength = "never"
	mustAdd(t, store, p)
	if _, err := store.Delete("reused"); err != nil {
		t.Fatal(err)
	}
	if readFile(t, path) != archive {
		t.Fatal("first archive changed")
	}
	if _, err := store.Get("reused"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("get = %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "memory", "dropped"))
	if len(entries) != 2 {
		t.Fatalf("archives = %v", entries)
	}
	for _, e := range entries {
		if e.Name() != "reused.md" && !strings.Contains(readFile(t, filepath.Join(root, "memory", "dropped", e.Name())), "text: Replacement rule") {
			t.Fatalf("replacement archive %s", e.Name())
		}
	}
}

func TestRequireRepoScope(t *testing.T) {
	store, root := openStore(t)
	for _, repos := range [][]string{nil, {}, {""}, {"  "}} {
		p := rule("scoped", "Rule")
		p.Repos = repos
		_, err := store.Add(p)
		wantErr(t, err, "repos")
	}
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
	mustAdd(t, store, rule("scoped", "Rule"))
	_, err := store.Update("scoped", Changes{Repos: []string{}})
	wantErr(t, err, "repos")
	if got, _ := store.List(Filter{Repo: "repo-a", Status: "active"}); len(got) != 1 {
		t.Fatalf("list = %v", got)
	}
}

func TestCandidateHiddenUntilPromoted(t *testing.T) {
	store, _ := openStore(t)
	p := rule("maybe-rule", "Maybe rule")
	p.Status = "candidate"
	mustAdd(t, store, p)
	if got, _ := store.List(Filter{Status: "active"}); len(got) != 0 {
		t.Fatalf("active = %v", got)
	}
	if got, _ := store.List(Filter{Status: "candidate"}); !slices.Equal(ids(got), []string{"maybe-rule"}) {
		t.Fatalf("candidates = %v", got)
	}
	if _, err := store.See("maybe-rule", "2026-10-20", "repo-a", "correction"); err != nil {
		t.Fatal(err)
	}
	seen, err := store.See("maybe-rule", "2026-10-24", "repo-b", "correction")
	if err != nil || len(seen.Seen) != 2 {
		t.Fatalf("see = %v, %v", seen, err)
	}
	got, _ := store.Get("maybe-rule")
	if !slices.Equal(got.Seen, []string{"2026-10-20 repo-a correction", "2026-10-24 repo-b correction"}) {
		t.Fatalf("seen = %v", got.Seen)
	}
	for _, c := range []struct{ date, origin, pattern string }{
		{"yesterday", "correction", "seen"},
		{"2026-10-20", "guess", "seen"},
		{"2026-13-01", "correction", "real date"},
		{"2026-02-30", "correction", "real date"},
	} {
		_, err := store.See("maybe-rule", c.date, "repo-a", c.origin)
		wantErr(t, err, c.pattern)
	}
	if _, err := store.Update("maybe-rule", Changes{Status: ptr("active")}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.List(Filter{Status: "active"}); !slices.Equal(ids(got), []string{"maybe-rule"}) {
		t.Fatalf("active = %v", got)
	}
	if got, _ := store.Get("maybe-rule"); len(got.Seen) != 2 {
		t.Fatalf("seen = %v", got.Seen)
	}
}

func TestActivePremiseHasNoSeenField(t *testing.T) {
	store, root := openStore(t)
	p := rule("plain", "Plain rule")
	p.Strength = "never"
	mustAdd(t, store, p)
	if strings.Contains(readFile(t, filepath.Join(root, "memory", "premises", "plain.md")), "seen") {
		t.Fatal("note has seen")
	}
}

func TestScopeMustExistInConfig(t *testing.T) {
	store, root := openStore(t)
	config := filepath.Join(root, "brain.config.json")
	writeFile(t, config, `{"scopes":{"personal":{}}}`)
	p := Premise{ID: "known-scope", Text: "Scoped rule", Strength: "always", Scope: "unknown", Repos: []string{"repo-a"}}
	_, err := store.Add(p)
	wantErr(t, err, "scope")
	p.Scope = "personal"
	mustAdd(t, store, p)
	path := filepath.Join(root, "memory", "premises", "known-scope.md")
	original := readFile(t, path)
	_, err = store.Update(p.ID, Changes{Scope: ptr("unknown")})
	wantErr(t, err, "scope")
	if readFile(t, path) != original {
		t.Fatal("note changed")
	}
	writeFile(t, config, `{"scopes":{"personal":{},"work":{}}}`)
	if got, err := store.Update(p.ID, Changes{Scope: ptr("work")}); err != nil || got.Scope != "work" {
		t.Fatalf("update = %v, %v", got, err)
	}
}

func TestSearchFindsCandidates(t *testing.T) {
	store, _ := openStore(t)
	p := rule("maybe-scope", "Scope update RPCs by account")
	p.Status = "candidate"
	mustAdd(t, store, p)
	if got, _ := store.Search("account", Filter{}); !slices.Equal(ids(got), []string{"maybe-scope"}) {
		t.Fatalf("search = %v", got)
	}
}

func TestBrokenConfigFailsLoudly(t *testing.T) {
	store, root := openStore(t)
	mustAdd(t, store, rule("kept", "Kept rule"))
	writeFile(t, filepath.Join(root, "brain.config.json"), "{ not json")
	_, err := store.List(Filter{Status: "active"})
	wantErr(t, err, `^brain\.config\.json: `)
	_, _, err = store.Scan()
	wantErr(t, err, `^brain\.config\.json: `)
	_, err = store.Add(rule("other", "Other rule"))
	wantErr(t, err, `brain\.config\.json: `)
}

func TestPremiseRejectsNewlineInText(t *testing.T) {
	store, root := openStore(t)
	for _, text := range []string{"First line\nsecond line", "First line\rsecond line", "A B", "A B", "A\u0085B"} {
		_, err := store.Add(rule("multi", text))
		wantErr(t, err, "one line")
	}
	if n := countFiles(t, root); n != 0 {
		t.Fatalf("files = %d", n)
	}
	mustAdd(t, store, rule("single", "One line"))
	_, err := store.Update("single", Changes{Text: ptr("Two\nlines")})
	wantErr(t, err, "one line")
}

func TestDeleteRemovesUnparsableNote(t *testing.T) {
	store, root := openStore(t)
	premises := filepath.Join(root, "memory", "premises")
	dropped := filepath.Join(root, "memory", "dropped")
	writeFile(t, filepath.Join(premises, "broken.md"), "no frontmatter\n")
	writeFile(t, filepath.Join(premises, "bad-yaml.md"), "---\na: b: c\n---\n")
	writeFile(t, filepath.Join(premises, "Untitled.md"), "")
	if got, err := store.Delete("broken"); err != nil || got != nil {
		t.Fatalf("delete broken = %v, %v", got, err)
	}
	for _, id := range []string{"bad-yaml", "Untitled.md"} {
		if _, err := store.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"broken.md": "no frontmatter\n", "bad-yaml.md": "---\na: b: c\n---\n", "Untitled.md": ""} {
		if got := readFile(t, filepath.Join(dropped, name)); got != want {
			t.Fatalf("%s = %q", name, got)
		}
	}
	if entries, _ := os.ReadDir(premises); len(entries) != 0 {
		t.Fatalf("premises = %v", entries)
	}
	for _, name := range []string{"../brain.config.json", "..", "missing.md", "sub/x.md", "notes.txt"} {
		if _, err := store.Delete(name); err == nil {
			t.Fatalf("delete %q succeeded", name)
		}
	}
}

func TestDuplicateAddExplainsUpdate(t *testing.T) {
	store, _ := openStore(t)
	mustAdd(t, store, rule("twice", "Twice rule"))
	_, err := store.Add(rule("twice", "Twice rule"))
	if !errors.Is(err, fs.ErrExist) || err.Error() != `premise "twice" exists. Use update, or pass --id` {
		t.Fatalf("err = %v", err)
	}
}

func TestSeenUsesLocalDate(t *testing.T) {
	store, _ := openStore(t)
	mustAdd(t, store, rule("seen-rule", "Seen rule"))
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Skip(err)
	}
	// 03:00 UTC on 2026-12-02 is still 2026-12-01 in Los Angeles.
	t.Cleanup(func() { now = time.Now })
	now = func() time.Time { return time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC).In(la) }
	if _, err := store.See("seen-rule", "", "repo-a", "correction"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Get("seen-rule"); !slices.Equal(got.Seen, []string{"2026-12-01 repo-a correction"}) {
		t.Fatalf("seen = %v", got.Seen)
	}
}

func TestCheckDropsTrailingColon(t *testing.T) {
	store, root := openStore(t)
	writeFile(t, filepath.Join(root, "memory", "premises", "bad-yaml.md"), "---\na: b: c\n---\n")
	_, problems, _ := store.Scan()
	if len(problems) != 1 || problems[0].File != "bad-yaml.md" || strings.HasSuffix(problems[0].Reason, ":") || strings.Contains(problems[0].Reason, "\n") {
		t.Fatalf("problems = %v", problems)
	}
}

func TestListRejectsUnknownScope(t *testing.T) {
	store, _ := openStore(t)
	_, err := store.List(Filter{Scope: ptr("nope"), Status: "active"})
	if err == nil || err.Error() != `unknown scope "nope"` {
		t.Fatalf("err = %v", err)
	}
	for _, s := range []*string{ptr("*"), ptr(""), nil} {
		if got, err := store.List(Filter{Scope: s, Status: "active"}); err != nil || len(got) != 0 {
			t.Fatalf("list = %v, %v", got, err)
		}
	}
}

func TestSecretCheckAllowsPlainWords(t *testing.T) {
	store, _ := openStore(t)
	for _, text := range []string{"Pin sk-learn-version in requirements", "Never print the password: mask it"} {
		mustAdd(t, store, rule("", text))
	}
	if got, _ := store.List(Filter{Status: "active"}); len(got) != 2 {
		t.Fatalf("list = %v", got)
	}
}

func TestPremiseRefusesSymlink(t *testing.T) {
	store, root := openStore(t)
	target := filepath.Join(t.TempDir(), "target.md")
	writeFile(t, target, "---\ntext: Outside\nstrength: always\nscope: \"*\"\nrepos: [\"*\"]\nstatus: active\n---\n")
	if err := os.Symlink(target, filepath.Join(root, "memory", "premises", "linked.md")); err != nil {
		t.Fatal(err)
	}
	premises, problems, _ := store.Scan()
	if len(premises) != 0 || len(problems) != 1 || !strings.Contains(problems[0].Reason, "symbolic link") {
		t.Fatalf("scan = %v %v", premises, problems)
	}
	_, err := store.Get("linked")
	wantErr(t, err, "symbolic link")
	_, err = store.Delete("linked")
	wantErr(t, err, "symbolic link")
	if entries, _ := os.ReadDir(filepath.Join(root, "memory", "dropped")); len(entries) != 0 {
		t.Fatalf("dropped = %v", entries)
	}
	if readFile(t, target) == "" {
		t.Fatal("target emptied")
	}
}

func TestParallelSeeKeepsAll(t *testing.T) {
	store, _ := openStore(t)
	p := rule("busy", "Busy rule")
	p.Status = "candidate"
	mustAdd(t, store, p)
	var wg sync.WaitGroup
	for _, repo := range []string{"a", "b", "c", "d", "e"} {
		wg.Go(func() {
			if _, err := store.See("busy", "2026-10-20", repo, "defect"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, _ := store.Get("busy"); len(got.Seen) != 5 {
		t.Fatalf("seen = %v", got.Seen)
	}
}

func TestSlugFromText(t *testing.T) {
	store, _ := openStore(t)
	if got := mustAdd(t, store, rule("", "No añadas cosas")); got.ID != "no-anadas-cosas" {
		t.Fatalf("id = %q", got.ID)
	}
	if got := mustAdd(t, store, rule("", strings.Repeat("word ", 40)+"end")); len(got.ID) > 80 {
		t.Fatalf("id = %q", got.ID)
	}
	_, err := store.Add(rule("", "¿¡!?"))
	if err == nil || err.Error() != "cannot make an id from the text. Pass --id" {
		t.Fatalf("err = %v", err)
	}
}

// The expected notes come from the JS formatPremise (lib/frontmatter.mjs) for the same input.
func TestFormatMatchesJS(t *testing.T) {
	head := "---\nid: x\ntext: "
	tail := "\nstrength: always\nscope: \"*\"\nrepos:\n  - \"*\"\nstatus: active\nsource: \"\"\n---\n"
	cases := map[string]string{
		"Plain rule":                 "Plain rule",
		"Use a: b here":              `"Use a: b here"`,
		"Ends with colon:":           `"Ends with colon:"`,
		"has # hash":                 `"has # hash"`,
		"has#nohash":                 "has#nohash",
		`"starts quoted" rule`:       `'"starts quoted" rule'`,
		"it's fine":                  "it's fine",
		`mix "a" and 'b'`:            `mix "a" and 'b'`,
		"- dash start":               `"- dash start"`,
		"-dash":                      "-dash",
		"true":                       `"true"`,
		"123":                        `"123"`,
		"null":                       `"null"`,
		"2026-10-24":                 "2026-10-24",
		"@at":                        `"@at"`,
		`back\slash`:                 `back\slash`,
		"tab\there":                  "tab\there",
		"? q":                        `"? q"`,
		"[x] y":                      `"[x] y"`,
		"x [y] {z}, w":               "x [y] {z}, w",
		"--- doc":                    "--- doc",
		"ñandú café":                 "ñandú café",
		"trailing space ":            `"trailing space "`,
		" leading":                   `" leading"`,
		"%pct":                       `"%pct"`,
		"1.5":                        `"1.5"`,
		"0x1F":                       `"0x1F"`,
		".inf":                       `".inf"`,
		"~":                          `"~"`,
		"x\u0007y":                   `"x\ay"`,
		`Say "hi" to the team`:       `Say "hi" to the team`,
		`it's "both" quoted`:         `it's "both" quoted`,
		"Use a: b here, it's #1":     `"Use a: b here, it's #1"`,
		"Before a task: agree a DoD": `"Before a task: agree a DoD"`,
	}
	for text, want := range cases {
		p := rule("x", text)
		p.Status = "active"
		if got := Format(p); got != head+want+tail {
			t.Errorf("Format(%q) = %q, want %q", text, got, head+want+tail)
		}
	}
	full := Premise{ID: "x", Text: "t", Strength: "always", Scope: "work", Repos: []string{"repo-a", "repo-b"}, Status: "candidate", Source: "memory/decisions/a.md", Seen: []string{"2026-10-20 repo-a correction"}}
	want := "---\nid: x\ntext: t\nstrength: always\nscope: work\nrepos:\n  - repo-a\n  - repo-b\nstatus: candidate\nsource: memory/decisions/a.md\nseen:\n  - 2026-10-20 repo-a correction\n---\n"
	if got := Format(full); got != want {
		t.Errorf("Format = %q, want %q", got, want)
	}
}
