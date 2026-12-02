package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type result struct {
	code           int
	stdout, stderr string
}

func invoke(args ...string) result {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return result{code, stdout.String(), stderr.String()}
}

func useHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("BRAIN_HOME", root)
	return root
}

func want(t *testing.T, r result, code int, stdout string) {
	t.Helper()
	if r.code != code || r.stdout != stdout {
		t.Fatalf("got exit %d stdout %q stderr %q; want exit %d stdout %q", r.code, r.stdout, r.stderr, code, stdout)
	}
}

func wantStderr(t *testing.T, r result, code int, pattern string) {
	t.Helper()
	if r.code != code || !regexp.MustCompile(pattern).MatchString(r.stderr) {
		t.Fatalf("got exit %d stderr %q; want exit %d stderr matching %q", r.code, r.stderr, code, pattern)
	}
}

func TestCLIAddListRm(t *testing.T) {
	useHome(t)
	wantStderr(t, invoke("premise", "add", "Rule without a repo", "--strength", "always", "--scope", "*"), 2, "repos")
	want(t, invoke("premise", "add", "New RPC lands in service-a", "--strength", "always", "--scope", "*", "--repo", "repo-a"), 0, "new-rpc-lands-in-service-a\n")
	line := "new-rpc-lands-in-service-a\t*\talways\tNew RPC lands in service-a\n"
	want(t, invoke("premise", "list"), 0, line)
	want(t, invoke("premise", "list", "--repo", "repo-a"), 0, line)
	want(t, invoke("premise", "list", "--repo", "repo-b"), 0, "")
	want(t, invoke("premise", "rm", "new-rpc-lands-in-service-a"), 0, "")
	want(t, invoke("premise", "list"), 0, "")
}

func TestCLISecretExitCode(t *testing.T) {
	useHome(t)
	wantStderr(t, invoke("premise", "add", "api_key=abcdefghij123456", "--strength", "never", "--scope", "*", "--repo", "*"), 2, "secret")
}

func TestCLIScopeRequired(t *testing.T) {
	root := useHome(t)
	if err := os.WriteFile(filepath.Join(root, "brain.config.json"), []byte(`{"scopes":{"work":{"owners":["org"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	wantStderr(t, invoke("premise", "add", "Work rule", "--strength", "always", "--repo", "*"), 1, `--scope work, "\*"`)
	wantStderr(t, invoke("premise", "add", "Work rule", "--strength", "always", "--scope", "home", "--repo", "*"), 1, "")
	want(t, invoke("premise", "add", "Work rule", "--strength", "always", "--scope", "work", "--repo", "*"), 0, "work-rule\n")
	want(t, invoke("premise", "add", "Every rule", "--strength", "never", "--scope", "*", "--repo", "*"), 0, "every-rule\n")
	want(t, invoke("premise", "list", "--scope", "work"), 0, "every-rule\t*\tnever\tEvery rule\nwork-rule\twork\talways\tWork rule\n")
	want(t, invoke("premise", "list", "--scope", ""), 0, "every-rule\t*\tnever\tEvery rule\n")
}

func TestCLIMissingID(t *testing.T) {
	useHome(t)
	want(t, invoke("premise", "show", "missing-id"), 1, "")
	want(t, invoke("premise", "rm", "missing-id"), 1, "")
	want(t, invoke("premise", "show"), 1, "")
}

func TestCLIShowUpdateCheck(t *testing.T) {
	root := useHome(t)
	want(t, invoke("premise", "add", "Old rule", "--strength", "always", "--scope", "*", "--repo", "*"), 0, "old-rule\n")
	path := filepath.Join(root, "memory", "premises", "old-rule.md")
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(data, "\nWhy: a reason.\n\nSkip generated files.\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	body := "\nWhy: a reason.\n\nSkip generated files.\n"
	want(t, invoke("premise", "show", "old-rule"), 0, "old-rule\t*\talways\tOld rule\n"+body)
	wantStderr(t, invoke("premise", "update", "old-rule"), 1, "at least one")
	wantStderr(t, invoke("premise", "update", "old-rule", "--strength", "maybe"), 2, "strength")
	want(t, invoke("premise", "update", "old-rule", "--text", "New rule", "--repo", "repo-b"), 0, "")
	want(t, invoke("premise", "show", "old-rule"), 0, "old-rule\t*\talways\tNew rule\n"+body)
	want(t, invoke("premise", "list", "--repo", "repo-c"), 0, "")
	if r := invoke("premise", "check"); r != (result{0, "ok: 1 premises\n", ""}) {
		t.Fatalf("check = %+v", r)
	}
	// A hand edit with a typo hides the premise from list, and check names it.
	data, _ = os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "status: active", "status: Active", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, invoke("premise", "list"), 0, "")
	want(t, invoke("premise", "stats"), 0, "")
	want(t, invoke("premise", "check"), 1, "old-rule.md: status must be active or candidate, not \"Active\". Use delete to drop a premise\n")
	want(t, invoke("premise", "update", "old-rule", "--status", "active"), 0, "")
	want(t, invoke("premise", "check"), 0, "ok: 1 premises\n")
}

func TestCLICandidate(t *testing.T) {
	useHome(t)
	want(t, invoke("premise", "add", "Maybe rule", "--strength", "never", "--scope", "*", "--repo", "*", "--status", "candidate"), 0, "maybe-rule\n")
	want(t, invoke("premise", "list"), 0, "")
	want(t, invoke("premise", "list", "--status", "candidate"), 0, "maybe-rule\t*\tnever\tMaybe rule\n")
	want(t, invoke("premise", "seen", "maybe-rule", "--repo", "repo-a", "--origin", "guess"), 1, "")
	for _, date := range []string{"2026-10-20", "2026-10-22"} {
		want(t, invoke("premise", "seen", "maybe-rule", "--repo", "repo-a", "--origin", "correction", "--date", date), 0, "")
	}
	if r := invoke("premise", "stats"); r.code != 0 || !regexp.MustCompile(`^maybe-rule\tcandidate\t-\t-\t-\t2\t2026-10-22\t(ready|expired)\n$`).MatchString(r.stdout) {
		t.Fatalf("stats = %+v", r)
	}
	want(t, invoke("premise", "promote", "maybe-rule"), 0, "")
	want(t, invoke("premise", "list"), 0, "maybe-rule\t*\tnever\tMaybe rule\n")
}

func TestCLIUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"bogus"}, {"premise"}, {"premise", "bogus"}, {"root", "x"}} {
		if r := invoke(args...); r.code != 1 || r.stderr != usageText {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if r := invoke("scope", "--bogus"); r.code != 1 || r.stderr != "unknown flag --bogus\n" {
		t.Errorf("scope --bogus: %+v", r)
	}
}

func TestCLIRoot(t *testing.T) {
	t.Setenv("BRAIN_ROOT", "/some/root/")
	want(t, invoke("root"), 0, "/some/root\n")
}

func TestCLIVersion(t *testing.T) {
	want(t, invoke("version"), 0, "brain dev (unknown)\n")
	want(t, invoke("--version"), 0, "brain dev (unknown)\n")
}
