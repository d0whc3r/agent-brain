// Command brain is the CLI of the agent brain: premises, scopes, flows, skills, and the DoD.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
	"github.com/d0whc3r/agent-brain/internal/chrome"
	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/dod"
	"github.com/d0whc3r/agent-brain/internal/flows"
	"github.com/d0whc3r/agent-brain/internal/home"
	"github.com/d0whc3r/agent-brain/internal/hook"
	"github.com/d0whc3r/agent-brain/internal/install"
	"github.com/d0whc3r/agent-brain/internal/mcp"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premisecmd"
	"github.com/d0whc3r/agent-brain/internal/receipt"
	"github.com/d0whc3r/agent-brain/internal/scope"
	"github.com/d0whc3r/agent-brain/internal/skills"
	"github.com/d0whc3r/agent-brain/internal/workspace"
	"github.com/d0whc3r/agent-brain/internal/worktrees"
)

const usageText = `usage:
  brain premise list [--repo name] [--scope name] [--status active|candidate]
  brain premise add TEXT --strength always|never|prefer --scope name|"*" --repo name [--repo name ...] [--id slug] [--source path] [--status active|candidate]
  brain premise seen ID --repo name --origin correction|defect [--date YYYY-MM-DD]
  brain premise promote ID
  brain premise show ID
  brain premise update ID [--text TEXT] [--strength always|never|prefer] [--scope name|"*"] [--repo name ...] [--source path] [--status active|candidate]
  brain premise rm ID
  brain premise search QUERY [--repo name] [--scope name] [--status active|candidate]
  brain premise stats
  brain premise check
  brain root
  brain version
  brain home [migrate --from DIR [--apply] | starters [--apply] | sync]
  brain scope [--cwd DIR]
  brain installed [write --bin-dir DIR [--target PATH ...] [--claude] | remove]
  brain install [--dry-run] [--home DIR] [--home-repo URL] [--no-git-guard] [--no-codex] [--no-agy] [--no-lsp]
  brain uninstall [--dry-run] [--remove-backups]
  brain hook session-start [--format agy]
  brain workspace check
  brain next [--cwd DIR] [--json] [--no-pr] [--request TEXT]
  brain flows
  brain worktree list [--cwd DIR] [--json]
  brain mcp [check]
  brain chrome-mcp
  brain accept-skill NAME
  brain link-skills [--apply] --target PATH [--target PATH ...]
  brain dod path|run [--cwd DIR] [--task SLUG]
  brain dod init [--cwd DIR] [--task SLUG] [--title TEXT] [--replace]
  brain dod lint [--cwd DIR] [--task SLUG] [--done]
  brain dod list [--cwd DIR]
  brain dod status [--cwd DIR] [--state pending|done|archived] [--older-than DAYS]
  brain dod archive [--cwd DIR] (--task SLUG | --older-than DAYS)
  brain dod restore|reopen [--cwd DIR] --task SLUG
  brain update [--apply]
  brain skills list
  brain skills add SOURCE --skill NAME --kind KIND [--kind KIND] [--apply]
  brain skills check
  brain skills update [--apply]
  brain skills sync
  brain skills remove NAME [--apply]
`

// command runs with the arguments after its name. It returns its exit code, or an error:
// run prints the error and exits 1 for a usage error, a missing file, or a bad name, and 2 otherwise.
type command func(args []string, stdout, stderr io.Writer) (int, error)

var commands = map[string]command{
	"premise":      premisecmd.Run,
	"root":         cmdRoot,
	"version":      cmdVersion,
	"--version":    cmdVersion,
	"home":         home.Run,
	"scope":        cmdScope,
	"installed":    receipt.Run,
	"install":      install.RunInstall,
	"uninstall":    install.RunUninstall,
	"hook":         hook.Run,
	"workspace":    workspace.Run,
	"next":         flows.RunNext,
	"flows":        flows.RunFlows,
	"worktree":     worktrees.Run,
	"mcp":          mcp.Run,
	"chrome-mcp":   chrome.Run,
	"skills":       skills.Run,
	"accept-skill": skills.RunAccept,
	"link-skills":  skills.RunLink,
	"dod":          dod.Run,
	"update":       home.RunUpdate,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || commands[args[0]] == nil {
		io.WriteString(stderr, usageText)
		return 1
	}
	code, err := commands[args[0]](args[1:], stdout, stderr)
	if err == nil {
		return code
	}
	var usage *cli.UsageError
	if errors.As(err, &usage) {
		if usage.Msg == "" {
			io.WriteString(stderr, usageText)
		} else {
			fmt.Fprintln(stderr, usage.Msg)
		}
		return 1
	}
	fmt.Fprintln(stderr, err)
	return cli.ExitCode(err)
}

func cmdRoot(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) > 0 {
		return 1, cli.Usage("")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	fmt.Fprintln(stdout, strings.TrimSuffix(root, "/"))
	return 0, nil
}

func cmdVersion(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) > 0 {
		return 1, cli.Usage("")
	}
	fmt.Fprintf(stdout, "brain %s (%s)\n", buildinfo.Version, buildinfo.Short())
	return 0, nil
}

// cmdScope prints the scope, repo, origin owner, and scope root of the repo at --cwd.
// "-" as the scope means the repo is in no scope, so only global premises apply.
func cmdScope(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"cwd": cli.String})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("")
	}
	config, err := scope.Load(paths.Home())
	if err != nil {
		return 2, err
	}
	cwd := f.Str("cwd")
	if cwd == "" {
		if cwd, err = os.Getwd(); err != nil {
			return 2, err
		}
	}
	found := scope.ResolveRepo(cwd, config)
	root := "-"
	if s, ok := config.Find(found.Scope); ok && len(s.Roots) > 0 {
		root = s.Roots[0]
	}
	fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", dash(found.Scope), found.Repo, dash(found.Owner), root)
	return 0, nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
