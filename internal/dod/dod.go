// Package dod keeps the Definition of Done of each task.
package dod

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/flows"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

// task is the DoD of one task in the worktree at cwd.
type task struct {
	path, cwd, repo, standing, title string
	done, replace                    bool
}

var actions = map[string]func(t task, stdout, stderr io.Writer) (int, error){
	"path": showPath,
	"init": initDod,
	"lint": lintCmd,
	"run":  runCmd,
}

// Run handles the DoDs in the worktree at --cwd. Task commands default to the current branch.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	sub, rest := "", args
	if len(args) > 0 {
		sub, rest = args[0], args[1:]
	}
	flags := map[string]cli.Kind{"cwd": cli.String, "task": cli.String}
	switch sub {
	case "init":
		flags["title"] = cli.String
		flags["replace"] = cli.Bool
	case "lint":
		flags["done"] = cli.Bool
	}
	if sub == "status" || sub == "archive" {
		flags["older-than"] = cli.String
	}
	if sub == "status" {
		flags["state"] = cli.String
	}
	f, err := cli.Parse(rest, flags)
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
	switch sub {
	case "status", "archive", "restore", "reopen":
		return maintenance(sub, cwd, f, stdout)
	case "list":
	default:
		if actions[sub] == nil {
			return 1, cli.Usage("")
		}
	}
	dir, path, problem, err := dodPath(cwd, f.Str("task"))
	if err != nil {
		return 2, err
	}
	if sub == "list" && dir != "" {
		return listCmd(dir, stdout)
	}
	if problem != "" {
		if f.Str("task") != "" {
			dir = ""
		}
		return printProblem(problem, dir, stderr)
	}
	config, err := scope.Load(paths.Home())
	if err != nil {
		return 2, err
	}
	repo := scope.ResolveRepo(cwd, config).Repo
	standing, err := readText(filepath.Join(paths.Home(), "dod", repo+".md"))
	if err != nil {
		return 2, err
	}
	t := task{path: path, cwd: cwd, repo: repo, standing: standing, title: f.Str("title"), done: f.Bool("done"), replace: f.Bool("replace")}
	return actions[sub](t, stdout, stderr)
}

// missing tells whether err means the path does not exist.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// readText returns the text of path, or "" when the file does not exist.
func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if missing(err) {
		return "", nil
	}
	return string(data), err
}

// currentBranch is the branch at cwd, or HEAD when HEAD is detached. A rebase detaches HEAD,
// so during a rebase it reads the branch under rebase from the git dir.
func currentBranch(cwd, gitDir string) (string, error) {
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		head, err := readText(filepath.Join(gitDir, state, "head-name"))
		if err != nil {
			return "", err
		}
		if name, ok := strings.CutPrefix(jsTrim(head), "refs/heads/"); ok {
			return name, nil
		}
	}
	// --show-current prints an unborn branch, and "" when HEAD is detached.
	if branch, _ := gitx.Git(cwd, "branch", "--show-current"); branch != "" {
		return branch, nil
	}
	return "HEAD", nil
}

// taskProblem names why task cannot key a DoD, or returns "". A task is a valid branch name,
// so its file stays in the folder of the DoDs. The default branch is no task: each task on it
// needs its own DoD.
func taskProblem(cwd, task, branch string) string {
	if task == "" {
		if flows.IsDefaultBranch(cwd, branch, flows.OriginHead(cwd)) {
			return branch + " is the default branch: pass --task <slug>, one DoD per task"
		}
		return ""
	}
	// check-ref-format expands @{-1} to a branch name, so only an unchanged name is valid.
	if !validTask(cwd, task) {
		return "--task " + task + " is not a valid branch name: use a slug such as SVL-1 or fix-login"
	}
	if flows.IsDefaultBranch(cwd, task, flows.OriginHead(cwd)) {
		return "--task " + task + " names the default branch: name the task"
	}
	return ""
}

func validTask(cwd, task string) bool {
	name, ok := gitx.Git(cwd, "check-ref-format", "--branch", task)
	return ok && name == task
}

const activeDir = "brain-dod"

// dodPath resolves the DoD file of a task: task, or the branch at cwd. The file lives in the
// git dir, so it is never committed, each worktree has its own, and it goes away with the
// worktree. It returns dir, the folder of the DoDs, and path, or a problem.
func dodPath(cwd, task string) (dir, path, problem string, err error) {
	gitDir, _ := gitx.Git(cwd, "rev-parse", "--absolute-git-dir")
	if gitDir == "" {
		return "", "", "not a git repo: " + cwd, nil
	}
	dir = filepath.Join(gitDir, activeDir)
	branch, err := currentBranch(cwd, gitDir)
	if err != nil {
		return "", "", "", err
	}
	if problem = taskProblem(cwd, task, branch); problem != "" {
		return dir, "", problem, nil
	}
	if task == "" {
		task = branch
	}
	return dir, filepath.Join(dir, task+".md"), "", nil
}

type listed struct {
	task, title, state string
	changed            time.Time
}

var dodTitle = regexp.MustCompile(`(?m)^# DoD: ([^\r\n\x{2028}\x{2029}]*)`)

// listDods lists the DoDs in dir, newest first, each with its task, title, and change time.
func listDods(dir string) ([]listed, error) {
	if _, err := os.Lstat(dir); missing(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var dods []listed
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".md") {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, file)
		body := string(data)
		item := listed{task: strings.TrimSuffix(filepath.ToSlash(rel), ".md"), changed: info.ModTime()}
		if m := dodTitle.FindStringSubmatch(body); m != nil {
			item.title = m[1]
		}
		item.state = dodState(body)
		dods = append(dods, item)
		return nil
	})
	slices.SortStableFunc(dods, func(a, b listed) int { return b.changed.Compare(a.changed) })
	return dods, err
}

// listText prints one DoD per line: the date of its last change, the task, and the title.
func listText(dods []listed) string {
	var b strings.Builder
	for _, d := range dods {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", d.changed.UTC().Format("2006-01-02"), d.task, d.title)
	}
	return b.String()
}

func listCmd(dir string, stdout io.Writer) (int, error) {
	dods, err := listDods(dir)
	if err != nil {
		return 2, err
	}
	if len(dods) == 0 {
		io.WriteString(stdout, "no DoD in this worktree\n")
		return 0, nil
	}
	io.WriteString(stdout, listText(dods))
	return 0, nil
}

// printProblem prints why no DoD file resolves. With dir, it lists the DoDs to pick a task from.
func printProblem(problem, dir string, stderr io.Writer) (int, error) {
	text := problem + "\n"
	if dir != "" {
		dods, err := listDods(dir)
		if err != nil {
			return 2, err
		}
		text += listText(dods)
	}
	io.WriteString(stderr, text)
	return 1, nil
}

func showPath(t task, stdout, _ io.Writer) (int, error) {
	fmt.Fprintln(stdout, t.path)
	return 0, nil
}

// initDod writes a new DoD. --replace restarts the DoD of the same task.
func initDod(t task, stdout, stderr io.Writer) (int, error) {
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	template, err := os.ReadFile(filepath.Join(root, "templates", "dod.md"))
	if err != nil {
		return 2, err
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o777); err != nil {
		return 2, err
	}
	title := t.title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(t.path), ".md")
	}
	flag := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if t.replace {
		flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	file, err := os.OpenFile(t.path, flag, 0o666)
	if errors.Is(err, fs.ErrExist) {
		fmt.Fprintf(stderr, "a DoD exists: %s. Read its title: for another task, pass --task <slug>; to restart this task, pass --replace\n", t.path)
		return 1, nil
	}
	if err != nil {
		return 2, err
	}
	_, err = io.WriteString(file, NewDod(string(template), title, t.standing))
	if err := errors.Join(err, file.Close()); err != nil {
		return 2, err
	}
	if t.standing == "" {
		fmt.Fprintf(stderr, "no dod/%s.md in the brain home: write the check of this repo in the DoD\n", t.repo)
	}
	fmt.Fprintln(stdout, t.path)
	return 0, nil
}

// readDod returns the DoD text, and false after it prints that no DoD exists.
func readDod(path string, stderr io.Writer) (string, bool, error) {
	data, err := os.ReadFile(path)
	if missing(err) {
		fmt.Fprintf(stderr, "no DoD at %s: run brain dod init\n", path)
		return "", false, nil
	}
	return string(data), true, err
}

func lintCmd(t task, stdout, stderr io.Writer) (int, error) {
	text, found, err := readDod(t.path, stderr)
	if err != nil {
		return 2, err
	}
	if !found {
		return 1, nil
	}
	tree := ""
	if t.done {
		tree = TreeFingerprint(t.cwd)
	}
	problems := Lint(text, Parse(t.standing), t.done, tree)
	for _, p := range problems {
		fmt.Fprintln(stdout, p)
	}
	if len(problems) > 0 {
		return 1, nil
	}
	suffix := ""
	if t.done {
		suffix = ", each with evidence for tree " + tree
	}
	fmt.Fprintf(stdout, "ok: %d criteria%s\n", len(Parse(text)), suffix)
	return 0, nil
}

func runCmd(t task, stdout, stderr io.Writer) (int, error) {
	text, found, err := readDod(t.path, stderr)
	if err != nil {
		return 2, err
	}
	if !found {
		return 1, nil
	}
	result, err := RunDod(text, t.cwd, time.Now())
	if err != nil {
		return 2, err
	}
	file, err := os.OpenFile(t.path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return 2, err
	}
	_, err = io.WriteString(file, result.Text)
	if err := errors.Join(err, file.Close()); err != nil {
		return 2, err
	}
	fmt.Fprintf(stdout, "tree %s\n", result.Tree)
	code := 0
	for _, r := range result.Results {
		verdict := "pass"
		if !r.OK {
			verdict, code = "fail", 1
		}
		fmt.Fprintf(stdout, "%s\texit %s\t%s\n", verdict, r.Status, r.Criterion.Outcome)
		if !r.OK {
			fmt.Fprintln(stdout, r.Tail)
		}
	}
	if !result.Stable {
		io.WriteString(stdout, "the checks changed files: run brain dod run again\n")
		code = 1
	}
	return code, nil
}
