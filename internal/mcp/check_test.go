package mcp

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/premisecmd"
)

// checkChild runs checkMCP against this test binary serving in mode, with a new home.
func checkChild(t *testing.T, mode string) (checkResult, error) {
	t.Helper()
	root := useHome(t)
	t.Setenv("BRAIN_MCP_TEST", mode)
	exe, err := executable()
	if err != nil {
		t.Fatal(err)
	}
	return checkMCP(exe, root, root)
}

func TestCheckMCPUsesRealTransport(t *testing.T) {
	got, err := checkChild(t, "serve")
	if err != nil {
		t.Fatal(err)
	}
	if got.version != "dev+unknown" || len(got.tools) != 7 || !slices.Contains(got.tools, "premise_seen") {
		t.Errorf("check = %+v", got)
	}
}

func TestCheckRejectsDifferentBuild(t *testing.T) {
	_, err := checkChild(t, "version")
	if err == nil || !regexp.MustCompile("(?i)version|build|drift").MatchString(err.Error()) {
		t.Errorf("err = %v", err)
	}
}

func TestCheckRejectsWrongToolList(t *testing.T) {
	_, err := checkChild(t, "tools")
	if err == nil || !strings.Contains(err.Error(), "contract drift") {
		t.Errorf("err = %v", err)
	}
}

// cliOut runs one premise subcommand in process and returns its stdout and error.
func cliOut(args ...string) (string, error) {
	var stdout strings.Builder
	_, err := premisecmd.Run(args, &stdout, io.Discard)
	return stdout.String(), err
}

func TestCLIAndMCPShareScopedRules(t *testing.T) {
	root := useHome(t)
	if err := os.WriteFile(filepath.Join(root, "brain.config.json"), []byte(`{"scopes":{"personal":{},"work":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]string{{"personal-rule", "personal", "active"}, {"work-rule", "work", "active"}, {"global-rule", "*", "active"}, {"maybe-rule", "personal", "candidate"}} {
		target := "same-name"
		if r[0] == "global-rule" {
			target = "*"
		}
		if _, err := cliOut("add", r[0], "--id", r[0], "--strength", "always", "--scope", r[1], "--repo", target, "--status", r[2]); err != nil {
			t.Fatal(err)
		}
	}
	cs := connect(t, buildFile(t))
	got := cs.InitializeResult().Instructions
	for _, pattern := range []string{"(?i)never forbids", "(?i)candidate.*not.*appl", "premise_list"} {
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("instructions miss %q", pattern)
		}
	}
	for _, sc := range []string{"personal", "work", ""} {
		for _, status := range []string{"active", "candidate"} {
			listed, err := cliOut("list", "--repo", "same-name", "--scope", sc, "--status", status)
			if err != nil {
				t.Fatal(err)
			}
			res := call(t, cs, "premise_list", map[string]any{"repo": "same-name", "scope": sc, "status": status})
			items := decode[[]premiseOut](t, res)
			want := []string{"global-rule"}
			if sc != "" {
				want = append(want, sc+"-rule")
			}
			if status == "candidate" {
				want = []string{}
				if sc == "personal" {
					want = []string{"maybe-rule"}
				}
			}
			ids := []string{}
			lines := ""
			for _, p := range items {
				ids = append(ids, p.ID)
				lines += p.ID + "\t" + p.Scope + "\t" + p.Strength + "\t" + p.Text + "\n"
			}
			if !slices.Equal(ids, want) || lines != listed {
				t.Errorf("%q %s: ids = %v, cli = %q", sc, status, ids, listed)
			}
			found := call(t, cs, "premise_search", map[string]any{"query": "rule", "repo": "same-name", "scope": sc, "status": status})
			if found.text != res.text {
				t.Errorf("search = %s, list = %s", found.text, res.text)
			}
		}
	}
	wantToolError(t, call(t, cs, "premise_search", map[string]any{"query": "rule", "status": "dropped"}), "status")
	wantToolError(t, call(t, cs, "premise_add", map[string]any{"text": "Invalid", "strength": "always", "scope": "unknown", "repos": []string{"same-name"}}), "scope")
	call(t, cs, "premise_seen", map[string]any{"id": "maybe-rule", "repo": "same-name", "origin": "correction", "date": "2026-10-24"})
	if _, err := cliOut("promote", "maybe-rule"); err != nil {
		t.Fatal(err)
	}
	p := decode[getOut](t, call(t, cs, "premise_get", map[string]any{"id": "maybe-rule"}))
	if p.Status != "active" || !slices.Equal(p.Seen, []string{"2026-10-24 same-name correction"}) {
		t.Errorf("get = %+v", p)
	}
	call(t, cs, "premise_delete", map[string]any{"id": "maybe-rule"})
	if _, err := cliOut("show", "maybe-rule"); err == nil {
		t.Error("show found a dropped premise")
	}
	data, err := os.ReadFile(filepath.Join(root, "memory", "dropped", "maybe-rule.md"))
	if err != nil || !strings.Contains(string(data), "status: dropped") {
		t.Errorf("dropped note = %q, %v", data, err)
	}
	t.Setenv("BRAIN_MCP_TEST", "serve")
	exe, _ := executable()
	if _, err := checkMCP(exe, root, root); err != nil {
		t.Error(err)
	}
}

func TestCatalogListsEveryMCPTool(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "catalog.md"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "| `brain-premises` |") {
			for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(strings.Split(line, "|")[2], -1) {
				names = append(names, m[1])
			}
		}
	}
	tools, err := premiseTools()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{}
	for _, tool := range tools {
		want = append(want, tool.Name)
	}
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("catalog = %v, tools = %v", names, want)
	}
}
