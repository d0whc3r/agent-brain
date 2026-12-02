package skills

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/paths"
)

const skillsUsage = `  brain skills list
  brain skills add SOURCE --skill NAME --kind KIND [--kind KIND] [--apply]
  brain skills check
  brain skills update [--apply]
  brain skills sync
  brain skills remove NAME [--apply]
`

// The version is pinned, so a new release of skills runs only after a deliberate bump.
var skillsRunner = []string{"npx", "-y", "skills@1.10.0"}

// catalog is skills/third-party.json of the brain root.
type catalog struct {
	Agents []string `json:"agents"`
	Skills []row    `json:"skills"`
}

type row struct {
	Name   string   `json:"name"`
	Source string   `json:"source"`
	Kinds  []string `json:"kinds"`
}

type skillsCmd func(f cli.Flags, root string, stdout, stderr io.Writer) (int, error)

var skillsCommands = map[string]skillsCmd{
	"list":   cmdList,
	"check":  cmdCheck,
	"add":    cmdAdd,
	"update": cmdUpdate,
	"sync":   cmdSync,
	"remove": cmdRemove,
}

// Run runs brain skills SUBCOMMAND. A bad command line and a missing file exit 1, and any
// other failure exits 2.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	name, rest := "", args
	if len(args) > 0 {
		name, rest = args[0], args[1:]
	}
	f, err := cli.Parse(rest, map[string]cli.Kind{"skill": cli.List, "kind": cli.List, "apply": cli.Bool})
	var usage *cli.UsageError
	helpOnly := errors.As(err, &usage) && usage.Msg == ""
	if helpOnly || (err == nil && skillsCommands[name] == nil) {
		fmt.Fprint(stderr, "usage:\n"+skillsUsage)
		return 1, nil
	}
	if err != nil {
		return 1, err
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	// A release install has no .git in the brain root: its third-party skills come with the release.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil && name != "list" && name != "check" {
		fmt.Fprintf(stderr, "brain skills %s: third-party skills come with each brain release. Run brain update to get new ones.\n", name)
		return 1, nil
	}
	return skillsCommands[name](f, root, stdout, stderr)
}

func hasExtra(f cli.Flags) bool {
	return len(f.Pos) > 0 || len(f.List("skill")) > 0 || len(f.List("kind")) > 0 || f.Bool("apply")
}

func cmdList(f cli.Flags, root string, stdout, stderr io.Writer) (int, error) {
	if hasExtra(f) {
		fmt.Fprintln(stderr, "list takes no arguments")
		return 1, nil
	}
	c, err := readCatalog(root)
	if err != nil {
		return 2, err
	}
	installed, err := skillNames(filepath.Join(root, ".agents", "skills"))
	if err != nil {
		return 2, err
	}
	for _, r := range c.Skills {
		status := "missing"
		if slices.Contains(installed, r.Name) {
			status = "installed"
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", r.Name, r.Source, strings.Join(r.Kinds, ","), status)
	}
	return 0, nil
}

// cmdCheck prints each catalog or internal skill with no .agents/skills/<name>/SKILL.md.
func cmdCheck(f cli.Flags, root string, stdout, stderr io.Writer) (int, error) {
	if hasExtra(f) {
		fmt.Fprintln(stderr, "check takes no arguments")
		return 1, nil
	}
	rows, err := allRows(root)
	if err != nil {
		return 2, err
	}
	installed, err := skillNames(filepath.Join(root, ".agents", "skills"))
	if err != nil {
		return 2, err
	}
	code := 0
	for _, r := range rows {
		if !slices.Contains(installed, r.Name) {
			fmt.Fprintln(stdout, r.Name)
			code = 1
		}
	}
	return code, nil
}

// addProblem returns the usage error of an add command line, or "" when it is valid.
func addProblem(f cli.Flags) string {
	skill := f.List("skill")
	switch {
	case len(f.Pos) != 1:
		return "add needs one SOURCE argument"
	case len(skill) != 1 || skill[0] == "":
		return "add needs one --skill NAME"
	case len(f.List("kind")) == 0:
		return "add needs one --kind KIND"
	}
	return ""
}

func cmdAdd(f cli.Flags, root string, stdout, stderr io.Writer) (int, error) {
	if problem := addProblem(f); problem != "" {
		fmt.Fprintln(stderr, problem)
		return 1, nil
	}
	c, err := readCatalog(root)
	if err != nil {
		return 2, err
	}
	source, name := f.Pos[0], f.List("skill")[0]
	rows, err := allRows(root)
	if err != nil {
		return 2, err
	}
	if slices.ContainsFunc(rows, func(r row) bool { return r.Name == name }) {
		fmt.Fprintf(stderr, "skill %s already in catalog\n", name)
		return 1, nil
	}
	args := addArgs(source, []string{name})
	fmt.Fprint(stdout, commandLine(args))
	c.Skills = append(c.Skills, row{Name: name, Source: source, Kinds: f.List("kind")})
	return saveIfPassed(root, c, f.Bool("apply"), args, stderr)
}

// saveIfPassed runs args when apply is set, and writes the catalog only when the run passed,
// so a failed install or removal leaves the catalog file unchanged.
func saveIfPassed(root string, c catalog, apply bool, args []string, stderr io.Writer) (int, error) {
	if apply {
		code, err := runSkills(root, args, stderr)
		if err != nil || code != 0 {
			return code, err
		}
	}
	return 0, writeCatalog(root, c)
}

func cmdUpdate(f cli.Flags, root string, stdout, stderr io.Writer) (int, error) {
	if len(f.Pos) > 0 || len(f.List("skill")) > 0 || len(f.List("kind")) > 0 {
		fmt.Fprintln(stderr, "update takes no skill arguments")
		return 1, nil
	}
	runs, err := updateRuns(root)
	if err != nil {
		return 2, err
	}
	if f.Bool("apply") {
		return runEach(root, runs, stdout, stderr)
	}
	for _, args := range runs {
		fmt.Fprint(stdout, commandLine(args))
	}
	return 0, nil
}

func cmdSync(f cli.Flags, root string, stdout, stderr io.Writer) (int, error) {
	if hasExtra(f) {
		fmt.Fprintln(stderr, "sync takes no arguments")
		return 1, nil
	}
	runs, err := updateRuns(root)
	if err != nil {
		return 2, err
	}
	if code, err := runEach(root, runs, stdout, stderr); err != nil || code != 0 {
		return code, err
	}
	targets, err := ReadLinkTargets(root)
	if err != nil {
		return 2, err
	}
	lines, err := LinkSkills(root, targets, true, paths.Home())
	if err != nil {
		return 2, err
	}
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	return 0, nil
}

// updateRuns adds every catalog skill again, one run per source. skills update is not
// used: it adds a changed skill without -a codex --copy, so it links every agent folder it
// finds in HOME, such as .claude/skills.
func updateRuns(root string) ([][]string, error) {
	rows, err := allRows(root)
	if err != nil {
		return nil, err
	}
	sources := []string{}
	names := map[string][]string{}
	for _, r := range rows {
		if names[r.Source] == nil {
			sources = append(sources, r.Source)
		}
		names[r.Source] = append(names[r.Source], r.Name)
	}
	runs := [][]string{}
	for _, source := range sources {
		runs = append(runs, addArgs(source, names[source]))
	}
	return runs, nil
}

// runEach prints and runs each skills run, and stops at the first failure.
func runEach(root string, runs [][]string, stdout, stderr io.Writer) (int, error) {
	for _, args := range runs {
		fmt.Fprint(stdout, commandLine(args))
		if code, err := runSkills(root, args, stderr); err != nil || code != 0 {
			return code, err
		}
	}
	return 0, nil
}

func cmdRemove(f cli.Flags, root string, stdout, stderr io.Writer) (int, error) {
	if len(f.Pos) != 1 || len(f.List("skill")) > 0 || len(f.List("kind")) > 0 {
		fmt.Fprintln(stderr, "remove needs one NAME argument")
		return 1, nil
	}
	name := f.Pos[0]
	c, err := readCatalog(root)
	if err != nil {
		return 2, err
	}
	kept := slices.DeleteFunc(slices.Clone(c.Skills), func(r row) bool { return r.Name == name })
	if len(kept) == len(c.Skills) {
		fmt.Fprintf(stderr, "skill %s not found\n", cli.Quote(name))
		return 1, nil
	}
	c.Skills = kept
	return saveIfPassed(root, c, f.Bool("apply"), []string{"remove", name, "-p", "-y"}, stderr)
}

// addArgs installs with -a codex, which writes only .agents/skills, the folder Codex and
// OpenCode read and agent-brain reads for Claude Code. Without it, skills copies into every
// agent folder it detects.
func addArgs(source string, names []string) []string {
	args := append([]string{"add", source, "--skill"}, names...)
	return append(args, "-a", "codex", "--copy", "-y")
}

// commandLine is the command a person runs. --apply runs the same arguments, through
// BRAIN_SKILLS_BIN when that variable is set.
func commandLine(args []string) string {
	return strings.Join(append(slices.Clone(skillsRunner), args...), " ") + "\n"
}

func readCatalog(root string) (catalog, error) {
	path := filepath.Join(root, "skills", "third-party.json")
	data, err := os.ReadFile(path)
	if missing(err) {
		return catalog{}, missingError{"catalog not found: " + path}
	}
	if err != nil {
		return catalog{}, err
	}
	var c catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return catalog{}, err
	}
	if c.Agents == nil || c.Skills == nil {
		return catalog{}, errors.New("catalog needs agents and skills arrays")
	}
	return c, nil
}

func writeCatalog(root string, c catalog) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return err
	}
	path := filepath.Join(root, "skills", "third-party.json")
	tmp := filepath.Join(filepath.Dir(path), ".third-party-"+randomHex())
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func randomHex() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// allRows returns the catalog skills, then the internal skills of skills/internal.json.
func allRows(root string) ([]row, error) {
	c, err := readCatalog(root)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "skills", "internal.json"))
	if missing(err) {
		return c.Skills, nil
	}
	if err != nil {
		return nil, err
	}
	var internal struct {
		Skills []row `json:"skills"`
	}
	if err := json.Unmarshal(data, &internal); err != nil {
		return nil, err
	}
	if internal.Skills == nil {
		return nil, errors.New("internal.json needs a skills array")
	}
	return append(c.Skills, internal.Skills...), nil
}

// runSkills runs skills with args, copies its stderr, and returns its exit code.
// BRAIN_SKILLS_BIN, when set, is the skills executable and receives args directly.
// npx fails with EBADDEVENGINES in the brain checkout, whose devEngines.packageManager is
// pnpm, so skills runs in a temp dir. The .agents link and the skills-lock.json copy there
// make its project install land in the brain root.
func runSkills(root string, args []string, stderr io.Writer) (int, error) {
	dir, err := os.MkdirTemp("", "brain-skills-")
	if err != nil {
		return 2, err
	}
	defer os.RemoveAll(dir)
	if err := os.MkdirAll(filepath.Join(root, ".agents"), 0o755); err != nil {
		return 2, err
	}
	if err := os.Symlink(filepath.Join(root, ".agents"), filepath.Join(dir, ".agents")); err != nil {
		return 2, err
	}
	lock := filepath.Join(root, "skills-lock.json")
	if err := copyFile(lock, filepath.Join(dir, "skills-lock.json")); err != nil {
		return 2, err
	}
	name, cmdArgs := skillsRunner[0], append(slices.Clone(skillsRunner[1:]), args...)
	if bin := os.Getenv("BRAIN_SKILLS_BIN"); bin != "" {
		name, cmdArgs = bin, args
	}
	cmd := exec.Command(name, cmdArgs...)
	cmd.Dir = dir
	cmd.Stderr = stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode() < 0 {
			return 1, nil
		}
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 2, err
	}
	return 0, copyFile(filepath.Join(dir, "skills-lock.json"), lock)
}

// copyFile copies src to dest. A missing src copies nothing.
func copyFile(src, dest string) error {
	data, err := os.ReadFile(src)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0o644)
}
