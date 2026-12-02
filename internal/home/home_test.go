package home

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func premise(id, status string) string {
	return "---\nid: " + id + "\ntext: \"Rule " + id + ".\"\nstrength: always\nscope: \"*\"\nrepos:\n  - \"*\"\nstatus: " + status + "\n---\n"
}

func put(t *testing.T, base string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		path := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=brain-test", "-c", "user.email=brain-test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func invoke(t *testing.T, run func([]string, io.Writer, io.Writer) (int, error), args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code, err := run(args, &stdout, &stderr)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return code, stdout.String(), stderr.String()
}

func TestMigrateCopiesUserData(t *testing.T) {
	root, from, home := t.TempDir(), t.TempDir(), t.TempDir()
	put(t, root, map[string]string{
		"templates/home/brain.config.json":          "{ \"scopes\": {} }\n",
		"templates/home/memory/premises/starter.md": premise("starter", "candidate"),
		"flows/shipped.md":                          "---\nname: shipped\n---\n",
		"skills/active/brain-shipped/SKILL.md":      "shipped",
	})
	put(t, from, map[string]string{
		"brain.config.json":                    "{ \"scopes\": { \"work\": {} } }\n",
		"memory/premises/mine.md":              premise("mine", "active"),
		"memory/premises/starter.md":           premise("starter", "active"),
		"memory/sessions/review.md":            "local note",
		"dod/repo.md":                          "- [ ] lint",
		"flows/shipped.md":                     "old copy of a brain flow",
		"flows/mine.md":                        "---\nname: mine\n---\n",
		"skills/drafts/brain-draft/SKILL.md":   "draft",
		"skills/drafts/example-draft/SKILL.md": "old fixture",
		"skills/active/brain-shipped/SKILL.md": "old copy",
		"skills/active/brain-mine/SKILL.md":    "mine",
	})
	// The config is still the template copy. The user changed the starter premise.
	put(t, home, map[string]string{
		"brain.config.json":          "{ \"scopes\": {} }\n",
		"memory/premises/starter.md": strings.Replace(premise("starter", "candidate"), "Rule starter.", "My starter.", 1),
	})

	plan, err := Migrate(root, home, from, false)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"updated brain.config.json",
		"added memory/premises/mine.md",
		"conflict memory/premises/starter.md",
		"added memory/sessions/review.md",
		"added dod/repo.md",
		"added flows/mine.md",
		"added skills/drafts/brain-draft/SKILL.md",
		"added skills/active/brain-mine/SKILL.md",
	}
	if !slices.Equal(plan, want) {
		t.Fatalf("plan = %q", plan)
	}
	if got := read(t, filepath.Join(home, "brain.config.json")); got != "{ \"scopes\": {} }\n" {
		t.Fatalf("dry run changed the config: %q", got)
	}

	t.Setenv("BRAIN_ROOT", root)
	t.Setenv("BRAIN_HOME", home)
	code, stdout, stderr := invoke(t, Run, "migrate", "--from", from, "--apply")

	if code != 1 {
		t.Fatalf("code = %d, a conflict exits 1", code)
	}
	if !regexp.MustCompile(`(?m)^1 conflicts: `).MatchString(stderr) || !regexp.MustCompile(`(?m)^ok: 2 premises$`).MatchString(stdout) {
		t.Fatalf("stdout %q stderr %q", stdout, stderr)
	}
	if got := read(t, filepath.Join(home, "brain.config.json")); got != "{ \"scopes\": { \"work\": {} } }\n" {
		t.Fatalf("config = %q", got)
	}
	if !strings.Contains(read(t, filepath.Join(home, "memory", "premises", "starter.md")), "My starter.") {
		t.Fatal("the changed starter was overwritten")
	}
	for _, rel := range []string{"flows/shipped.md", "skills/drafts/example-draft"} {
		if exists(filepath.Join(home, rel)) {
			t.Fatalf("%s was copied", rel)
		}
	}
}

func TestStartersSkipsKnown(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	put(t, root, map[string]string{
		"templates/home/memory/premises/kept.md":    premise("kept", "candidate"),
		"templates/home/memory/premises/removed.md": premise("removed", "candidate"),
		"templates/home/memory/premises/new.md":     premise("new", "candidate"),
	})
	put(t, home, map[string]string{"memory/premises/kept.md": premise("kept", "active"), "memory/dropped/removed.md": premise("removed", "active")})

	lines, err := Starters(root, home, false)
	if err != nil || !slices.Equal(lines, []string{"added memory/premises/new.md"}) {
		t.Fatalf("lines = %q, err = %v", lines, err)
	}
	if exists(filepath.Join(home, "memory", "premises", "new.md")) {
		t.Fatal("dry run copied a starter")
	}
	if _, err := Starters(root, home, true); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(home, "memory", "premises", "new.md")) != premise("new", "candidate") || read(t, filepath.Join(home, "memory", "premises", "kept.md")) != premise("kept", "active") {
		t.Fatal("apply copied the wrong starters")
	}
}

// syncRepos makes a bare origin and a home that pushes to it. The brain root is this repo.
func syncRepos(t *testing.T) (home string, clone func() string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BRAIN_ROOT", root)
	origin, home := t.TempDir(), t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	gitIn(t, home, "init", "-q", "-b", "main")
	gitIn(t, home, "remote", "add", "origin", origin)
	setUser(t, home)
	return home, func() string {
		dir := t.TempDir()
		gitIn(t, dir, "clone", "-q", origin, ".")
		setUser(t, dir)
		return dir
	}
}

func setUser(t *testing.T, dir string) {
	gitIn(t, dir, "config", "user.email", "brain-test@example.com")
	gitIn(t, dir, "config", "user.name", "brain-test")
	gitIn(t, dir, "config", "commit.gpgsign", "false")
}

func syncAt(t *testing.T, home string) (int, string, string) {
	t.Helper()
	t.Setenv("BRAIN_HOME", home)
	return invoke(t, Run, "sync")
}

func TestSyncPushesAndPulls(t *testing.T) {
	home, clone := syncRepos(t)
	put(t, home, map[string]string{"memory/premises/first.md": premise("first", "active")})

	code, stdout, stderr := syncAt(t, home)
	if code != 0 || !regexp.MustCompile(`^committed brain: sync from .+\npushed 1 commits to origin/main\nok: 1 premises\n$`).MatchString(stdout) {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
	other := clone()
	put(t, other, map[string]string{"memory/premises/second.md": premise("second", "active")})
	if code, _, stderr := syncAt(t, other); code != 0 {
		t.Fatal(stderr)
	}

	code, stdout, stderr = syncAt(t, home)
	if code != 0 || stdout != "pulled 1 commits from origin/main\nup to date with origin/main\nok: 2 premises\n" {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
	if read(t, filepath.Join(home, "memory", "premises", "second.md")) != premise("second", "active") {
		t.Fatal("the pull did not bring second.md")
	}
}

func TestSyncStopsWithNoOrigin(t *testing.T) {
	syncRepos(t)
	home := t.TempDir()
	gitIn(t, home, "init", "-q", "-b", "main")

	code, _, stderr := syncAt(t, home)
	if code != 1 || !regexp.MustCompile(`the home has no origin\..*\n  git -C .+ remote add origin URL\n`).MatchString(stderr) {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
}

func TestSyncStopsOnRebaseConflict(t *testing.T) {
	home, clone := syncRepos(t)
	put(t, home, map[string]string{"memory/decisions/shared.md": "one\n"})
	syncAt(t, home)
	other := clone()
	put(t, other, map[string]string{"memory/decisions/shared.md": "two\n"})
	syncAt(t, other)
	put(t, home, map[string]string{"memory/decisions/shared.md": "three\n"})

	code, _, stderr := syncAt(t, home)
	if code != 1 || !strings.HasPrefix(stderr, "conflict memory/decisions/shared.md\n") || !strings.HasSuffix(stderr, "git add memory/decisions/shared.md\n  git rebase --continue\n  brain home sync\n") {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
	code, _, stderr = syncAt(t, home)
	if code != 1 || !strings.HasPrefix(stderr, "conflict memory/decisions/shared.md\nA rebase of the home is in progress.") {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
}

func TestSyncSkipsSecretFiles(t *testing.T) {
	home, _ := syncRepos(t)
	put(t, home, map[string]string{"memory/premises/first.md": premise("first", "active"), ".env": "TOKEN=x\n"})

	code, _, stderr := syncAt(t, home)
	if code != 0 || !regexp.MustCompile(`(?m)^not synced, outside the home layout: \.env$`).MatchString(stderr) {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
	if got := gitIn(t, home, "ls-tree", "-r", "--name-only", "origin/main"); got != "memory/premises/first.md\n" {
		t.Fatalf("origin has %q", got)
	}
}

func TestSyncRefusesNonHome(t *testing.T) {
	checkout := t.TempDir()
	put(t, checkout, map[string]string{"bin/brain.mjs": ""})
	release := t.TempDir()
	put(t, release, map[string]string{"brain": "", "flows/a.md": "", "templates/home/README.md": ""})
	for dir, want := range map[string]string{checkout: "brain checkout", release: "brain release"} {
		err := Sync(dir, dir, io.Discard, io.Discard)
		var se *syncError
		if !errors.As(err, &se) || !strings.Contains(se.msg, want) {
			t.Fatalf("%s: err = %v", want, err)
		}
	}
}

// trackedNote syncs a home whose git index tracks notes/a.md, a path outside the home layout.
func trackedNote(t *testing.T) (string, func() string) {
	home, clone := syncRepos(t)
	put(t, home, map[string]string{"notes/a.md": "one\n", "memory/premises/first.md": premise("first", "active")})
	gitIn(t, home, "add", "notes/a.md")
	gitIn(t, home, "commit", "-q", "-m", "note")
	if code, _, stderr := syncAt(t, home); code != 0 {
		t.Fatal(stderr)
	}
	return home, clone
}

func TestSyncWarnsOutsideLayout(t *testing.T) {
	home, _ := trackedNote(t)
	put(t, home, map[string]string{"notes/a.md": "two\n", "memory/premises/second.md": premise("second", "active")})

	code, _, stderr := syncAt(t, home)
	if code != 0 || !regexp.MustCompile(`(?m)^not synced, outside the home layout: notes/a\.md$`).MatchString(stderr) {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
	if got := gitIn(t, home, "show", "--name-only", "--format=", "HEAD"); got != "memory/premises/second.md\n" {
		t.Fatalf("HEAD has %q", got)
	}
}

func TestSyncRebasesWithDirtyNote(t *testing.T) {
	home, clone := trackedNote(t)
	other := clone()
	put(t, other, map[string]string{"memory/premises/second.md": premise("second", "active")})
	if code, _, stderr := syncAt(t, other); code != 0 {
		t.Fatal(stderr)
	}
	put(t, home, map[string]string{"notes/a.md": "local\n", "memory/premises/third.md": premise("third", "active")})

	code, stdout, stderr := syncAt(t, home)
	if code != 0 || !strings.Contains(stdout, "pulled 1 commits from origin/main\npushed 1 commits to origin/main\n") {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
	if read(t, filepath.Join(home, "notes", "a.md")) != "local\n" {
		t.Fatal("the autostash lost the note")
	}
	if got := gitIn(t, home, "ls-tree", "-r", "--name-only", "origin/main"); !strings.Contains(got, "memory/premises/second.md\nmemory/premises/third.md\n") {
		t.Fatalf("origin has %q", got)
	}
}
