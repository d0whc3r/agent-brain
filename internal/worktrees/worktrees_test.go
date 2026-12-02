package worktrees

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseWorktrees(t *testing.T) {
	text := "worktree /r\nHEAD aaa\nbranch refs/heads/main\n\nworktree /r-a\nHEAD bbb\ndetached\nlocked\n\n" +
		"worktree /gone\nHEAD ccc\nbranch refs/heads/x\nprunable gitdir file points to non-existent location\n"
	want := []Worktree{
		{Path: "/r", Head: "aaa", Branch: "main"},
		{Path: "/r-a", Head: "bbb", Detached: true, Locked: true},
		{Path: "/gone", Head: "ccc", Branch: "x", Prunable: true},
	}
	if got := Parse(text); !reflect.DeepEqual(got, want) {
		t.Errorf("Parse = %+v", got)
	}
}

func git(t *testing.T, cwd string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", cwd}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(filepath.Base(path)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, file string) {
	t.Helper()
	write(t, filepath.Join(dir, file))
	git(t, dir, "add", file)
	git(t, dir, "commit", "-qm", file)
}

func seedRepo(t *testing.T, root, branch string) string {
	t.Helper()
	dir := filepath.Join(root, "repo")
	git(t, root, "init", "-q", "-b", branch, dir)
	git(t, dir, "config", "user.name", "t")
	git(t, dir, "config", "user.email", "t@t")
	git(t, dir, "config", "commit.gpgsign", "false")
	commit(t, dir, "a.txt")
	return dir
}

func byBranch(t *testing.T, cwd string) map[string]Worktree {
	t.Helper()
	list, ok := List(cwd)
	if !ok {
		t.Fatalf("List(%s) found no repo", cwd)
	}
	out := map[string]Worktree{}
	for _, w := range list {
		out[w.Branch] = w
	}
	return out
}

func TestListWorktreesFindsStackAndState(t *testing.T) {
	root := t.TempDir()
	dir := seedRepo(t, root, "main")
	git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	one := filepath.Join(root, "repo-one")
	two := filepath.Join(root, "repo-two")
	idle := filepath.Join(root, "repo-idle")
	git(t, dir, "worktree", "add", "-q", "-b", "split/1-model", one, "origin/main")
	commit(t, one, "b.txt")
	git(t, dir, "worktree", "add", "-q", "-b", "split/2-api", two, "split/1-model")
	commit(t, two, "c.txt")
	write(t, filepath.Join(two, "d.txt"))
	git(t, dir, "worktree", "add", "-q", "-b", "split/3-idle", idle, "origin/main")

	got := byBranch(t, two)
	checks := []struct {
		name      string
		got, want any
	}{
		{"main state", got["main"].State, "main"},
		{"model parent", got["split/1-model"].Parent, "origin/main"},
		{"api parent", got["split/2-api"].Parent, "split/1-model"},
		{"api ahead", got["split/2-api"].Ahead, 2},
		{"api changed", got["split/2-api"].Changed, 1},
		{"api current", got["split/2-api"].Current, true},
		{"model current", got["split/1-model"].Current, false},
		{"idle state", got["split/3-idle"].State, "merged"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if _, ok := List(root); ok {
		t.Error("List outside a repo found one")
	}
}

func TestListWorktreesWithoutOriginIsNotMerged(t *testing.T) {
	root := t.TempDir()
	dir := seedRepo(t, root, "main")
	work := filepath.Join(root, "repo-work")
	git(t, dir, "worktree", "add", "-q", "-b", "feat/x", work)
	commit(t, work, "b.txt")
	if state := byBranch(t, dir)["feat/x"].State; state != "active" {
		t.Errorf("state = %s", state)
	}
}

func TestListWorktreesFollowsOriginHead(t *testing.T) {
	root := t.TempDir()
	dir := seedRepo(t, root, "dev")
	git(t, dir, "update-ref", "refs/remotes/origin/dev", "HEAD")
	git(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/dev")
	work := filepath.Join(root, "repo-main")
	git(t, dir, "worktree", "add", "-q", "-b", "main", work)
	commit(t, work, "b.txt")
	got := byBranch(t, dir)
	if got["dev"].State != "main" || got["main"].State != "active" || got["main"].Ahead != 1 {
		t.Errorf("dev = %+v, main = %+v", got["dev"], got["main"])
	}
}

func TestListWorktreesWithoutOriginShowsParent(t *testing.T) {
	root := t.TempDir()
	dir := seedRepo(t, root, "main")
	a2 := filepath.Join(root, "repo-a2")
	b2 := filepath.Join(root, "repo-b2")
	git(t, dir, "worktree", "add", "-q", "-b", "a2", a2)
	commit(t, a2, "b.txt")
	git(t, dir, "worktree", "add", "-q", "-b", "b2", b2, "a2")
	commit(t, b2, "c.txt")
	// From a2, HEAD is a2, so a count from HEAD gives a2 no depth.
	got := byBranch(t, a2)
	if got["b2"].Parent != "a2" || got["a2"].Parent != "" {
		t.Errorf("b2 parent %q, a2 parent %q", got["b2"].Parent, got["a2"].Parent)
	}
	if !strings.Contains(Format(got["a2"]), "\tparent -\t") {
		t.Errorf("Format = %q", Format(got["a2"]))
	}
}
