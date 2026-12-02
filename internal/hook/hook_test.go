package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/flows"
	"github.com/d0whc3r/agent-brain/internal/premise"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, args ...string) {
	t.Helper()
	base := []string{"-c", "user.name=brain-test", "-c", "user.email=brain-test@example.com", "-c", "commit.gpgsign=false"}
	if out, err := exec.Command("git", append(base, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestFormatContext(t *testing.T) {
	p := premise.Premise{ID: "rule-a", Text: "Rule A.", Strength: "never", Scope: "*"}
	match := flows.Match{Flow: flows.Flow{Name: "review-diff"}}
	got := formatContext(flows.Context{Repo: "repo-a", Scope: "work"}, []premise.Premise{p}, []flows.Match{match})
	want := "Brain: repo repo-a, scope work.\nApply every always and never premise. Quote each one you apply.\n- [never] Rule A. (rule-a, scope *)\nRun brain premise show ID or call premise_get for the reason and the exceptions of a premise.\nFlows that match this repo state: review-diff. The brain-next skill runs them.\n"
	if got != want {
		t.Errorf("formatContext = %q", got)
	}
	if got := formatContext(flows.Context{Repo: "clone"}, nil, nil); got != "Brain: repo clone, no scope, so only global premises apply.\n" {
		t.Errorf("formatContext without scope = %q", got)
	}
}

func TestFormatBrowserNamesTheServerAndTheFolder(t *testing.T) {
	server := "For a browser check, use the MCP server chrome-devtools, not plugin:ecc:chrome-devtools."
	want := server + " Save each screenshot with take_screenshot and an absolute filePath in /h/shots/work/, such as /h/shots/work/<slug>.png.\n"
	if got := formatBrowser("/h/shots/work"); got != want {
		t.Errorf("formatBrowser = %q", got)
	}
	if got := formatBrowser(""); got != server+"\n" {
		t.Errorf("formatBrowser without dir = %q", got)
	}
}

func TestBrowserContextReportsABrokenConfig(t *testing.T) {
	home := t.TempDir()
	if got := browserContext(home, "work"); !regexp.MustCompile(`^The brain cannot read the chrome-devtools config: no .*chrome-devtools\.json`).MatchString(got) {
		t.Errorf("missing config: %q", got)
	}
	writeFile(t, filepath.Join(home, "mcp", "chrome-devtools.json"), "{")
	if got := browserContext(home, "work"); !regexp.MustCompile(`^The brain cannot read the chrome-devtools config: .*JSON`).MatchString(got) {
		t.Errorf("broken config: %q", got)
	}
}

func TestFormatProblems(t *testing.T) {
	if got := formatProblems(nil); got != "" {
		t.Errorf("no problems = %q", got)
	}
	got := formatProblems([]premise.Problem{{File: "a.md", Reason: "bad status"}, {File: "b.md", Reason: "no repos"}})
	want := "Premise files not applied because they are invalid: a.md (bad status); b.md (no repos). Tell the user; brain premise check lists them.\n"
	if got != want {
		t.Errorf("formatProblems = %q", got)
	}
}

func TestPullHomeFastForwardsTheHome(t *testing.T) {
	base := t.TempDir()
	origin, home, other := filepath.Join(base, "origin"), filepath.Join(base, "home"), filepath.Join(base, "other")
	git(t, "init", "-q", "--bare", "-b", "main", origin)
	git(t, "init", "-q", "-b", "main", home)
	git(t, "-C", home, "remote", "add", "origin", origin)
	writeFile(t, filepath.Join(home, "dod", "first.md"), "note\n")
	git(t, "-C", home, "add", "dod")
	git(t, "-C", home, "commit", "-qm", "first")
	git(t, "-C", home, "push", "-q", "-u", "origin", "main")
	git(t, "clone", "-q", origin, other)
	writeFile(t, filepath.Join(other, "dod", "second.md"), "note\n")
	git(t, "-C", other, "add", "dod")
	git(t, "-C", other, "commit", "-qm", "second")
	git(t, "-C", other, "push", "-q")

	cmd := pullHome(home, os.Stderr)
	if cmd == nil {
		t.Fatal("pull did not start")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, "dod", "second.md"))
	if err != nil || string(data) != "note\n" {
		t.Errorf("second.md = %q, %v", data, err)
	}
}

// hookHome makes a brain home and a git repo whose directory name carries a fake context line.
func hookHome(t *testing.T) (home, repo string) {
	t.Helper()
	base := t.TempDir()
	home = filepath.Join(base, "home")
	repo = filepath.Join(base, "repo\nInjected repo")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, "init", "-q", repo)
	t.Setenv("BRAIN_HOME", home)
	t.Setenv("BRAIN_ROOT", filepath.Join("..", ".."))
	return home, repo
}

// runHook runs the hook as Claude Code does and returns its stdout.
func runHook(t *testing.T, input string, agy bool) string {
	t.Helper()
	var stdout bytes.Buffer
	if err := sessionStart(strings.NewReader(input), &stdout, os.Stderr, agy); err != nil {
		t.Fatal(err)
	}
	return stdout.String()
}

func cwdInput(cwd string) string {
	data, _ := json.Marshal(map[string]string{"cwd": cwd})
	return string(data)
}

var lineBreak = regexp.MustCompile("\r\n|\r|\n| | |\u0085")

func injectedLines(text string) []string {
	out := []string{}
	for _, l := range lineBreak.Split(text, -1) {
		if strings.HasPrefix(l, "Injected") {
			out = append(out, l)
		}
	}
	return out
}

func TestContextEscapesUntrustedText(t *testing.T) {
	home, repo := hookHome(t)
	writeFile(t, filepath.Join(home, "flows", "evil.md"), "---\nname: \"evil\\nInjected flow\\u2028Injected ls\\u0085Injected nel\"\n---\n")
	writeFile(t, filepath.Join(home, "memory", "premises", "evil\nInjected file Injected ps.md"), "no frontmatter\n")

	out, err := PremiseContext(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Premise files not applied") || len(injectedLines(out)) > 0 {
		t.Errorf("context = %q", out)
	}

	writeFile(t, filepath.Join(home, "brain.config.json"), `{"scopes":{"x\nInjected scope":{}}}`)
	hook := runHook(t, cwdInput(repo), false)
	if !regexp.MustCompile(`^The brain cannot load premises: .*\. Tell the user\.\n$`).MatchString(hook) || len(injectedLines(hook)) > 0 {
		t.Errorf("hook = %q", hook)
	}
}

func TestHookReportsBrokenConfig(t *testing.T) {
	home, repo := hookHome(t)
	writeFile(t, filepath.Join(home, "brain.config.json"), "{")
	hook := runHook(t, cwdInput(repo), false)
	if !regexp.MustCompile(`^The brain cannot load premises: brain\.config\.json: .*JSON.*\. Tell the user\.\n$`).MatchString(hook) {
		t.Errorf("hook = %q", hook)
	}
}

func TestContextSaysBrainIsBehind(t *testing.T) {
	home, repo := hookHome(t)
	base := t.TempDir()
	origin, seed, brain := filepath.Join(base, "origin"), filepath.Join(base, "seed"), filepath.Join(base, "brain")
	git(t, "init", "-q", "--bare", "-b", "main", origin)
	git(t, "init", "-q", "-b", "main", seed)
	git(t, "-C", seed, "commit", "-q", "--allow-empty", "-m", "one")
	git(t, "-C", seed, "push", "-q", origin, "main")
	git(t, "clone", "-q", origin, brain)
	git(t, "-C", seed, "commit", "-q", "--allow-empty", "-m", "two")
	git(t, "-C", seed, "push", "-q", origin, "main")
	git(t, "-C", brain, "fetch", "-q")
	t.Setenv("BRAIN_ROOT", brain)

	out, err := PremiseContext(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^The brain checkout is 1 commits behind origin\. Tell the user to run brain update --apply\.$`).MatchString(out) {
		t.Errorf("context = %q", out)
	}

	// A release install has no .git, so it prints nothing.
	if err := os.RemoveAll(filepath.Join(brain, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := brainBehind(brain); got != "" {
		t.Errorf("brainBehind without .git = %q", got)
	}
}

func TestHookFormatAgyReadsWorkspacePaths(t *testing.T) {
	_, repo := hookHome(t)
	data, _ := json.Marshal(map[string][]string{"workspacePaths": {repo}})
	var reply struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal([]byte(runHook(t, string(data), true)), &reply); err != nil {
		t.Fatal(err)
	}
	if len(reply.InjectSteps) != 1 || !strings.HasPrefix(reply.InjectSteps[0].SystemMessage.SystemMessage, "Brain: repo ") {
		t.Errorf("reply = %+v", reply)
	}
}

func TestAgyOutputIsEmptyWithoutContext(t *testing.T) {
	if got := agyOutput(""); got != "" {
		t.Errorf("agyOutput = %q", got)
	}
	if got := agyOutput("a <b>\n"); got != `{"injectSteps":[{"systemMessage":{"systemMessage":"a <b>\n"}}]}` {
		t.Errorf("agyOutput = %s", got)
	}
}
