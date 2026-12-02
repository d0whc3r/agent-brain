package workspace

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/scope"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// fixture builds a workspace with repo-a, a copy of repo-a, and repo-b with no agent config,
// and a brain with a learn skill and a vendored shared-skill.
func fixture(t *testing.T) (ws, brain string, origin func(string) string) {
	t.Helper()
	base := t.TempDir()
	ws = filepath.Join(base, "ws")
	brain = filepath.Join(base, "brain")
	a := filepath.Join(ws, "repo-a")
	put(t, filepath.Join(ws, "AGENTS.md"), "workspace rules\n")
	put(t, filepath.Join(a, "AGENTS.md"), "repo a rules\n")
	put(t, filepath.Join(a, ".agents", "skills", "shared-skill", "SKILL.md"), "repo version\n")
	link(t, filepath.Join(a, ".agents", "skills", "shared-skill"), filepath.Join(a, ".claude", "skills", "shared-skill"))
	put(t, filepath.Join(a, ".claude", "skills", "learn", "SKILL.md"), "repo learn\n")
	put(t, filepath.Join(a, ".claude", "agents", "helper.md"), "agent\n")
	link(t, filepath.Join(a, ".agents", "skills", "missing"), filepath.Join(a, ".claude", "skills", "missing"))
	put(t, filepath.Join(a, "skills-lock.json"), `{"skills":{"shared-skill":{"source":"org/skills"}}}`)
	put(t, filepath.Join(ws, "repo-a-copy", "AGENTS.md"), "copy rules\n")
	put(t, filepath.Join(ws, "repo-b", "README.md"), "no agent config\n")
	put(t, filepath.Join(brain, "skills", "active", "learn", "SKILL.md"), "brain learn\n")
	put(t, filepath.Join(brain, ".agents", "skills", "shared-skill", "SKILL.md"), "brain version\n")
	origins := map[string]string{"repo-a": "repo-a", "repo-a-copy": "repo-a", "repo-b": "repo-b", "clone": "clone"}
	return ws, brain, func(path string) string { return origins[filepath.Base(path)] }
}

func dirs(repos []Repo) []string {
	out := []string{}
	for _, r := range repos {
		out = append(out, r.Dir)
	}
	return out
}

func TestScanRoot(t *testing.T) {
	ws, _, origin := fixture(t)
	repos, err := scanRoot(ws, origin, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs(repos); !reflect.DeepEqual(got, []string{".", "repo-a"}) {
		t.Fatalf("dirs = %v", got)
	}
	names := []string{}
	for _, s := range repos[1].Skills {
		names = append(names, s.Name)
	}
	if !reflect.DeepEqual(names, []string{"learn", "missing", "shared-skill"}) {
		t.Errorf("skills = %v", names)
	}
}

func TestConflicts(t *testing.T) {
	ws, brain, origin := fixture(t)
	repos, err := scanRoot(ws, origin, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	skills, err := brainSkills(brain, brain)
	if err != nil {
		t.Fatal(err)
	}
	found := conflicts(repos, skills)
	patterns := []string{
		`^collision\trepo-a/.claude/skills/learn\t`,
		`^broken\trepo-a/.claude/skills/missing\t`,
		`^version\trepo-a/.claude/skills/shared-skill\t[0-9a-f]{12} differs from brain .agents/skills/shared-skill [0-9a-f]{12}$`,
	}
	if len(found) != len(patterns) {
		t.Fatalf("found = %q", found)
	}
	for i, p := range patterns {
		if !regexp.MustCompile(p).MatchString(found[i]) {
			t.Errorf("found[%d] = %q, want %s", i, found[i], p)
		}
	}
}

func TestScanScopes(t *testing.T) {
	ws, _, origin := fixture(t)
	clone := filepath.Join(ws, "clone")
	put(t, filepath.Join(clone, "AGENTS.md"), "third-party rules\n")
	for _, args := range [][]string{{"init", "-q", clone}, {"-C", clone, "remote", "add", "origin", "git@example.com:other/clone.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	config := scope.Config{Scopes: []scope.Scope{{Name: "work", Roots: []string{ws, filepath.Join(ws, "missing")}}}}
	var stderr bytes.Buffer
	repos, err := scanScopes(config, origin, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs(repos); !reflect.DeepEqual(got, []string{"work/.", "work/repo-a"}) {
		t.Errorf("dirs = %v", got)
	}
	if want := "missing root " + filepath.Join(ws, "missing") + "\n"; stderr.String() != want {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestWorkspaceReportsBrokenLock(t *testing.T) {
	ws, brain, origin := fixture(t)
	put(t, filepath.Join(ws, "repo-a", "skills-lock.json"), "{ not json")
	repos, err := scanRoot(ws, origin, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	skills, err := brainSkills(brain, brain)
	if err != nil {
		t.Fatal(err)
	}
	found := conflicts(repos, skills)
	if !strings.HasPrefix(found[0], "broken\trepo-a/skills-lock.json\t") {
		t.Errorf("found = %q", found)
	}
}

func TestScanRootSkipsFolderWithoutOrigin(t *testing.T) {
	ws := t.TempDir()
	put(t, filepath.Join(ws, "plain", "AGENTS.md"), "x\n")
	cmd := exec.Command("git", "init", "-q", filepath.Join(ws, "local"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	repos, err := scanRoot(ws, originName, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs(repos); !reflect.DeepEqual(got, []string{"."}) {
		t.Fatalf("dirs = %v", got)
	}
}
