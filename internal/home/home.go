// Package home manages the brain home and updates the brain.
package home

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premisecmd"
	"github.com/d0whc3r/agent-brain/internal/skills"
)

// dataPaths are the paths of an old checkout that held the data of the user before the brain home existed.
var dataPaths = []string{"brain.config.json", "premises.base", "memory", "dod", ".obsidian"}

// syncError is a state of the home that needs the user. Run prints it and exits 1.
type syncError struct{ msg string }

func (e *syncError) Error() string { return e.msg }

// Run prints the home of the user. migrate copies the data of an old checkout into it, and
// starters offers new starter premises. Without --apply, both print what they would change and
// change nothing. sync commits, pulls, and pushes the home.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	home := paths.Home()
	if len(args) == 0 {
		fmt.Fprintln(stdout, strings.TrimSuffix(home, "/"))
		return 0, nil
	}
	sub, rest := args[0], args[1:]
	if sub == "sync" && len(rest) == 0 {
		return homeSync(home, stdout, stderr)
	}
	f, err := cli.Parse(rest, map[string]cli.Kind{"from": cli.String, "apply": cli.Bool})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 || (sub == "migrate") != (f.Str("from") != "") || (sub != "migrate" && sub != "starters") {
		return 1, cli.Usage("")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	if sub == "starters" {
		lines, err := Starters(root, home, f.Bool("apply"))
		if err != nil {
			return 2, err
		}
		writeLines(stdout, lines)
		return 0, nil
	}
	return homeMigrate(root, home, f.Str("from"), f.Bool("apply"), stdout, stderr)
}

// homeSync exits 1 when the home needs the user, such as a rebase conflict, and checks the
// premises after a sync, because a pull can bring an invalid premise from another machine.
func homeSync(home string, stdout, stderr io.Writer) (int, error) {
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	err = Sync(root, home, stdout, stderr)
	var se *syncError
	if errors.As(err, &se) {
		fmt.Fprintln(stderr, se.msg)
		return 1, nil
	}
	if err != nil {
		return 2, err
	}
	return premisecmd.Run([]string{"check"}, stdout, stderr)
}

// homeMigrate exits 1 when a home file the user changed keeps a migrated file out, or when a
// migrated premise is invalid, so a conflict is never silent.
func homeMigrate(root, home, from string, apply bool, stdout, stderr io.Writer) (int, error) {
	if !isDir(from) {
		fmt.Fprintf(stderr, "no brain checkout at %s\n", from)
		return 1, nil
	}
	lines, err := Migrate(root, home, from, apply)
	if err != nil {
		return 2, err
	}
	writeLines(stdout, lines)
	clashes := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "conflict ") {
			clashes++
		}
	}
	if clashes > 0 {
		fmt.Fprintf(stderr, "%d conflicts: the home file differs from the checkout and from the template\n", clashes)
	}
	if !apply {
		return min(clashes, 1), nil
	}
	code, err := premisecmd.Run([]string{"check"}, stdout, stderr)
	if clashes > 0 && err == nil {
		return 1, nil
	}
	return code, err
}

// Migrate copies the data of the user from an old checkout into the home. Each line starts
// with added, updated, unchanged, or conflict, then the path in the home. A home file that still
// equals its template copy is updated. A home file the user changed is a conflict and stays.
func Migrate(root, home, from string, apply bool) ([]string, error) {
	files, err := migrationFiles(root, from)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, rel := range files {
		src := filepath.Join(from, rel)
		dest := filepath.Join(home, rel)
		status, err := copyStatus(src, dest, filepath.Join(root, "templates", "home", rel))
		if err != nil {
			return nil, err
		}
		lines = append(lines, status+" "+rel)
		if !apply || (status != "added" && status != "updated") {
			continue
		}
		if err := copyFile(src, dest); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// Starters lists each starter premise of the template that the home has neither as a premise
// nor as a dropped premise, so an update offers new starters and never brings back one that the
// user removed. apply copies each one into the home as a candidate.
func Starters(root, home string, apply bool) ([]string, error) {
	dir := filepath.Join(root, "templates", "home", "memory", "premises")
	all, err := names(dir)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, name := range all {
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		if exists(filepath.Join(home, "memory", "premises", name)) || exists(filepath.Join(home, "memory", "dropped", name)) {
			continue
		}
		lines = append(lines, "added memory/premises/"+name)
		if !apply {
			continue
		}
		if err := copyFile(filepath.Join(dir, name), filepath.Join(home, "memory", "premises", name)); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// Sync commits each change under the top-level paths of templates/home, rebases the commits on
// origin, and pushes them. stdout gets one line for each step that changed something. stderr
// gets the untracked and changed tracked files outside those paths, which the sync does not
// commit. A state that needs the user, such as no origin or a rebase conflict, returns a
// *syncError with the steps to fix it.
func Sync(root, home string, stdout, stderr io.Writer) error {
	// A wrong home argument must not commit and push a brain checkout or a brain release.
	if exists(filepath.Join(home, "bin", "brain.mjs")) {
		return &syncError{home + " is a brain checkout, not a brain home. Pass the home path."}
	}
	if isRelease(home) {
		return &syncError{home + " is a brain release, not a brain home. Pass the home path."}
	}
	branch, err := syncBranch(home)
	if err != nil {
		return err
	}
	upstream := "origin/" + branch
	if err := commitLayout(root, home, stdout, stderr); err != nil {
		return err
	}
	if _, err := gitx.Run(home, 0, "fetch", "-q", "origin"); err != nil {
		return err
	}
	// An empty origin has no branch yet, so the first sync only pushes.
	_, known := gitx.Git(home, "rev-parse", "--verify", "--quiet", upstream)
	rng := "HEAD"
	if known {
		if err := rebase(home, upstream, stdout); err != nil {
			return err
		}
		rng = upstream + "..HEAD"
	}
	ahead, err := count(home, rng)
	if err != nil {
		return err
	}
	if ahead == 0 {
		fmt.Fprintf(stdout, "up to date with %s\n", upstream)
		return nil
	}
	if _, err := gitx.Run(home, 0, "push", "-q", "-u", "origin", "HEAD"); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "pushed %d commits to %s\n", ahead, upstream)
	return nil
}

// isRelease tells whether dir holds a brain release: the brain binary next to flows/ and templates/.
func isRelease(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "brain"))
	return err == nil && info.Mode().IsRegular() && isDir(filepath.Join(dir, "flows")) && isDir(filepath.Join(dir, "templates"))
}

// syncBranch returns the branch of the home, or a *syncError when the home is not ready to sync.
func syncBranch(home string) (string, error) {
	gitDir, ok := gitx.Git(home, "rev-parse", "--absolute-git-dir")
	if !ok {
		return "", &syncError{home + " is not a git repo. Run brain install --home-repo URL to clone your home repo."}
	}
	if _, ok := gitx.Git(home, "remote", "get-url", "origin"); !ok {
		return "", &syncError{fmt.Sprintf("the home has no origin. Create an empty private repo, then run:\n  git -C %s remote add origin URL\n  brain home sync", home)}
	}
	if exists(filepath.Join(gitDir, "rebase-merge")) || exists(filepath.Join(gitDir, "rebase-apply")) {
		return "", &syncError{rebaseSteps(home)}
	}
	branch, _ := gitx.Git(home, "branch", "--show-current")
	if branch == "" {
		return "", &syncError{fmt.Sprintf("the home is on no branch. Run git -C %s switch BRANCH, then brain home sync.", home)}
	}
	return branch, nil
}

// layoutPaths lists the top-level paths of templates/home that exist in the home or in its
// index. git add fails on a pathspec that matches nothing.
func layoutPaths(root, home string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "templates", "home"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		path := e.Name()
		if path == "gitignore" {
			path = ".gitignore"
		}
		if tracked, _ := gitx.Git(home, "ls-files", "--", path); exists(filepath.Join(home, path)) || tracked != "" {
			out = append(out, path)
		}
	}
	return out, nil
}

func commitLayout(root, home string, stdout, stderr io.Writer) error {
	layout, err := layoutPaths(root, home)
	if err != nil {
		return err
	}
	// git add -A with no pathspec stages the whole tree.
	if len(layout) > 0 {
		if _, err := gitx.Run(home, 0, append([]string{"add", "-A", "--"}, layout...)...); err != nil {
			return err
		}
	}
	// After the add, --modified lists only tracked files outside the layout, deleted ones too.
	others, err := gitx.Run(home, 0, "ls-files", "--others", "--modified", "--exclude-standard")
	if err != nil {
		return err
	}
	if others = strings.TrimRight(others, " \t\r\n"); others != "" {
		fmt.Fprintf(stderr, "not synced, outside the home layout: %s\n", strings.ReplaceAll(others, "\n", ", "))
	}
	if _, clean := gitx.Git(home, "diff", "--cached", "--quiet"); clean {
		return nil
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	message := "brain: sync from " + host
	if _, err := gitx.Run(home, 0, "commit", "--no-gpg-sign", "-q", "-m", message); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "committed %s\n", message)
	return nil
}

// rebase leaves a conflict in place for the user, because only the user knows which text of a
// premise to keep.
func rebase(home, upstream string, stdout io.Writer) error {
	behind, err := count(home, "HEAD.."+upstream)
	if err != nil || behind == 0 {
		return err
	}
	if _, err := gitx.Run(home, 0, "rebase", "-q", "--autostash", "--no-gpg-sign", upstream); err != nil {
		if conflicts, _ := gitx.Git(home, "diff", "--name-only", "--diff-filter=U"); conflicts == "" {
			return err
		}
		return &syncError{rebaseSteps(home)}
	}
	fmt.Fprintf(stdout, "pulled %d commits from %s\n", behind, upstream)
	return nil
}

func rebaseSteps(home string) string {
	out, _ := gitx.Git(home, "diff", "--name-only", "--diff-filter=U")
	files := strings.Fields(out)
	var b strings.Builder
	for _, file := range files {
		b.WriteString("conflict " + file + "\n")
	}
	b.WriteString("A rebase of the home is in progress. Keep the right text in each file, then run:\n  cd " + home + "\n")
	if len(files) > 0 {
		b.WriteString("  git add " + strings.Join(files, " ") + "\n")
	}
	b.WriteString("  git rebase --continue\n  brain home sync")
	return b.String()
}

func count(dir, rng string) (int, error) {
	out, err := gitx.Run(dir, 0, "rev-list", "--count", rng)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// migrationFiles lists the data paths, the flows that the brain does not ship, every brain-
// draft skill, and each active skill that the brain does not ship.
func migrationFiles(root, from string) ([]string, error) {
	var files []string
	add := func(rel string) error {
		found, err := filesUnder(from, rel)
		files = append(files, found...)
		return err
	}
	for _, path := range dataPaths {
		if err := add(path); err != nil {
			return nil, err
		}
	}
	shippedFlows, err := names(filepath.Join(root, "flows"))
	if err != nil {
		return nil, err
	}
	flows, err := names(filepath.Join(from, "flows"))
	if err != nil {
		return nil, err
	}
	for _, name := range flows {
		if strings.HasSuffix(name, ".md") && !slices.Contains(shippedFlows, name) {
			files = append(files, filepath.Join("flows", name))
		}
	}
	drafts, err := names(filepath.Join(from, "skills", "drafts"))
	if err != nil {
		return nil, err
	}
	for _, name := range drafts {
		if !strings.HasPrefix(name, skills.BrainPrefix) {
			continue
		}
		if err := add(filepath.Join("skills", "drafts", name)); err != nil {
			return nil, err
		}
	}
	shipped, err := names(filepath.Join(root, "skills", "active"))
	if err != nil {
		return nil, err
	}
	active, err := names(filepath.Join(from, "skills", "active"))
	if err != nil {
		return nil, err
	}
	for _, name := range active {
		if slices.Contains(shipped, name) {
			continue
		}
		if err := add(filepath.Join("skills", "active", name)); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// filesUnder lists the files at rel inside base: rel itself when it is a file, or every regular
// file below it when it is a folder. A missing path lists nothing.
func filesUnder(base, rel string) ([]string, error) {
	info, err := os.Stat(filepath.Join(base, rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{rel}, nil
	}
	var out []string
	err = filepath.WalkDir(filepath.Join(base, rel), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		r, err := filepath.Rel(base, path)
		out = append(out, r)
		return err
	})
	slices.Sort(out)
	return out, err
}

func copyStatus(src, dest, template string) (string, error) {
	source, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	current, err := readIfExists(dest)
	if err != nil {
		return "", err
	}
	if current == nil {
		return "added", nil
	}
	if bytes.Equal(current, source) {
		return "unchanged", nil
	}
	starter, err := readIfExists(template)
	if err != nil {
		return "", err
	}
	// A home file that still equals its template copy holds no change of the user.
	if starter != nil && bytes.Equal(current, starter) {
		return "updated", nil
	}
	return "conflict", nil
}

// readIfExists returns nil for a missing file. os.ReadFile returns a non-nil slice for an empty file.
func readIfExists(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func copyFile(src, dest string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, data, info.Mode().Perm())
}

// names lists the entries of dir by name, or nothing when dir is missing.
func names(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func writeLines(w io.Writer, lines []string) {
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
}
