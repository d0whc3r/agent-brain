package skills

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/cli"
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

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func readlink(t *testing.T, path string) string {
	t.Helper()
	got, err := os.Readlink(path)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s exists: %v", path, err)
	}
}

func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// tempRoot returns a parent dir and the repo dir inside it.
func tempRoot(t *testing.T, withGit bool) (string, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	mkdir(t, root)
	if withGit {
		git(t, root, "init", "-q", "-b", "main")
		git(t, root, "config", "user.email", "brain-test@example.com")
		git(t, root, "config", "user.name", "brain-test")
	}
	return parent, root
}

func TestAcceptRejectsBadNames(t *testing.T) {
	parent, root := tempRoot(t, false)
	for _, name := range []string{"../x", "demo", "brain-tp-demo"} {
		if err := AcceptSkill(root, root, name); !errors.Is(err, cli.ErrBadName) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	absent(t, filepath.Join(parent, "x"))
}

func TestAcceptRejectsMissing(t *testing.T) {
	_, root := tempRoot(t, false)
	err := AcceptSkill(root, root, "brain-demo")
	if !errors.Is(err, fs.ErrNotExist) || err.Error() != "missing draft: brain-demo" {
		t.Errorf("err = %v", err)
	}
	absent(t, filepath.Join(root, "skills", "active", "brain-demo"))
}

func TestAcceptRejectsExisting(t *testing.T) {
	_, root := tempRoot(t, false)
	draft := filepath.Join(root, "skills", "drafts", "brain-demo", "SKILL.md")
	put(t, draft, "draft\n")
	put(t, filepath.Join(root, "skills", "active", "brain-demo", "SKILL.md"), "active\n")
	if err := AcceptSkill(root, root, "brain-demo"); err == nil || cli.ExitCode(err) != 2 {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(draft); err != nil {
		t.Error(err)
	}
}

func TestAcceptMovesDraft(t *testing.T) {
	_, root := tempRoot(t, true)
	put(t, filepath.Join(root, "skills", "drafts", "brain-demo", "SKILL.md"), "name: brain-demo\n")
	put(t, filepath.Join(root, "other.txt"), "leave me\n")
	if err := AcceptSkill(root, root, "brain-demo"); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(root, "skills", "drafts", "brain-demo"))
	if subject := strings.TrimSpace(git(t, root, "log", "-1", "--format=%s")); subject != "skill: accept brain-demo" {
		t.Errorf("subject = %q", subject)
	}
	shown := git(t, root, "show", "--name-only", "--format=", "HEAD")
	if strings.Contains(shown, "other.txt") || !strings.Contains(shown, "skills/active/brain-demo/SKILL.md") {
		t.Errorf("commit files = %q", shown)
	}
	if remotes := git(t, root, "remote"); remotes != "" {
		t.Errorf("remotes = %q", remotes)
	}
}

func TestAcceptCommitsTrackedMove(t *testing.T) {
	_, root := tempRoot(t, true)
	put(t, filepath.Join(root, "skills", "drafts", "brain-demo", "SKILL.md"), "name: brain-demo\n")
	put(t, filepath.Join(root, "other.txt"), "keep\n")
	git(t, root, "add", "--", "skills/drafts/brain-demo", "other.txt")
	git(t, root, "commit", "-qm", "seed", "--no-gpg-sign")
	if err := AcceptSkill(root, root, "brain-demo"); err != nil {
		t.Fatal(err)
	}
	shown := git(t, root, "show", "--name-status", "--format=", "HEAD")
	if !strings.Contains(shown, "skills/drafts/brain-demo/SKILL.md") || !strings.Contains(shown, "skills/active/brain-demo/SKILL.md") || strings.Contains(shown, "other.txt") {
		t.Errorf("commit files = %q", shown)
	}
	if status := git(t, root, "status", "--porcelain"); status != "" {
		t.Errorf("status = %q", status)
	}
}

func TestAcceptRefreshesLinks(t *testing.T) {
	parent, root := tempRoot(t, true)
	put(t, filepath.Join(root, "skills", "drafts", "brain-demo", "SKILL.md"), "name: brain-demo\n")
	put(t, filepath.Join(root, "skills", "drafts", "example-draft", "SKILL.md"), "draft\n")
	target := filepath.Join(parent, "linked")
	put(t, filepath.Join(root, "mcp", "link-targets.txt"), target+"\n")
	if err := AcceptSkill(root, root, "brain-demo"); err != nil {
		t.Fatal(err)
	}
	if got := readlink(t, filepath.Join(target, "brain-demo")); got != filepath.Join(root, "skills", "active", "brain-demo") {
		t.Errorf("link = %s", got)
	}
	absent(t, filepath.Join(target, "example-draft"))
}

func TestAcceptFailedCommitRestoresDraft(t *testing.T) {
	_, root := tempRoot(t, true)
	draft := filepath.Join(root, "skills", "drafts", "brain-demo", "SKILL.md")
	put(t, draft, "name: brain-demo\n")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	put(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "config", "core.hooksPath", filepath.Join(root, ".git", "hooks"))
	if err := AcceptSkill(root, root, "brain-demo"); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(draft); err != nil {
		t.Error(err)
	}
	absent(t, filepath.Join(root, "skills", "active", "brain-demo"))
	if status := git(t, root, "status", "--porcelain"); strings.Contains(status, "A ") {
		t.Errorf("status = %q", status)
	}
}

func TestLinkSkipsDrafts(t *testing.T) {
	_, root := tempRoot(t, false)
	put(t, filepath.Join(root, "skills", "active", "demo-skill", "SKILL.md"), "active\n")
	put(t, filepath.Join(root, "skills", "drafts", "example-draft", "SKILL.md"), "draft\n")
	target := filepath.Join(root, "linked")
	lines, err := LinkSkills(root, []string{target}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"added " + filepath.Join(target, "demo-skill")}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines = %q", lines)
	}
	absent(t, target)
}

func TestLinkApplyCreatesSymlink(t *testing.T) {
	_, root := tempRoot(t, false)
	put(t, filepath.Join(root, "skills", "active", "demo-skill", "SKILL.md"), "name: demo-skill\n")
	mkdir(t, filepath.Join(root, "skills", "drafts", "example-draft"))
	target := filepath.Join(root, "linked")
	if _, err := LinkSkills(root, []string{target}, true, ""); err != nil {
		t.Fatal(err)
	}
	if got := readlink(t, filepath.Join(target, "demo-skill")); got != filepath.Join(root, "skills", "active", "demo-skill") {
		t.Errorf("link = %s", got)
	}
	absent(t, filepath.Join(target, "example-draft"))
}

func TestLinkPrunesStaleLinks(t *testing.T) {
	parent, root := tempRoot(t, false)
	active := filepath.Join(root, "skills", "active")
	put(t, filepath.Join(active, "kept", "SKILL.md"), "name: kept\n")
	target := filepath.Join(parent, "target")
	mkdir(t, target)
	symlink(t, filepath.Join(active, "gone"), filepath.Join(target, "gone"))
	symlink(t, filepath.Join(parent, "elsewhere"), filepath.Join(target, "other"))
	dry, err := LinkSkills(root, []string{target}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"removed " + filepath.Join(target, "gone"), "added " + filepath.Join(target, "kept")}; !reflect.DeepEqual(dry, want) {
		t.Errorf("dry = %q", dry)
	}
	readlink(t, filepath.Join(target, "gone"))
	if _, err := LinkSkills(root, []string{target}, true, ""); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(target, "gone"))
	if got := readlink(t, filepath.Join(target, "other")); got != filepath.Join(parent, "elsewhere") {
		t.Errorf("other = %s", got)
	}
}

func TestLinkVendoredAndSkipForeign(t *testing.T) {
	parent, root := tempRoot(t, false)
	for _, s := range [][2]string{{"skills/active", "brain-own"}, {".agents/skills", "vendor"}, {".agents/skills", "extra"}, {".agents/skills", "shared"}} {
		put(t, filepath.Join(root, s[0], s[1], "SKILL.md"), "---\nname: "+s[1]+"\n---\nbody\n")
	}
	mkdir(t, filepath.Join(root, ".agents", "skills", "not-a-skill"))
	target := filepath.Join(parent, "target")
	mkdir(t, filepath.Join(target, "brain-tp-vendor"))
	other := filepath.Join(parent, "other-install")
	mkdir(t, other)
	symlink(t, other, filepath.Join(target, "brain-tp-shared"))
	// A link from an install before the prefix.
	symlink(t, filepath.Join(root, ".agents", "skills", "vendor"), filepath.Join(target, "vendor"))

	lines, err := LinkSkills(root, []string{target}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(root, ".agents", "linked")
	want := []string{
		"removed " + filepath.Join(target, "vendor"),
		"added " + filepath.Join(target, "brain-own"),
		"added " + filepath.Join(target, "brain-tp-extra"),
		"skipped " + filepath.Join(target, "brain-tp-shared") + " (not a brain link)",
		"skipped " + filepath.Join(target, "brain-tp-vendor") + " (not a brain link)",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("lines = %q", lines)
	}
	if got := readlink(t, filepath.Join(target, "brain-tp-extra")); got != filepath.Join(linked, "brain-tp-extra") {
		t.Errorf("extra link = %s", got)
	}
	data, _ := os.ReadFile(filepath.Join(linked, "brain-tp-extra", "SKILL.md"))
	if string(data) != "---\nname: brain-tp-extra\n---\nbody\n" {
		t.Errorf("SKILL.md = %q", data)
	}
	if got := readlink(t, filepath.Join(target, "brain-tp-shared")); got != other {
		t.Errorf("shared link = %s", got)
	}
}

func TestLinkReplacesLinksOfMovedCheckout(t *testing.T) {
	parent, root := tempRoot(t, false)
	active := filepath.Join(root, "skills", "active")
	put(t, filepath.Join(active, "brain-own", "SKILL.md"), "name: brain-own\n")
	target := filepath.Join(parent, "target")
	mkdir(t, target)
	gone := filepath.Join(parent, "gone", "skills", "active")
	for _, name := range []string{"brain-own", "brain-dropped", "mine"} {
		symlink(t, filepath.Join(gone, name), filepath.Join(target, name))
	}
	lines, err := LinkSkills(root, []string{target}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"removed " + filepath.Join(target, "brain-dropped"), "updated " + filepath.Join(target, "brain-own")}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines = %q", lines)
	}
	if got := readlink(t, filepath.Join(target, "mine")); got != filepath.Join(gone, "mine") {
		t.Errorf("a dead link without the prefix stays: %s", got)
	}
	lines, _ = LinkSkills(root, []string{target}, true, "")
	if want := []string{"unchanged " + filepath.Join(target, "brain-own")}; !reflect.DeepEqual(lines, want) {
		t.Errorf("second run = %q", lines)
	}
}

func TestLinkWritesAgentSkills(t *testing.T) {
	parent, root := tempRoot(t, false)
	put(t, filepath.Join(root, "agents", "brain-x.md"), "---\nname: brain-x\ndescription: \"Does $& x.\"\n---\nSteps\n")
	put(t, filepath.Join(root, "templates", "agent-skill.md"), "---\nname: {{name}}\ndescription: {{description}}\n---\nRun {{name}}.\n")
	mkdir(t, filepath.Join(root, ".agents", "linked", "opencode-agents"))
	target := filepath.Join(parent, "target")
	if _, err := LinkSkills(root, []string{target}, true, ""); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(root, ".agents", "linked", "brain-x")
	if got := readlink(t, filepath.Join(target, "brain-x")); got != linked {
		t.Errorf("link = %s", got)
	}
	data, _ := os.ReadFile(filepath.Join(linked, "SKILL.md"))
	if string(data) != "---\nname: brain-x\ndescription: \"Does $& x.\"\n---\nRun brain-x.\n" {
		t.Errorf("SKILL.md = %q", data)
	}
	put(t, filepath.Join(root, "agents", "brain-x.md"), "---\nname: brain-x\ndescription: \"Does x. Invoke it explicitly.\"\nskill_description: \"Does x.\"\n---\n")
	if _, err := LinkSkills(root, []string{target}, true, ""); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(linked, "SKILL.md"))
	if !strings.Contains(string(data), "\ndescription: \"Does x.\"\n") {
		t.Errorf("SKILL.md = %q", data)
	}
	// The OpenCode copies stay for the links that point at them.
	if info, err := os.Lstat(filepath.Join(root, ".agents", "linked", "opencode-agents")); err != nil || !info.IsDir() {
		t.Errorf("opencode-agents: %v", err)
	}
}

func TestLinkAddsHomeSkills(t *testing.T) {
	parent, root := tempRoot(t, false)
	home := filepath.Join(parent, "home")
	put(t, filepath.Join(root, "skills", "active", "brain-own", "SKILL.md"), "brain\n")
	put(t, filepath.Join(home, "skills", "active", "brain-own", "SKILL.md"), "home copy\n")
	put(t, filepath.Join(home, "skills", "active", "brain-mine", "SKILL.md"), "mine\n")
	target := filepath.Join(parent, "target")
	if _, err := LinkSkills(root, []string{target}, true, home); err != nil {
		t.Fatal(err)
	}
	if got := readlink(t, filepath.Join(target, "brain-own")); got != filepath.Join(root, "skills", "active", "brain-own") {
		t.Errorf("the brain skill wins: %s", got)
	}
	if got := readlink(t, filepath.Join(target, "brain-mine")); got != filepath.Join(home, "skills", "active", "brain-mine") {
		t.Errorf("home skill: %s", got)
	}
}

func TestReadLinkTargets(t *testing.T) {
	_, root := tempRoot(t, false)
	if got, err := ReadLinkTargets(root); err != nil || len(got) != 0 {
		t.Errorf("missing file: %v, %v", got, err)
	}
	home, _ := os.UserHomeDir()
	put(t, filepath.Join(root, "mcp", "link-targets.txt"), "~/.claude/skills\n\n/abs/path\n")
	got, err := ReadLinkTargets(root)
	if want := []string{filepath.Join(home, ".claude", "skills"), "/abs/path"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, %v", got, err)
	}
}

func TestCLIAcceptAndLink(t *testing.T) {
	_, root := tempRoot(t, true)
	t.Setenv("BRAIN_ROOT", root)
	t.Setenv("BRAIN_HOME", root)
	put(t, filepath.Join(root, "skills", "drafts", "brain-demo", "SKILL.md"), "name: brain-demo\n")
	put(t, filepath.Join(root, "skills", "active", "demo-skill", "SKILL.md"), "name: demo-skill\n")
	var out strings.Builder
	if _, err := RunAccept([]string{"../x"}, &out, &out); cli.ExitCode(err) != 1 {
		t.Errorf("../x: %v", err)
	}
	if _, err := RunAccept([]string{"brain-missing"}, &out, &out); cli.ExitCode(err) != 1 {
		t.Errorf("missing: %v", err)
	}
	if _, err := RunAccept([]string{"brain-demo"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "linked")
	if _, err := RunLink([]string{"--target", target}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "added "+filepath.Join(target, "demo-skill")) {
		t.Errorf("stdout = %q", out.String())
	}
	absent(t, target)
	if _, err := RunLink([]string{"--apply", "--target", target}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if got := readlink(t, filepath.Join(target, "brain-demo")); got != filepath.Join(root, "skills", "active", "brain-demo") {
		t.Errorf("link = %s", got)
	}
	for args, msg := range map[string]string{"x --target t": "link-skills takes no text", "--target=": "flag --target needs a value", "--apply": "link-skills needs --target PATH"} {
		_, err := RunLink(strings.Fields(args), &out, &out)
		var usage *cli.UsageError
		if !errors.As(err, &usage) || usage.Msg != msg {
			t.Errorf("%s: err = %v", args, err)
		}
	}
}
