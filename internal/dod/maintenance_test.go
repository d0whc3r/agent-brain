package dod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDodMaintenance(t *testing.T) {
	r := gitRepo(t)
	run := func(sub string, args ...string) string {
		t.Helper()
		code, out, stderr := brain(t, append([]string{sub, "--cwd", r.dir}, args...)...)
		if code != 0 {
			t.Fatalf("%s %v: exit %d: %s%s", sub, args, code, out, stderr)
		}
		return out
	}
	create := func(name string) string {
		t.Helper()
		run("init", "--task", name)
		path := pathOf(t, r.dir, name)
		body := "# DoD: " + name + "\n\n" + one("The check prints the expected word", "`printf hello`", `exit 0, "hello"`)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	makeOld := func(path string) {
		t.Helper()
		old := time.Now().AddDate(0, 0, -40)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	finished := create("feat/finished")
	run("run", "--task", "feat/finished")
	run("lint", "--task", "feat/finished", "--done")
	original := readFile(t, finished)
	makeOld(finished)
	makeOld(create("old-pending"))
	newest := create("recent-done")
	run("run", "--task", "recent-done")
	r.write("a.txt", "a newer tree\n")

	if out := run("status", "--state", "done"); !strings.Contains(out, "\tdone\tfeat/finished\t") || !strings.Contains(out, "\tdone\trecent-done\t") {
		t.Fatalf("historical status: %s", out)
	}
	if out := run("status", "--state", "pending", "--older-than", "30"); !strings.Contains(out, "\tpending\told-pending\t") || strings.Contains(out, "finished") {
		t.Fatalf("pending status: %s", out)
	}
	if out := run("archive", "--older-than", "30"); out != "archive\tfeat/finished\n" {
		t.Fatalf("bulk archive: %s", out)
	}
	if out := run("status", "--state", "archived"); !strings.Contains(out, "\tarchived\tfeat/finished\t") {
		t.Fatalf("archive status: %s", out)
	}
	if out := run("list"); strings.Contains(out, "finished") || !strings.Contains(out, "old-pending") {
		t.Fatalf("active list: %s", out)
	}
	run("init", "--task", "feat/finished")
	replacement := readFile(t, finished)
	code, _, stderr := brain(t, "restore", "--cwd", r.dir, "--task", "feat/finished")
	if code != 1 || !strings.Contains(stderr, "already exists") || readFile(t, finished) != replacement {
		t.Fatalf("restore collision: exit %d: %s", code, stderr)
	}
	if err := os.Remove(finished); err != nil {
		t.Fatal(err)
	}
	run("restore", "--task", "feat/finished")
	if text := readFile(t, finished); text != original {
		t.Fatalf("restore changed file: %q", text)
	}
	run("reopen", "--task", "recent-done")
	if text := readFile(t, newest); !strings.Contains(text, "- [ ] The check") || !strings.Contains(text, "evidence: ran ") {
		t.Fatalf("reopen: %s", text)
	}
	if out := run("status", "--state", "pending"); !strings.Contains(out, "\tpending\trecent-done\t") {
		t.Fatalf("reopen status: %s", out)
	}
	run("run", "--task", "recent-done")
	run("lint", "--task", "recent-done", "--done")

	// Older releases could store a DoD directly under the default branch name.
	legacy := filepath.Join(filepath.Dir(newest), "main.md")
	if err := os.WriteFile(legacy, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	run("archive", "--task", "main")
	run("restore", "--task", "main")
	for _, args := range [][]string{
		{"status", "--state", "unknown"},
		{"archive", "--older-than", "0"},
		{"archive", "--older-than", "30", "--task", "old-pending"},
		{"archive", "--task", "../a"},
	} {
		if code, _, stderr := brain(t, append(args, "--cwd", r.dir)...); code != 1 || stderr == "" {
			t.Errorf("%v: exit %d: %s", args, code, stderr)
		}
	}
}

func TestDodMaintenanceEvidence(t *testing.T) {
	text := "- [x] The paused toggle is visible\n" +
		"  - check: manual: inspect /backups\n" +
		"  - pass: toggle shows \"Paused\"\n" +
		"  - evidence: toggle shows \"Paused\", tree 123456789abc\n"
	for _, tc := range []struct {
		body, state string
	}{
		{text, completed},
		{text + strings.ReplaceAll(text, "123456789abc", "0123456789ab"), pending},
		{strings.ReplaceAll(text, "tree 123456789abc", "no tree"), pending},
	} {
		if got := dodState(tc.body); got != tc.state {
			t.Errorf("status = %s, want %s for %q", got, tc.state, tc.body)
		}
	}
}
