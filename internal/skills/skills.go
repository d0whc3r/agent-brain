// Package skills links, accepts, and installs skills.
package skills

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

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
)

const (
	// Brain skills carry this prefix, so a session shows which skill came from the brain.
	BrainPrefix = "brain-"
	// Vendored third-party skills are linked under this prefix.
	thirdPartyPrefix = "brain-tp-"
)

// A slug cannot contain a path separator, so the move stays inside the home.
var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// missingError is a missing draft or catalog. It exits 1, as a missing file does.
type missingError struct{ msg string }

func (e missingError) Error() string { return e.msg }
func (e missingError) Unwrap() error { return fs.ErrNotExist }

// RunAccept runs brain accept-skill NAME.
func RunAccept(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return 1, cli.Usage("")
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return 1, cli.Usage("accept-skill needs one NAME")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	if err := AcceptSkill(root, paths.Home(), args[0]); err != nil {
		return 2, err
	}
	return 0, nil
}

// RunLink runs brain link-skills [--apply] --target PATH [--target PATH ...].
func RunLink(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"apply": cli.Bool, "target": cli.List})
	if err != nil {
		return 1, err
	}
	targets := f.List("target")
	switch {
	case len(f.Pos) > 0:
		return 1, cli.Usage("link-skills takes no text")
	case slices.Contains(targets, ""):
		return 1, cli.Usage("flag --target needs a value")
	case len(targets) == 0:
		return 1, cli.Usage("link-skills needs --target PATH")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	lines, err := LinkSkills(root, targets, f.Bool("apply"), paths.Home())
	if err != nil {
		return 2, err
	}
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	return 0, nil
}

// AcceptSkill moves a draft skill of the home to the active skills of the home, commits the
// move in the home repo, and links the skills into the link targets of the brain root.
func AcceptSkill(root, home, name string) error {
	if err := checkSkillName(name); err != nil {
		return err
	}
	draftRel := filepath.Join("skills", "drafts", name)
	activeRel := filepath.Join("skills", "active", name)
	if info, err := os.Lstat(filepath.Join(home, draftRel)); err != nil || !info.IsDir() {
		return missingError{"missing draft: " + name}
	}
	if _, err := os.Lstat(filepath.Join(home, activeRel)); err == nil {
		return errors.New("active skill exists: " + name)
	}
	tracked, err := gitx.Run(home, 0, "ls-files", "-z", "--", draftRel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(home, "skills", "active"), 0o755); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(home, draftRel), filepath.Join(home, activeRel)); err != nil {
		return err
	}
	if err := commitMove(home, name, draftRel, activeRel, tracked != ""); err != nil {
		// A failed commit puts the draft back, so a retry starts clean. The reset only clears
		// the index, and the rename restores the files.
		_, _ = gitx.Run(home, 0, "reset", "-q", "--", draftRel, activeRel)
		if undo := os.Rename(filepath.Join(home, activeRel), filepath.Join(home, draftRel)); undo != nil {
			return errors.Join(err, undo)
		}
		return err
	}
	targets, err := ReadLinkTargets(root)
	if err != nil || len(targets) == 0 {
		return err
	}
	_, err = LinkSkills(root, targets, true, home)
	return err
}

func checkSkillName(name string) error {
	if !namePattern.MatchString(name) {
		return cli.BadName("bad skill name: " + name)
	}
	if !strings.HasPrefix(name, BrainPrefix) || strings.HasPrefix(name, thirdPartyPrefix) {
		return cli.BadName(fmt.Sprintf("skill name needs the %s prefix: %s", BrainPrefix, name))
	}
	return nil
}

// commitMove stages and commits only the moved skill. It does not push.
func commitMove(home, name, draftRel, activeRel string, wasTracked bool) error {
	add := []string{"add", "--", activeRel}
	pathArgs := []string{activeRel}
	if wasTracked {
		add = []string{"add", "-A", "--", draftRel, activeRel}
		pathArgs = []string{draftRel, activeRel}
	}
	if _, err := gitx.Run(home, 0, add...); err != nil {
		return err
	}
	commit := append([]string{"commit", "--no-gpg-sign", "-m", "skill: accept " + name, "--"}, pathArgs...)
	_, err := gitx.Run(home, 0, commit...)
	return err
}

// ReadLinkTargets reads the link paths in mcp/link-targets.txt of root. A missing file means
// no targets. A leading ~/ is the home directory, so the file works on any machine.
func ReadLinkTargets(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, "mcp", "link-targets.txt"))
	if missing(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	targets := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			targets = append(targets, paths.ExpandHome(line))
		}
	}
	return targets, nil
}

// links is what each target gets: the dir that each skill name links to, the names in order,
// and the dirs whose links belong to the brain.
type links struct {
	sources    map[string]string
	names      []string
	sourceDirs []string
	apply      bool
}

// LinkSkills links the brain skills (skills/active), the skills of the user in
// <home>/skills/active when home is set, and the vendored third-party skills into each
// target, and returns one status line for each entry. A vendored skill is linked from a copy
// in .agents/linked named brain-tp-<name>. A target entry that is not a brain link (a folder,
// or a link to somewhere else) belongs to another install, so it is skipped. A brain link
// whose skill is gone is removed, also a link into .agents/skills from an install before the
// prefix, and a dead brain link of a checkout that moved. Each line starts with added,
// updated, unchanged, removed, or skipped. apply writes the links.
func LinkSkills(root string, targets []string, apply bool, home string) ([]string, error) {
	active := filepath.Join(root, "skills", "active")
	vendored := filepath.Join(root, ".agents", "skills")
	linked := filepath.Join(root, ".agents", "linked")
	homeActive := ""
	if home != "" {
		homeActive = filepath.Join(home, "skills", "active")
	}
	sources, err := skillSources(root, active, homeActive, apply)
	if err != nil {
		return nil, err
	}
	l := links{sources: sources, apply: apply, sourceDirs: []string{active}}
	if homeActive != "" {
		l.sourceDirs = append(l.sourceDirs, homeActive)
	}
	l.sourceDirs = append(l.sourceDirs, linked, vendored)
	for name := range sources {
		l.names = append(l.names, name)
	}
	slices.Sort(l.names)
	lines := []string{}
	for _, target := range targets {
		// Stale links go first, so a renamed skill frees its name before the new link.
		removed, err := removeStale(target, l)
		if err != nil {
			return nil, err
		}
		added, err := linkTarget(target, l)
		if err != nil {
			return nil, err
		}
		lines = append(append(lines, removed...), added...)
	}
	return lines, nil
}

// skillSources maps each skill name to the dir its link points at.
func skillSources(root, active, homeActive string, apply bool) (map[string]string, error) {
	vendored := filepath.Join(root, ".agents", "skills")
	linked := filepath.Join(root, ".agents", "linked")
	sources := map[string]string{}
	names, err := skillNames(active)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		sources[name] = filepath.Join(active, name)
	}
	// A skill of the user with the name of a brain skill stays unlinked: the brain skill wins.
	if homeActive != "" {
		if names, err = skillNames(homeActive); err != nil {
			return nil, err
		}
		for _, name := range names {
			if _, taken := sources[name]; !taken {
				sources[name] = filepath.Join(homeActive, name)
			}
		}
	}
	if apply {
		if err := prefixThirdParty(vendored, linked); err != nil {
			return nil, err
		}
		if err := agentSkills(root, linked); err != nil {
			return nil, err
		}
	}
	if names, err = skillNames(vendored); err != nil {
		return nil, err
	}
	for _, name := range names {
		sources[thirdPartyPrefix+name] = filepath.Join(linked, thirdPartyPrefix+name)
	}
	// Each agent gets a skill of the same name that runs it, so a skill is the one entry point.
	agents, err := agentNames(root)
	if err != nil {
		return nil, err
	}
	for _, name := range agents {
		if _, taken := sources[name]; !taken {
			sources[name] = filepath.Join(linked, name)
		}
	}
	return sources, nil
}

func removeStale(target string, l links) ([]string, error) {
	stale, err := staleLinks(target, l)
	if err != nil {
		return nil, err
	}
	lines := []string{}
	for _, dest := range stale {
		lines = append(lines, "removed "+dest)
		if !l.apply {
			continue
		}
		if err := os.Remove(dest); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

func linkTarget(target string, l links) ([]string, error) {
	lines := []string{}
	for _, name := range l.names {
		source := l.sources[name]
		dest := filepath.Join(target, name)
		status, err := linkStatus(source, dest, l.sourceDirs)
		if err != nil {
			return nil, err
		}
		if status == "skipped" {
			lines = append(lines, "skipped "+dest+" (not a brain link)")
			continue
		}
		lines = append(lines, status+" "+dest)
		if !l.apply || status == "unchanged" {
			continue
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			return nil, err
		}
		if err := replaceLink(source, dest); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

func linkStatus(source, dest string, sourceDirs []string) (string, error) {
	foreign, err := isForeign(dest, sourceDirs)
	if err != nil || foreign {
		return "skipped", err
	}
	current, err := os.Readlink(dest)
	switch {
	case missing(err):
		return "added", nil
	case err != nil:
		return "", err
	case current == source:
		return "unchanged", nil
	}
	return "updated", nil
}

// prefixThirdParty copies each vendored skill to linked/brain-tp-<name> and sets that name
// in the frontmatter. The copy is rebuilt on each run, so a skill update reaches it.
func prefixThirdParty(vendored, linked string) error {
	if err := os.MkdirAll(linked, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(linked)
	if err != nil {
		return err
	}
	// Keep linked/opencode-agents and linked/agy-plugin: the install writes them, and
	// OpenCode and agy link into them.
	for _, e := range entries {
		if e.Name() == "opencode-agents" || e.Name() == "agy-plugin" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(linked, e.Name())); err != nil {
			return err
		}
	}
	names, err := skillNames(vendored)
	if err != nil {
		return err
	}
	for _, name := range names {
		dest := filepath.Join(linked, thirdPartyPrefix+name)
		if err := os.CopyFS(dest, os.DirFS(filepath.Join(vendored, name))); err != nil {
			return err
		}
		if err := renameSkill(filepath.Join(dest, "SKILL.md"), thirdPartyPrefix+name); err != nil {
			return err
		}
	}
	return nil
}

var nameLine = regexp.MustCompile(`(?m)^name:[^\r\n]*$`)

// renameSkill sets the first name line of a SKILL.md.
func renameSkill(path, name string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	if loc := nameLine.FindStringIndex(text); loc != nil {
		text = text[:loc[0]] + "name: " + name + text[loc[1]:]
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

func agentNames(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "agents"))
	if missing(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".md"); ok {
			names = append(names, name)
		}
	}
	return names, nil
}

var (
	skillDescription = regexp.MustCompile(`(?m)^skill_description:\s*([^\r\n]*)$`)
	agentDescription = regexp.MustCompile(`(?m)^description:\s*([^\r\n]*)$`)
)

// agentSkills writes linked/<agent>/SKILL.md from templates/agent-skill.md for each agent.
func agentSkills(root, linked string) error {
	names, err := agentNames(root)
	if err != nil || len(names) == 0 {
		return err
	}
	template, err := os.ReadFile(filepath.Join(root, "templates", "agent-skill.md"))
	if err != nil {
		return err
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, "agents", name+".md"))
		if err != nil {
			return err
		}
		// skill_description lets the entry skill trigger on requests that the agent itself waits for.
		description := fmt.Sprintf(`"Run the %s agent."`, name)
		if m := agentDescription.FindStringSubmatch(string(data)); m != nil {
			description = m[1]
		}
		if m := skillDescription.FindStringSubmatch(string(data)); m != nil {
			description = m[1]
		}
		if err := os.MkdirAll(filepath.Join(linked, name), 0o755); err != nil {
			return err
		}
		text := strings.ReplaceAll(string(template), "{{name}}", name)
		text = strings.Replace(text, "{{description}}", description, 1)
		if err := os.WriteFile(filepath.Join(linked, name, "SKILL.md"), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// skillNames lists the directories in dir that hold a SKILL.md, sorted. A missing dir has none.
func skillNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if missing(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		_, err := os.Lstat(filepath.Join(dir, e.Name(), "SKILL.md"))
		if err == nil {
			names = append(names, e.Name())
			continue
		}
		if !missing(err) {
			return nil, err
		}
	}
	return names, nil
}

// isForeign tells whether dest holds something that is not a brain link: a folder, a file,
// or a link to another place. A missing dest and a dead link are free.
func isForeign(dest string, sourceDirs []string) (bool, error) {
	info, err := os.Lstat(dest)
	if missing(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return true, nil
	}
	if dead, err := isDead(dest); err != nil || dead {
		return false, err
	}
	current, err := os.Readlink(dest)
	if err != nil {
		return false, err
	}
	return !slices.Contains(sourceDirs, filepath.Dir(current)), nil
}

func isDead(link string) (bool, error) {
	_, err := os.Stat(link)
	if missing(err) {
		return true, nil
	}
	return false, err
}

// staleLinks returns each link in target to a brain source dir whose skill is gone, and each
// dead link with the brain prefix. Links to other places stay.
func staleLinks(target string, l links) ([]string, error) {
	entries, err := os.ReadDir(target)
	if missing(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 || slices.Contains(l.names, e.Name()) {
			continue
		}
		dest := filepath.Join(target, e.Name())
		dead := false
		if strings.HasPrefix(e.Name(), BrainPrefix) {
			if dead, err = isDead(dest); err != nil {
				return nil, err
			}
		}
		current, err := os.Readlink(dest)
		if err != nil {
			return nil, err
		}
		if dead || slices.Contains(l.sourceDirs, filepath.Dir(current)) {
			out = append(out, dest)
		}
	}
	return out, nil
}

func replaceLink(source, dest string) error {
	if err := os.Remove(dest); err != nil && !missing(err) {
		return err
	}
	return os.Symlink(source, dest)
}

// missing reports a path that does not exist, also below a file.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
