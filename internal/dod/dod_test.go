package dod

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const vagueOutcome = "line 1: outcome is vague: name a subject and the behavior you can observe"

const good = "# DoD: backups\n\n" +
	"- [ ] Toggle off pauses the schedule\n" +
	"  - check: `pnpm vitest run src/backups --run`\n" +
	"  - pass: exit 0, \"pauses schedule\"\n" +
	"- [ ] The paused toggle is visible on the backups page\n" +
	"  - check: manual: chrome-devtools, open /backups as the test user\n" +
	"  - pass: toggle shows \"Paused\", console has 0 errors\n"

func one(outcome, check, pass string) string {
	return "- [ ] " + outcome + "\n  - check: " + check + "\n  - pass: " + pass + "\n"
}

func lint(text string) []string {
	return Lint(text, nil, false, "")
}

type repo struct {
	t   *testing.T
	dir string
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (r repo) write(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o666); err != nil {
		r.t.Fatal(err)
	}
}

func emptyRepo(t *testing.T, args ...string) repo {
	r := repo{t: t, dir: t.TempDir()}
	r.git(append([]string{"init", "-q"}, args...)...)
	return r
}

func gitRepo(t *testing.T) repo {
	r := emptyRepo(t, "-b", "main")
	r.write("a.txt", "a\n")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "init")
	return r
}

// setOriginHead points origin/HEAD at branch, as a clone does, with no remote to fetch.
func (r repo) setOriginHead(branch string) {
	r.git("update-ref", "refs/remotes/origin/"+branch, "HEAD")
	r.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/"+branch)
}

// brain runs brain dod with the templates of this repo and an empty brain home.
func brain(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BRAIN_ROOT", root)
	t.Setenv("BRAIN_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code, err := Run(args, &stdout, &stderr)
	if err != nil {
		stderr.WriteString(err.Error())
	}
	return code, stdout.String(), stderr.String()
}

func pathOf(t *testing.T, dir, task string) string {
	t.Helper()
	_, path, problem, err := dodPath(dir, task)
	if err != nil || problem != "" {
		t.Fatalf("dodPath: %v %s", err, problem)
	}
	return path
}

func problemOf(t *testing.T, dir string) string {
	t.Helper()
	_, _, problem, err := dodPath(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return problem
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLintAcceptsConcreteCriteria(t *testing.T) {
	if p := lint(good); len(p) > 0 {
		t.Errorf("good: %v", p)
	}
	for _, outcome := range []string{"All 3 backups show the status OK", "Deleting a cluster marks all its backups as done"} {
		if p := lint(one(outcome, "`npm test`", "exit 0, all 12 tests ok")); len(p) > 0 {
			t.Errorf("%s: %v", outcome, p)
		}
	}
}

func TestLintRejectsVagueClaims(t *testing.T) {
	claims := []string{
		"Everything works fine", "Everything is done", "Everything is working", "Everything is finished",
		"Todo funciona", "Todo está terminado", "Que todo funcione", "Que todo esté hecho",
		"All tests pass", "The feature works as expected",
	}
	for _, claim := range claims {
		if !slices.Contains(lint(one(claim, "`npm test`", "exit 0")), vagueOutcome) {
			t.Errorf("%s: not vague", claim)
		}
	}
}

func TestLintRejectsVagueCriteria(t *testing.T) {
	got := lint("- [ ] Todo funciona\n  - pass: funciona bien\n" +
		"- [ ] The API answers the list call\n  - check: run the tests\n  - pass: exit 0\n" +
		"- [ ] The page shows the new toggle\n  - check: manual: open the page and look\n  - pass: it works\n" +
		"- [ ] The tests of the backups module pass\n  - check: `pnpm test`\n  - pass: \"ok\"\n")
	want := []string{
		"line 1: outcome is vague: name a subject and the behavior you can observe",
		"line 1: no check: add check: `<command>` or check: manual: <tool and target>",
		"line 1: pass condition is vague: name an exit code, a number, or quoted text",
		"line 3: check must be one command in backticks, or start with manual:",
		"line 6: manual check names no target: add the URL, page path, or endpoint",
		"line 6: pass condition is vague: name an exit code, a number, or quoted text",
		"line 9: a command check needs exit N in pass",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := lint("# DoD\n\nNothing yet.\n"); !slices.Equal(got, []string{"no criteria: add one line per outcome as - [ ] <outcome>"}) {
		t.Errorf("empty: %q", got)
	}
}

func TestLintRejectsChecksThatCannotFail(t *testing.T) {
	for _, check := range []string{"`true`", "`npm test || true`", "`echo ok`", "`exit 0`"} {
		if !slices.Contains(lint(one("The backup list shows 3 rows", check, "exit 0")), "line 1: check cannot fail: run the test or the tool that proves the outcome") {
			t.Errorf("%s: can fail", check)
		}
	}
	if !slices.Contains(lint(one("The backup list shows 3 rows", "`git commit -am wip && npm test`", "exit 0")), "line 1: a check must not commit, push, reset, clean, or delete a branch") {
		t.Error("commit not guarded")
	}
	if !slices.Contains(lint(one("The page shows the toggle", "manual: open the app and/or look", `toggle shows "Paused"`)), "line 1: manual check names no target: add the URL, page path, or endpoint") {
		t.Error("and/or is a target")
	}
}

func TestParserKeepsEachCriterion(t *testing.T) {
	text := "- [ ] The list call returns the backups\n  - check: `npm test -- list`\n  - pass: exit 0\n" +
		"- [X] The delete call removes the backup\n  - check: `npm test -- delete`\n  - pass: exit 0\n" +
		"* [ ] The create call stores the backup\n  - check: `npm test -- create`\n  - pass: exit 0\n"
	var got []string
	for _, c := range Parse(text) {
		got = append(got, c.Check+" "+map[bool]string{true: "done", false: "open"}[c.Done])
	}
	want := []string{"`npm test -- list` open", "`npm test -- delete` done", "`npm test -- create` open"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	orphan := one("The list call returns the backups", "`npm test`", "exit 0") + "\nNotes for later.\n  - check: `echo hi`\n"
	if c := Parse(orphan)[0].Check; c != "`npm test`" {
		t.Errorf("orphan check attached: %s", c)
	}
	if !slices.Contains(lint(orphan), "line 6: check has no criterion: start the criterion with - [ ] <outcome>") {
		t.Error("orphan check not reported")
	}
	second := one("The list call returns the backups", "`npm test`", "exit 0") + "  - check: `npm run other`\n"
	if !slices.Contains(lint(second), "line 4: second check in one criterion") {
		t.Error("second check not reported")
	}
}

func TestLintKeepsStandingCriteria(t *testing.T) {
	standing := Parse("- [ ] The project check passes\n  - check: `npm run check`\n  - pass: exit 0\n")
	got := Lint(good, standing, false, "")
	if !slices.Equal(got, []string{"standing criterion missing: The project check passes (`npm run check`)"}) {
		t.Errorf("got %q", got)
	}
}

func TestNewDodNeedsPlaceholdersFilled(t *testing.T) {
	template := readFile(t, "../../templates/dod.md")
	standing := "# Standing DoD: demo\n\n- [ ] The tests pass\n  - check: `npm run check`\n  - pass: exit 0\n"
	text := NewDod(template, "SVL-1", standing)
	if !strings.HasPrefix(text, "# DoD: SVL-1\n") {
		t.Errorf("title: %q", text)
	}
	criteria := Parse(text)
	if last := criteria[len(criteria)-1].Check; last != "`npm run check`" {
		t.Errorf("last check: %s", last)
	}
	if !slices.ContainsFunc(lint(text), func(p string) bool { return strings.Contains(p, "fill the placeholder") }) {
		t.Error("placeholder not reported")
	}
	if !slices.ContainsFunc(lint(NewDod(template, "x", "")), func(p string) bool { return strings.HasPrefix(p, "line 16: fill the placeholder") }) {
		t.Error("missing standing placeholder not reported")
	}
}

func TestRunWritesFreshEvidence(t *testing.T) {
	r := gitRepo(t)
	text := "# DoD: run\n\n" +
		"- [ ] The script prints the expected word\n  - check: `printf 'pauses schedule\\n'`\n  - pass: exit 0, \"pauses schedule\"\n" +
		"- [ ] The failing script reports an exit code\n  - check: `sh -c 'exit 3'`\n  - pass: exit 0\n  - evidence: old\n" +
		"- [ ] The script exits with the expected code\n  - check: `sh -c 'exit 3'`\n  - pass: exit 3\n" +
		"- [ ] The page shows the toggle after the run\n  - check: manual: chrome-devtools, open /backups\n  - pass: toggle shows \"Paused\"\n"
	result, err := RunDod(text, r.dir, time.Date(2026, 10, 24, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	tree := TreeFingerprint(r.dir)
	if !result.Stable || result.Tree != tree {
		t.Fatalf("stable %v tree %s want %s", result.Stable, result.Tree, tree)
	}
	c := Parse(result.Text)
	ok, failed, three, manual := c[0], c[1], c[2], c[3]
	wantOK := regexp.MustCompile(`^ran 2026-10-24T10:00:00.000Z tree ` + tree + ` crit [0-9a-f]{8} exit 0; found "pauses schedule"$`)
	if !ok.Done || !wantOK.MatchString(ok.Evidence) {
		t.Errorf("ok: %+v", ok)
	}
	if failed.Done || !strings.HasSuffix(failed.Evidence, " exit 3") {
		t.Errorf("failed: %+v", failed)
	}
	if !three.Done || manual.Evidence != "" {
		t.Errorf("three %+v manual %+v", three, manual)
	}
	want := []string{
		"line 7: not checked: the criterion has no passing evidence",
		"line 7: evidence shows a failed run",
		"line 15: not checked: the criterion has no passing evidence",
		"line 15: no evidence",
	}
	if got := Lint(result.Text, nil, true, tree); !slices.Equal(got, want) {
		t.Errorf("lint --done: %q", got)
	}

	seen := strings.Replace(result.Text, "- [ ] The page shows", "- [x] The page shows", 1)
	withEvidence := func(evidence string) string {
		return strings.Replace(seen, `  - pass: toggle shows "Paused"`, `  - pass: toggle shows "Paused"`+"\n  - evidence: "+evidence, 1)
	}
	fresh := Lint(withEvidence(`screenshot /tmp/shot.png shows "Paused", tree `+tree), nil, true, tree)
	if slices.ContainsFunc(fresh, func(p string) bool { return strings.HasPrefix(p, "line 15") }) {
		t.Errorf("fresh manual evidence: %q", fresh)
	}
	if !slices.Contains(Lint(withEvidence(`screenshot /tmp/shot.png shows "Paused"`), nil, true, tree), "line 15: manual evidence has no current tree: check again, and write the tree line of brain dod run") {
		t.Error("manual evidence without tree passes")
	}
	if !slices.Contains(Lint(withEvidence("done 2026-10-24"), nil, true, tree), "line 15: manual evidence is vague: name what you saw, with a path, a number, or quoted text") {
		t.Error("dated manual evidence passes")
	}

	edited := strings.Replace(result.Text, "printf 'pauses schedule", "printf 'pauses schedule again", 1)
	if !slices.Contains(Lint(edited, nil, true, tree), "line 3: evidence is stale: the check or the pass condition changed after the run. Run brain dod run again") {
		t.Error("edited check keeps evidence")
	}
	r.write("a.txt", "changed\n")
	if !slices.Contains(Lint(result.Text, nil, true, TreeFingerprint(r.dir)), "line 3: evidence is stale: the code changed after the run. Run brain dod run again") {
		t.Error("changed code keeps evidence")
	}
}

func TestRunRefusesGuardedChecks(t *testing.T) {
	r := gitRepo(t)
	result, err := RunDod(one("The commit check never runs", "`git commit -q --allow-empty -m x`", "exit 0"), r.dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Results[0]; got.Status != "refused" || got.OK {
		t.Errorf("result: %+v", got)
	}
	if n := strings.TrimSpace(r.git("rev-list", "--count", "HEAD")); n != "1" {
		t.Errorf("commits: %s", n)
	}
}

func TestGuardCatchesGitGlobalOptions(t *testing.T) {
	checks := []string{
		"`git -C . push`", "`git -c k=v commit -m x`", "`git --no-pager push`", "`git reset -q --hard`",
		"`git reset HEAD~1 --hard`", "`git branch -Df x`", "`git branch --delete --force x`",
		"`git -c \"user.name=a b\" commit`", "`git -C \"my dir\" push`", "`\"git\" push`", "`command git -C. push`",
	}
	for _, check := range checks {
		if !slices.Contains(lint(one("The release script runs", check, "exit 0")), "line 1: a check must not commit, push, reset, clean, or delete a branch") {
			t.Errorf("%s: not guarded", check)
		}
	}
	if p := lint(one("The log shows the commits", "`git --no-pager log --oneline`", "exit 0")); len(p) > 0 {
		t.Errorf("log: %q", p)
	}
}

func TestDodRunCannotPush(t *testing.T) {
	r := gitRepo(t)
	bare := filepath.Join(r.dir, ".git", "bare.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// The fake ssh serves the local bare repo, so only the run env can stop the push.
	ssh := filepath.Join(r.dir, ".git", "fake-ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nexec git receive-pack '"+bare+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("config", "core.sshCommand", ssh)
	r.git("config", "ssh.variant", "simple")
	r.git("remote", "add", "origin", "ssh://example.invalid/x.git")
	text := one("The alias push never lands", "`git -c alias.p=push p origin HEAD`", "exit 0")
	if p := lint(text); len(p) > 0 {
		t.Fatalf("lint: %q", p)
	}
	result, err := RunDod(text, r.dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Results[0].Status == "0" {
		t.Errorf("push ran: %s", result.Results[0].Tail)
	}
	if out, _ := exec.Command("git", "-C", bare, "rev-list", "--all").Output(); len(out) > 0 {
		t.Errorf("bare repo got %s", out)
	}
}

func TestUnbornDefaultBranchNeedsTask(t *testing.T) {
	r := emptyRepo(t, "-b", "main")
	if p := problemOf(t, r.dir); p != "main is the default branch: pass --task <slug>, one DoD per task" {
		t.Errorf("problem: %s", p)
	}
}

func TestFingerprintSeesStagedFilesWithoutCommit(t *testing.T) {
	r := emptyRepo(t)
	r.write("a.txt", "a\n")
	r.git("add", "a.txt")
	before := TreeFingerprint(r.dir)
	r.write("a.txt", "edited\n")
	if TreeFingerprint(r.dir) == before {
		t.Error("fingerprint did not change")
	}
}

func TestInitKeepsDollarInTitle(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "feat/x")
	if code, _, stderr := brain(t, "init", "--cwd", r.dir, "--title", "Fix $& parsing"); code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	if text := readFile(t, pathOf(t, r.dir, "")); !strings.HasPrefix(text, "# DoD: Fix $& parsing\n") {
		t.Errorf("text: %q", text)
	}
}

func TestRunNeedsAStableTree(t *testing.T) {
	r := gitRepo(t)
	text := one("The formatter writes the file", "`printf 1 > b.txt`", "exit 0")
	first, err := RunDod(text, r.dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := Parse(first.Text)[0]
	if first.Stable || c.Done || !strings.HasSuffix(c.Evidence, "the checks changed the tree") {
		t.Errorf("first: %v %+v", first.Stable, c)
	}
	second, err := RunDod(first.Text, r.dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !second.Stable || !Parse(second.Text)[0].Done {
		t.Errorf("second: %v %s", second.Stable, second.Text)
	}
}

func TestFingerprintIgnoresTheIndex(t *testing.T) {
	r := gitRepo(t)
	r.write("new.txt", "new\n")
	before := TreeFingerprint(r.dir)
	r.git("add", "-N", ".")
	if TreeFingerprint(r.dir) != before {
		t.Error("add -N changed the fingerprint")
	}
	r.write("new.txt", "edited\n")
	if TreeFingerprint(r.dir) == before {
		t.Error("edit did not change the fingerprint")
	}
}

func TestFingerprintSeesADeleteAfterARename(t *testing.T) {
	r := gitRepo(t)
	r.write("b.txt", "a\n")
	r.git("add", "b.txt")
	before := TreeFingerprint(r.dir)
	r.git("rm", "-q", "a.txt")
	if TreeFingerprint(r.dir) == before {
		t.Error("delete did not change the fingerprint")
	}
}

func TestDodPathFollowsTheBranch(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "feat/alex/SVL-1_toggle")
	if p := pathOf(t, r.dir, ""); !strings.HasSuffix(p, ".git/brain-dod/feat/alex/SVL-1_toggle.md") {
		t.Errorf("path: %s", p)
	}
	r.git("checkout", "-q", "--detach")
	if p := pathOf(t, r.dir, ""); !strings.HasSuffix(p, ".git/brain-dod/HEAD.md") {
		t.Errorf("detached path: %s", p)
	}
}

func TestDodNeedsTaskOnTheDefaultBranch(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "dev")
	r.setOriginHead("dev")
	code, out, _ := brain(t, "init", "--cwd", r.dir, "--task", "SVL-9", "--title", "SVL-9 toggle")
	if code != 0 || !regexp.MustCompile(`\.git/brain-dod/SVL-9\.md\n$`).MatchString(out) {
		t.Fatalf("init: %d %q", code, out)
	}
	want := regexp.MustCompile(`^dev is the default branch: pass --task <slug>, one DoD per task\n\d{4}-\d{2}-\d{2}\tSVL-9\tSVL-9 toggle\n$`)
	for _, sub := range []string{"path", "init", "lint", "run"} {
		code, _, stderr := brain(t, sub, "--cwd", r.dir)
		if code != 1 || !want.MatchString(stderr) {
			t.Errorf("%s: %d %q", sub, code, stderr)
		}
	}
	if code, path, _ := brain(t, "path", "--cwd", r.dir, "--task", "SVL-9"); code != 0 || path != out {
		t.Errorf("path: %d %q", code, path)
	}
	r.git("checkout", "-q", "main")
	if p := pathOf(t, r.dir, ""); !strings.HasSuffix(p, ".git/brain-dod/main.md") {
		t.Errorf("main path: %s", p)
	}
}

func TestDodDefaultBranchWithoutOriginHead(t *testing.T) {
	r := gitRepo(t)
	if p := problemOf(t, r.dir); p != "main is the default branch: pass --task <slug>, one DoD per task" {
		t.Errorf("main: %s", p)
	}
	r.git("checkout", "-q", "-b", "master")
	if p := problemOf(t, r.dir); p != "master is the default branch: pass --task <slug>, one DoD per task" {
		t.Errorf("master: %s", p)
	}
	r.git("checkout", "-q", "-b", "dev")
	if p := pathOf(t, r.dir, ""); !strings.HasSuffix(p, ".git/brain-dod/dev.md") {
		t.Errorf("dev: %s", p)
	}
}

func TestDodRejectsABadTask(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "feat/x")
	for task, want := range map[string]string{"a/../b": "not a valid branch name", "@{-1}": "not a valid branch name", "main": "names the default branch"} {
		code, _, stderr := brain(t, "init", "--cwd", r.dir, "--task", task)
		if code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("%s: %d %q", task, code, stderr)
		}
	}
	if dods, err := listDods(filepath.Join(r.dir, ".git", "brain-dod")); err != nil || len(dods) > 0 {
		t.Errorf("dods: %v %v", dods, err)
	}
}

func TestDodPathDuringARebase(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "feat/x")
	r.write("a.txt", "feature\n")
	r.git("commit", "-qam", "feature")
	r.git("checkout", "-q", "main")
	r.write("a.txt", "main\n")
	r.git("commit", "-qam", "main")
	r.git("checkout", "-q", "feat/x")
	if exec.Command("git", "-C", r.dir, "rebase", "main").Run() == nil {
		t.Fatal("rebase had no conflict")
	}
	if p := pathOf(t, r.dir, ""); !strings.HasSuffix(p, ".git/brain-dod/feat/x.md") {
		t.Errorf("path: %s", p)
	}
}

func TestDodSubtaskKeepsTheBranchDod(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "feat/x")
	if code, _, stderr := brain(t, "init", "--cwd", r.dir, "--title", "Feature X"); code != 0 {
		t.Fatal(stderr)
	}
	branchDod := readFile(t, pathOf(t, r.dir, ""))
	if code, _, stderr := brain(t, "init", "--cwd", r.dir, "--task", "feat-x-merge", "--title", "Merge main"); code != 0 {
		t.Fatal(stderr)
	}
	if readFile(t, pathOf(t, r.dir, "")) != branchDod {
		t.Error("branch DoD changed")
	}
	if text := readFile(t, pathOf(t, r.dir, "feat-x-merge")); !strings.HasPrefix(text, "# DoD: Merge main\n") {
		t.Errorf("subtask: %q", text)
	}
}

func TestDodList(t *testing.T) {
	r := gitRepo(t)
	if code, out, _ := brain(t, "list", "--cwd", r.dir); code != 0 || out != "no DoD in this worktree\n" {
		t.Errorf("empty: %d %q", code, out)
	}
	r.git("checkout", "-q", "-b", "feat/x")
	brain(t, "init", "--cwd", r.dir, "--title", "Feature X")
	brain(t, "init", "--cwd", r.dir, "--task", "CCL-1-merge", "--title", "Merge main")
	code, out, _ := brain(t, "list", "--cwd", r.dir)
	for _, line := range []string{`(?m)^\d{4}-\d{2}-\d{2}\tfeat/x\tFeature X$`, `(?m)^\d{4}-\d{2}-\d{2}\tCCL-1-merge\tMerge main$`} {
		if !regexp.MustCompile(line).MatchString(out) {
			t.Errorf("%s not in %q", line, out)
		}
	}
	if code != 0 || strings.Count(out, "\n") != 2 {
		t.Errorf("list: %d %q", code, out)
	}
}

func TestCLIDodInitLintRun(t *testing.T) {
	r := gitRepo(t)
	r.git("checkout", "-q", "-b", "feat/SVL-1")
	if code, _, stderr := brain(t, "init", "--cwd", r.dir, "--title", "SVL-1"); code != 0 {
		t.Fatal(stderr)
	}
	code, _, stderr := brain(t, "init", "--cwd", r.dir)
	if code != 1 || !regexp.MustCompile(`a DoD exists: .*for another task, pass --task <slug>; to restart this task, pass --replace`).MatchString(stderr) {
		t.Errorf("second init: %d %q", code, stderr)
	}
	if code, _, stderr := brain(t, "init", "--cwd", r.dir, "--title", "SVL-2", "--replace"); code != 0 {
		t.Fatal(stderr)
	}
	path := pathOf(t, r.dir, "")
	if text := readFile(t, path); !strings.HasPrefix(text, "# DoD: SVL-2\n") {
		t.Errorf("replace: %q", text)
	}
	if code, _, _ := brain(t, "lint", "--cwd", r.dir, "other.md"); code != 1 {
		t.Errorf("positional: %d", code)
	}
	if code, out, _ := brain(t, "lint", "--cwd", r.dir); code != 1 || !strings.Contains(out, "fill the placeholder") {
		t.Errorf("lint: %d %q", code, out)
	}
	text := "# DoD: SVL-2\n\n" + one("The script prints the expected word", "`printf hello`", `exit 0, "hello"`)
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	code, out, _ := brain(t, "run", "--cwd", r.dir)
	if code != 0 || !regexp.MustCompile("^tree [0-9a-f]{12}\npass\texit 0\tThe script prints the expected word\n$").MatchString(out) {
		t.Errorf("run: %d %q", code, out)
	}
	code, out, _ = brain(t, "lint", "--cwd", r.dir, "--done")
	if want := "ok: 1 criteria, each with evidence for tree " + TreeFingerprint(r.dir) + "\n"; code != 0 || out != want {
		t.Errorf("lint --done: %d %q", code, out)
	}
}
