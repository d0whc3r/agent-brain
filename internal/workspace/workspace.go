// Package workspace checks the repos in the scope roots against the brain.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

// Files that give an agent its rules in a repo.
var (
	instructionFiles = []string{"AGENTS.md", "CLAUDE.md", ".github/copilot-instructions.md"}
	ruleDirs         = []string{".cursor/rules"}
	skillDirs        = []string{".claude/skills", ".agents/skills", "skills"}
	agentDirs        = []string{".claude/agents", ".agents/agents"}
	commandDirs      = []string{".claude/commands", ".agents/commands"}
)

// Run runs brain workspace check. It prints one conflict line for each repo skill that is
// broken or clashes with the brain, and exits 1 when it printed a line.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) != 1 || args[0] != "check" {
		return 1, cli.Usage("")
	}
	found, err := check(stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2, nil
	}
	for _, line := range found {
		fmt.Fprintf(stdout, "conflict\t%s\n", line)
	}
	if len(found) > 0 {
		return 1, nil
	}
	return 0, nil
}

func check(stderr io.Writer) ([]string, error) {
	home := paths.Home()
	config, err := scope.Load(home)
	if err != nil {
		return nil, err
	}
	root, err := paths.Root()
	if err != nil {
		return nil, err
	}
	repos, err := scanScopes(config, originName, stderr)
	if err != nil {
		return nil, err
	}
	brain, err := brainSkills(root, home)
	if err != nil {
		return nil, err
	}
	return conflicts(repos, brain), nil
}

// Repo is one repo of a workspace: its dir with the scope as a prefix, such as "work/web-ui",
// the parse error of its skills-lock.json, and its skills.
type Repo struct {
	Dir       string
	LockError string
	Skills    []Skill
}

// Skill is one repo skill. An empty hash is a skill entry with no readable SKILL.md, such as
// a dangling link.
type Skill struct {
	Name string
	Path string
	Hash string
}

// scanScopes scans the roots of every scope. It keeps the workspace root and each repo with
// agent config whose own scope is the root scope, so a third-party clone stays out. A copy (a
// directory whose origin repo also has its own directory) stays out too. origin names the
// origin repo of a directory, or "" when it has none. A missing root writes a line on stderr.
func scanScopes(config scope.Config, origin func(string) string, stderr io.Writer) ([]Repo, error) {
	out := []Repo{}
	for _, s := range config.Scopes {
		for _, root := range s.Roots {
			repos, err := scanRoot(root, origin, stderr)
			if err != nil {
				return nil, err
			}
			for _, r := range repos {
				if r.Dir != "." && scope.ResolveRepo(filepath.Join(root, r.Dir), config).Scope != s.Name {
					continue
				}
				r.Dir = s.Name + "/" + r.Dir
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// scanRoot lists the workspace root and each repo in it that has agent config.
func scanRoot(root string, origin func(string) string, stderr io.Writer) ([]Repo, error) {
	entries, err := os.ReadDir(root)
	if missing(err) {
		fmt.Fprintf(stderr, "missing root %s\n", root)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dirs := []string{}
	names := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if name := origin(filepath.Join(root, e.Name())); name != "" {
			dirs = append(dirs, e.Name())
			names[e.Name()] = name
		}
	}
	first, _, err := scanRepo(root, ".")
	if err != nil {
		return nil, err
	}
	repos := []Repo{first}
	for _, dir := range dirs {
		name := names[dir]
		if _, isCopy := names[name]; isCopy && dir != name {
			continue
		}
		repo, hasConfig, err := scanRepo(filepath.Join(root, dir), dir)
		if err != nil {
			return nil, err
		}
		if hasConfig {
			repos = append(repos, repo)
		}
	}
	return repos, nil
}

// scanRepo reads the skills and skills-lock.json of a repo, and reports whether the repo has
// any agent config: instruction files, rules, skills, agents, or commands.
func scanRepo(path, dir string) (Repo, bool, error) {
	lockError, err := readLock(path)
	if err != nil {
		return Repo{}, false, err
	}
	skills, err := scanSkills(path)
	if err != nil {
		return Repo{}, false, err
	}
	repo := Repo{Dir: dir, LockError: lockError, Skills: skills}
	if len(skills) > 0 {
		return repo, true, nil
	}
	for _, rel := range instructionFiles {
		hash, err := fileHash(filepath.Join(path, rel))
		if err != nil || hash != "" {
			return repo, hash != "", err
		}
	}
	for _, dirs := range [][]string{ruleDirs, agentDirs, commandDirs} {
		found, err := hasFile(path, dirs)
		if err != nil || found {
			return repo, found, err
		}
	}
	return repo, false, nil
}

// readLock returns the parse error of skills-lock.json, or "" when it is JSON or missing.
func readLock(path string) (string, error) {
	data, err := os.ReadFile(filepath.Join(path, "skills-lock.json"))
	if missing(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// scanSkills lists the skills of a repo by name. A name in an earlier dir hides the same
// name in a later dir.
func scanSkills(path string) ([]Skill, error) {
	skills := []Skill{}
	for _, rel := range skillDirs {
		names, err := visibleNames(filepath.Join(path, rel))
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if slices.ContainsFunc(skills, func(s Skill) bool { return s.Name == name }) {
				continue
			}
			hash, err := fileHash(filepath.Join(path, rel, name, "SKILL.md"))
			if err != nil {
				return nil, err
			}
			skills = append(skills, Skill{Name: name, Path: rel + "/" + name, Hash: hash})
		}
	}
	slices.SortFunc(skills, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return skills, nil
}

// hasFile reports whether a dir of dirs under path holds a readable file.
func hasFile(path string, dirs []string) (bool, error) {
	for _, rel := range dirs {
		names, err := visibleNames(filepath.Join(path, rel))
		if err != nil {
			return false, err
		}
		for _, name := range names {
			hash, err := fileHash(filepath.Join(path, rel, name))
			if err != nil || hash != "" {
				return hash != "", err
			}
		}
	}
	return false, nil
}

// visibleNames lists the names in dir that do not start with a dot, sorted. A missing dir has none.
func visibleNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if missing(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// fileHash follows links and returns the first 12 hex digits of the sha256 of the file, or ""
// for a missing file or a directory.
func fileHash(path string) (string, error) {
	info, err := os.Stat(path)
	if missing(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12], nil
}

// missing reports a path that does not exist, also below a file.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func originName(path string) string {
	url, _ := gitx.Git(path, "remote", "get-url", "origin")
	if url == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(url), ".git")
}

// Brain holds the hashes of the SKILL.md of the brain skills and of the vendored skills by name.
type Brain struct {
	Active   map[string]string
	Vendored map[string]string
}

// brainSkills lists the brain's own skills, the skills of the user in the home, and the
// vendored third-party skills, with hashes.
func brainSkills(root, home string) (Brain, error) {
	active := map[string]string{}
	for _, dir := range []string{filepath.Join(home, "skills", "active"), filepath.Join(root, "skills", "active")} {
		if err := addHashes(active, dir); err != nil {
			return Brain{}, err
		}
	}
	vendored := map[string]string{}
	if err := addHashes(vendored, filepath.Join(root, ".agents", "skills")); err != nil {
		return Brain{}, err
	}
	return Brain{Active: active, Vendored: vendored}, nil
}

func addHashes(hashes map[string]string, dir string) error {
	names, err := visibleNames(dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		if hashes[name], err = fileHash(filepath.Join(dir, name, "SKILL.md")); err != nil {
			return err
		}
	}
	return nil
}

// conflicts finds repo skills that are broken, or that clash with the brain by name or by
// content, and skills-lock.json files that are not JSON.
func conflicts(repos []Repo, brain Brain) []string {
	out := []string{}
	for _, repo := range repos {
		if repo.LockError != "" {
			out = append(out, fmt.Sprintf("broken\t%s/skills-lock.json\t%s", repo.Dir, repo.LockError))
		}
		for _, skill := range repo.Skills {
			if line := skillConflict(repo.Dir, skill, brain); line != "" {
				out = append(out, line)
			}
		}
	}
	return out
}

// skillConflict returns the conflict line of one repo skill, or "" when it has none.
func skillConflict(dir string, skill Skill, brain Brain) string {
	if skill.Hash == "" {
		return fmt.Sprintf("broken\t%s/%s\tno readable SKILL.md", dir, skill.Path)
	}
	if _, ok := brain.Active[skill.Name]; ok {
		return fmt.Sprintf("collision\t%s/%s\tsame name as brain skill %s", dir, skill.Path, skill.Name)
	}
	if hash := brain.Vendored[skill.Name]; hash != "" && hash != skill.Hash {
		return fmt.Sprintf("version\t%s/%s\t%s differs from brain .agents/skills/%s %s", dir, skill.Path, skill.Hash, skill.Name, hash)
	}
	return ""
}
