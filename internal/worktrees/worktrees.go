// Package worktrees lists the git worktrees of a repo.
package worktrees

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/flows"
	"github.com/d0whc3r/agent-brain/internal/gitx"
)

// Worktree is one worktree of a repo, with its state and the branch it stacks on.
type Worktree struct {
	Path     string `json:"path"`
	Head     string `json:"head"`
	Branch   string `json:"branch"`
	Detached bool   `json:"detached"`
	Locked   bool   `json:"locked"`
	Prunable bool   `json:"prunable"`
	Current  bool   `json:"current"`
	Parent   string `json:"parent"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Changed  int    `json:"changed"`
	State    string `json:"state"`
}

// Run runs brain worktree list [--cwd DIR] [--json].
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 || args[0] != "list" {
		return 1, cli.Usage("")
	}
	f, err := cli.Parse(args[1:], map[string]cli.Kind{"json": cli.Bool, "cwd": cli.String})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("")
	}
	cwd := f.Str("cwd")
	if cwd == "" {
		if cwd, err = os.Getwd(); err != nil {
			return 2, err
		}
	}
	list, ok := List(cwd)
	if !ok {
		fmt.Fprintf(stderr, "not a git repo: %s\n", cwd)
		return 1, nil
	}
	if f.Bool("json") {
		data, err := json.MarshalIndent(list, "", "  ")
		if err != nil {
			return 2, err
		}
		fmt.Fprintf(stdout, "%s\n", data)
		return 0, nil
	}
	for _, w := range list {
		fmt.Fprintln(stdout, Format(w))
	}
	return 0, nil
}

// Format returns the line of one worktree: the current mark, branch, state, parent, counts, and path.
func Format(w Worktree) string {
	mark := " "
	if w.Current {
		mark = "*"
	}
	branch := w.Branch
	if branch == "" {
		branch = "(detached)"
	}
	parent := w.Parent
	if parent == "" {
		parent = "-"
	}
	return fmt.Sprintf("%s %s\t%s\tparent %s\tahead %d, behind %d, %d changed\t%s",
		mark, branch, w.State, parent, w.Ahead, w.Behind, w.Changed, w.Path)
}

// Parse reads the output of git worktree list --porcelain.
func Parse(text string) []Worktree {
	out := []Worktree{}
	for _, line := range strings.Split(text, "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			out = append(out, Worktree{Path: path})
			continue
		}
		if len(out) > 0 {
			applyLine(&out[len(out)-1], line)
		}
	}
	return out
}

// applyLine sets the field of w that one porcelain line names.
func applyLine(w *Worktree, line string) {
	switch {
	case strings.HasPrefix(line, "HEAD "):
		w.Head = strings.TrimPrefix(line, "HEAD ")
	case strings.HasPrefix(line, "branch "):
		w.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
	case line == "detached":
		w.Detached = true
	case strings.HasPrefix(line, "locked"):
		w.Locked = true
	case strings.HasPrefix(line, "prunable"):
		w.Prunable = true
	}
}

// repo holds what each worktree of one repo is compared with.
type repo struct {
	top   string
	base  string
	head  string
	stack []Worktree
}

func (r repo) isMain(branch string) bool {
	return flows.IsDefaultBranch(r.top, branch, r.head)
}

// List returns each worktree of the repo at cwd with its state and parent, and false when cwd
// is not in a git repo.
// state: main, active, merged (no commit beyond the base and clean), gone (upstream deleted),
// detached, or prunable (the directory is missing).
// parent: the branch of another worktree that this branch stacks on, else the base.
func List(cwd string) ([]Worktree, bool) {
	top, ok := gitx.Git(cwd, "rev-parse", "--show-toplevel")
	if !ok {
		return nil, false
	}
	r := repo{top: top}
	r.head = flows.OriginHead(top)
	r.base = flows.BaseRef(top)
	porcelain, _ := gitx.Git(top, "worktree", "list", "--porcelain")
	items := Parse(porcelain)
	for _, w := range items {
		if w.Branch != "" && !r.isMain(w.Branch) && !w.Prunable {
			r.stack = append(r.stack, w)
		}
	}
	out := make([]Worktree, len(items))
	for i, w := range items {
		out[i] = describe(w, r)
	}
	return out, true
}

func describe(w Worktree, r repo) Worktree {
	w.Current = real(w.Path) == real(r.top)
	w.Parent = r.base
	w.State = "active"
	if w.Prunable {
		w.State = "prunable"
		return w
	}
	if w.Branch == "" {
		w.State = "detached"
		return w
	}
	counted := countBranch(&w, r)
	if r.isMain(w.Branch) {
		w.State = "main"
		return w
	}
	w.State = branchState(w, r.top, counted)
	w.Parent = parentOf(w, r)
	return w
}

func real(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

// countBranch sets the commits behind and ahead of the base, and the changed files. It returns
// false when the repo has no base or git cannot count, so the counts mean nothing.
func countBranch(w *Worktree, r repo) bool {
	status, _ := gitx.Git(w.Path, "status", "--porcelain")
	for _, line := range strings.Split(status, "\n") {
		if line != "" {
			w.Changed++
		}
	}
	if r.base == "" {
		return false
	}
	counts, ok := gitx.Git(r.top, "rev-list", "--left-right", "--count", r.base+"..."+w.Branch)
	if !ok {
		return false
	}
	fields := strings.Fields(counts)
	if len(fields) == 2 {
		w.Behind, _ = strconv.Atoi(fields[0])
		w.Ahead, _ = strconv.Atoi(fields[1])
	}
	return true
}

func branchState(w Worktree, top string, counted bool) string {
	track, _ := gitx.Git(top, "for-each-ref", "--format=%(upstream:track)", "refs/heads/"+w.Branch)
	if strings.Contains(track, "gone") {
		return "gone"
	}
	if counted && w.Ahead == 0 && w.Changed == 0 {
		return "merged"
	}
	return "active"
}

// parentOf returns the deepest other worktree branch whose tip is an ancestor of this
// branch, else the base. With no base, the depth counts all commits of the other branch.
func parentOf(w Worktree, r repo) string {
	parent := r.base
	depth := 0
	for _, other := range r.stack {
		if other.Branch == w.Branch || other.Head == w.Head {
			continue
		}
		if _, ok := gitx.Git(r.top, "merge-base", "--is-ancestor", other.Branch, w.Branch); !ok {
			continue
		}
		rangeArg := other.Branch
		if r.base != "" {
			rangeArg = r.base + ".." + other.Branch
		}
		count, _ := gitx.Git(r.top, "rev-list", "--count", rangeArg)
		if d, _ := strconv.Atoi(count); d > depth {
			depth = d
			parent = other.Branch
		}
	}
	return parent
}
