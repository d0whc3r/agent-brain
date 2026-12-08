package dod

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/gitx"
)

const (
	archiveDir = activeDir + "-archive"
	pending    = "pending"
	completed  = "done"
	archived   = "archived"
)

var evidenceTree = regexp.MustCompile(`\btree ([0-9a-f]{12})\b`)

func dodState(text string) string {
	criteria := Parse(text)
	if len(criteria) > 0 {
		evidence := evidenceTree.FindStringSubmatch(criteria[0].Evidence)
		// Historical evidence must agree on one tree, which may predate the current checkout.
		if evidence != nil && len(Lint(text, nil, true, evidence[1])) == 0 {
			return completed
		}
	}
	return pending
}

func maintenance(action, cwd string, flags cli.Flags, out io.Writer) (int, error) {
	dir, ok := gitx.Git(cwd, "rev-parse", "--absolute-git-dir")
	if !ok {
		return 1, cli.Usage("not a git repo: " + cwd)
	}
	var before time.Time
	if raw, given := flags.Value("older-than"); given {
		days, err := strconv.ParseUint(raw, 10, 31)
		if err != nil || days == 0 {
			return 1, cli.Usage("--older-than needs a positive number of days")
		}
		before = time.Now().UTC().AddDate(0, 0, -int(days))
	}
	name, hasTask := flags.Value("task")
	if action == "status" {
		if hasTask {
			return 1, cli.Usage("status lists the worktree; filter with --state or --older-than")
		}
		state, given := flags.Value("state")
		if given && state != pending && state != completed && state != archived {
			return 1, cli.Usage("--state must be pending, done, or archived")
		}
		return statusCmd(dir, state, before, out)
	}
	if action == "archive" && !before.IsZero() {
		if hasTask {
			return 1, cli.Usage("archive takes either --task or --older-than")
		}
		return archiveOld(dir, before, out)
	}
	if !hasTask || !validTask(cwd, name) {
		return 1, cli.Usage(action + " needs --task with a valid task name")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 2, err
	}
	defer root.Close()
	file := filepath.FromSlash(name) + ".md"
	src, dst := filepath.Join(activeDir, file), filepath.Join(archiveDir, file)
	switch action {
	case "reopen":
		err = reopenDod(root, src)
	case "restore":
		err = moveDod(root, dst, src)
	case "archive":
		err = moveDod(root, src, dst)
	}
	if err != nil {
		return maintenanceError(err)
	}
	fmt.Fprintf(out, "%s\t%s\n", action, name)
	return 0, nil
}

func statusCmd(dir, state string, before time.Time, out io.Writer) (int, error) {
	folder := activeDir
	if state == archived {
		folder = archiveDir
	}
	dods, err := listDods(filepath.Join(dir, folder))
	if err != nil {
		return 2, err
	}
	count := 0
	for _, entry := range dods {
		if !entry.before(before) {
			continue
		}
		if state == archived {
			entry.state = archived
		}
		if state == "" || state == entry.state {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", entry.changed.UTC().Format("2006-01-02"), entry.state, entry.task, entry.title)
			count++
		}
	}
	if count == 0 {
		fmt.Fprintln(out, "no matching DoDs in this worktree")
	}
	return 0, nil
}

func archiveOld(dir string, before time.Time, out io.Writer) (int, error) {
	dods, err := listDods(filepath.Join(dir, activeDir))
	if err != nil {
		return 2, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 2, err
	}
	defer root.Close()
	count := 0
	for _, entry := range dods {
		if entry.state != completed || !entry.before(before) {
			continue
		}
		file := filepath.FromSlash(entry.task) + ".md"
		if err := moveDod(root, filepath.Join(activeDir, file), filepath.Join(archiveDir, file)); err != nil {
			return maintenanceError(err)
		}
		fmt.Fprintf(out, "archive\t%s\n", entry.task)
		count++
	}
	if count == 0 {
		fmt.Fprintln(out, "no matching DoDs in this worktree")
	}
	return 0, nil
}

func (entry listed) before(cutoff time.Time) bool {
	return cutoff.IsZero() || entry.changed.Before(cutoff)
}

func maintenanceError(err error) (int, error) {
	var usage *cli.UsageError
	if errors.As(err, &usage) {
		return 1, err
	}
	return cli.ExitCode(err), err
}

func moveDod(root *os.Root, src, dst string) error {
	info, err := root.Lstat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return cli.Usage("expected a regular DoD file: " + src)
	}
	if err := root.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	// Link without replacing a destination. A retry can finish an interrupted move.
	if err := root.Link(src, dst); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		existing, err := root.Lstat(dst)
		if err != nil {
			return err
		}
		if !os.SameFile(info, existing) {
			return cli.Usage("a DoD already exists at " + dst)
		}
	}
	return root.Remove(src)
}

func reopenDod(root *os.Root, path string) (err error) {
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return cli.Usage("expected a regular DoD file: " + path)
	}
	file, err := root.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	body, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	text := string(body)
	lines := strings.Split(text, "\n")
	for _, criterion := range Parse(text) {
		line := lines[criterion.Line-1]
		lines[criterion.Line-1] = line[:3] + " " + line[4:]
	}
	updated := strings.Join(lines, "\n")
	if updated == text {
		return nil
	}
	_, err = file.WriteAt([]byte(updated), 0)
	return err
}
