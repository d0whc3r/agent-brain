// Package hook runs the session hooks of the agents. The session-start hook prints the brain
// scope, the active premises, the matching flows, and the invalid premise files for the git
// repo in the session cwd. A cwd outside git prints nothing.
package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/chrome"
	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/flows"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premise"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

// A repo name, a flow name, a file name, or a config value can hold a control character or a
// line separator, which would start a fake line in the context.
var unsafeChars = regexp.MustCompile(`[\p{Cc}\x{2028}\x{2029}]`)

// line returns text as one context line, with each control character and line separator cut.
func line(text string) string {
	return unsafeChars.ReplaceAllString(text, " ") + "\n"
}

// Run runs brain hook session-start [--format agy]. It reads the JSON input of the hook on stdin.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"format": cli.String})
	if err != nil {
		return 1, err
	}
	format, _ := f.Value("format")
	if len(f.Pos) != 1 || f.Pos[0] != "session-start" || (format != "" && format != "agy") {
		return 1, cli.Usage("")
	}
	return 0, sessionStart(os.Stdin, stdout, stderr, format == "agy")
}

func sessionStart(stdin io.Reader, stdout, stderr io.Writer, agy bool) error {
	home := paths.Home()
	if cmd := pullHome(home, stderr); cmd != nil {
		_ = cmd.Process.Release()
	}
	// The hook hides stderr and the exit code, so stdout is the only way to reach the user.
	text := hookText(stdin, home)
	if agy {
		text = agyOutput(text)
	}
	_, err := io.WriteString(stdout, text)
	return err
}

type hookInput struct {
	Cwd            string   `json:"cwd"`
	WorkspacePaths []string `json:"workspacePaths"`
}

func hookText(stdin io.Reader, home string) string {
	text, err := readContext(stdin, home)
	if err != nil {
		return line("The brain cannot load premises: " + err.Error() + ". Tell the user.")
	}
	return text
}

func readContext(stdin io.Reader, home string) (string, error) {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return "", err
	}
	var input hookInput
	if strings.TrimSpace(string(data)) != "" {
		if err := json.Unmarshal(data, &input); err != nil {
			return "", err
		}
	}
	// agy runs the hook in the plugin folder and names the workspace in workspacePaths.
	cwd := input.Cwd
	if cwd == "" && len(input.WorkspacePaths) > 0 {
		cwd = input.WorkspacePaths[0]
	}
	if cwd == "" {
		if cwd, err = os.Getwd(); err != nil {
			return "", err
		}
	}
	return PremiseContext(cwd, home)
}

// PremiseContext returns the session context for the repo at cwd, or "" outside a git repo.
func PremiseContext(cwd, home string) (string, error) {
	config, err := scope.Load(home)
	if err != nil {
		return "", err
	}
	// Skip the PR lookup: it calls the network and the hook must stay fast.
	ctx, ok := flows.RepoContext(cwd, config, false)
	if !ok {
		return "", nil
	}
	store, err := premise.Open(home)
	if err != nil {
		return "", err
	}
	all, problems, err := store.Scan()
	if err != nil {
		return "", err
	}
	premises := premise.Select(all, premise.Filter{Repo: ctx.Repo, Scope: &ctx.Scope, Status: "active"})
	root, err := paths.Root()
	if err != nil {
		return "", err
	}
	loaded, err := flows.LoadFlows(root, home, io.Discard)
	if err != nil {
		return "", err
	}
	matched := flows.MatchFlows(loaded, ctx)
	if len(matched) > 3 {
		matched = matched[:3]
	}
	return formatContext(ctx, premises, matched) + browserContext(home, ctx.Scope) +
		formatProblems(problems) + brainBehind(root), nil
}

func formatContext(ctx flows.Context, premises []premise.Premise, matched []flows.Match) string {
	where := "no scope, so only global premises apply"
	if ctx.Scope != "" {
		where = "scope " + ctx.Scope
	}
	out := line("Brain: repo " + ctx.Repo + ", " + where + ".")
	if len(premises) > 0 {
		out += line("Apply every always and never premise. Quote each one you apply.")
		for _, p := range premises {
			out += line(fmt.Sprintf("- [%s] %s (%s, scope %s)", p.Strength, p.Text, p.ID, p.Scope))
		}
		out += line("Run brain premise show ID or call premise_get for the reason and the exceptions of a premise.")
	}
	if len(matched) > 0 {
		names := make([]string, len(matched))
		for i, m := range matched {
			names[i] = m.Name
		}
		out += line("Flows that match this repo state: " + strings.Join(names, ", ") + ". The brain-next skill runs them.")
	}
	return out
}

// formatProblems names each premise file that the store skips. The agent reads only stdout,
// so this line is how the user learns that a hand edit broke a premise.
func formatProblems(problems []premise.Problem) string {
	if len(problems) == 0 {
		return ""
	}
	files := make([]string, len(problems))
	for i, p := range problems {
		files[i] = p.File + " (" + p.Reason + ")"
	}
	return line("Premise files not applied because they are invalid: " + strings.Join(files, "; ") +
		". Tell the user; brain premise check lists them.")
}

// formatBrowser names the browser server and, when dir is set, the screenshot folder of the scope.
// The take_screenshot tool keeps no file without a filePath, and it resolves a relative filePath
// against the repo, so the line asks for an absolute path.
func formatBrowser(dir string) string {
	server := "For a browser check, use the MCP server chrome-devtools, not plugin:ecc:chrome-devtools."
	if dir == "" {
		return line(server)
	}
	return line(fmt.Sprintf("%s Save each screenshot with take_screenshot and an absolute filePath in %s/, such as %s/<slug>.png.", server, dir, dir))
}

// browserContext reads the screenshot folder from the chrome-devtools config of the home. A
// missing or broken config costs only this line, so the premises still reach the session.
func browserContext(home, scopeName string) string {
	dir, err := chrome.ScreenshotDir(home, scopeName)
	if err != nil {
		return line("The brain cannot read the chrome-devtools config: " + err.Error() + ". Tell the user.")
	}
	return formatBrowser(dir)
}

// brainBehind counts the commits of the origin default branch that the brain checkout lacks, by
// the refs of the last fetch, so the hook needs no network. A release install has no .git and
// prints nothing. A git failure skips the line, because the premises must still reach the session.
func brainBehind(root string) string {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return ""
	}
	base := flows.BaseRef(root)
	if base == "" {
		return ""
	}
	out, _ := gitx.Git(root, "rev-list", "--count", "HEAD.."+base)
	count, _ := strconv.Atoi(out)
	if count == 0 {
		return ""
	}
	return line(fmt.Sprintf("The brain checkout is %d commits behind origin. Tell the user to run brain update --apply.", count))
}

// pullHome starts a fast-forward pull of the home and does not wait, because the hook must not
// wait for the network. The next session reads the pulled premises. Only a fast-forward runs
// with no user to watch: a home that diverged stays as it is until brain home sync rebases it.
func pullHome(home string, stderr io.Writer) *exec.Cmd {
	cmd := exec.Command("git", "-C", home, "pull", "--ff-only", "--quiet")
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "brain: pull of the home failed: %s\n", err)
		return nil
	}
	return cmd
}

// agyOutput wraps the context in the SessionStart reply that agy reads: agy adds only a
// systemMessage step to the session, not plain stdout.
func agyOutput(text string) string {
	if text == "" {
		return ""
	}
	return `{"injectSteps":[{"systemMessage":{"systemMessage":` + cli.Quote(text) + `}}]}`
}
