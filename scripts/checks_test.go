package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/d0whc3r/agent-brain/internal/frontmatter"
)

// These tests run each check script in a fixture folder that holds a copy of the script and
// only the files that the case needs.

const premisesLine = "Premises are rules. Skills are workflows. Engram is the session log.\n"

var snippetPath = filepath.Join("templates", "home", "mcp", "chrome-devtools.json")

func readRepo(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// fixture makes a folder with a copy of scripts/<script> and the files.
func fixture(t *testing.T, script string, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "scripts", script), readRepo(t, filepath.Join("scripts", script)))
	for path, text := range files {
		writeFile(t, filepath.Join(root, path), text)
	}
	return root
}

func check(t *testing.T, root, script string) result {
	t.Helper()
	cmd := exec.Command("/bin/bash", filepath.Join(root, "scripts", script))
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code, stdout.String(), stderr.String()}
}

func assertPasses(t *testing.T, r result, ok string) {
	t.Helper()
	if r.code != 0 || r.stdout != ok+"\n" {
		t.Errorf("exit %d, stdout %q, stderr %s", r.code, r.stdout, r.stderr)
	}
}

func assertFails(t *testing.T, r result, message, ok string) {
	t.Helper()
	if r.code != 1 || !strings.Contains(r.stderr, message) || strings.Contains(r.stdout, ok) {
		t.Errorf("want exit 1 and %q, got exit %d, stdout %q, stderr %s", message, r.code, r.stdout, r.stderr)
	}
}

func layoutFixture(t *testing.T, agents *string, ignore string) string {
	t.Helper()
	files := map[string]string{"templates/home/gitignore": ignore}
	if agents != nil {
		files["AGENTS.md"] = *agents
	}
	return fixture(t, "check-layout.sh", files)
}

func TestLayoutPrintsOkAndKeepsScreenshots(t *testing.T) {
	line := premisesLine
	root := layoutFixture(t, &line, "memory/sessions/screenshots/*\n")
	shot := filepath.Join(root, "memory", "sessions", "screenshots", "shot.png")
	writeFile(t, shot, "existing screenshot")

	assertPasses(t, check(t, root, "check-layout.sh"), "layout ok")

	if data, err := os.ReadFile(shot); err != nil || string(data) != "existing screenshot" {
		t.Errorf("screenshot changed: %q, %v", data, err)
	}
}

func TestLayoutReportsEachProblem(t *testing.T) {
	other := "# Agents\n"
	line := premisesLine
	cases := []struct {
		name    string
		agents  *string
		ignore  string
		message string
	}{
		{"AGENTS.md without the line", &other, "memory/sessions/screenshots/*\n", "AGENTS.md is missing the premises line"},
		{"no AGENTS.md", nil, "memory/sessions/screenshots/*\n", "AGENTS.md is missing the premises line"},
		{"screenshots not ignored", &line, "", "templates/home/gitignore does not ignore memory/sessions/screenshots/check.png"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := check(t, layoutFixture(t, c.agents, c.ignore), "check-layout.sh")
			assertFails(t, r, c.message, "layout ok")
			if r.stdout != "" {
				t.Errorf("stdout: %q", r.stdout)
			}
		})
	}
}

func TestGitKeepsRulesAndSkipsCaptures(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".gitignore"), readRepo(t, "templates/home/gitignore"))
	shared := []string{
		"memory/premises/global-rule.md",
		"memory/premises/personal-rule.md",
		"memory/premises/work-rule.md",
		"memory/premises/candidate.md",
		"memory/premises/.gitkeep",
		"memory/decisions/.gitkeep",
		"memory/decisions/capture.md",
		"memory/dropped/.gitkeep",
		"memory/dropped/old-rule.md",
		"memory/patterns/.gitkeep",
		"memory/sessions/.gitkeep",
		"memory/sessions/screenshots/.gitkeep",
	}
	local := []string{
		"memory/patterns/draft.md",
		"memory/sessions/review.md",
		"memory/sessions/screenshots/shot.png",
		"memory/sessions/screenshots/nested/shot.png",
		"memory/workspace/audit.md",
		"memory/splits/plan.md",
		"memory/future/nested/note.md",
		"memory/note.md",
	}
	for _, path := range append(slices.Clone(shared), local...) {
		writeFile(t, filepath.Join(root, path), path)
	}
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "add", "memory")

	tracked := strings.Split(strings.TrimRight(gitIn(t, root, "ls-files", "-z", "memory"), "\x00"), "\x00")
	slices.Sort(tracked)
	slices.Sort(shared)
	if !slices.Equal(tracked, shared) {
		t.Errorf("tracked %q, want %q", tracked, shared)
	}
}

// A new home has no decision notes, so a starter premise that names a source links to nothing.
func TestStarterPremisesNameNoSource(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("..", "templates", "home", "memory", "premises", "*.md"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no starter premise: %v", err)
	}
	for _, name := range names {
		fields, err := frontmatter.Fields(readRepo(t, strings.TrimPrefix(name, "../")))
		if err != nil {
			t.Fatal(name, err)
		}
		if status := frontmatter.Scalar(fields["status"]); status != "candidate" {
			t.Errorf("%s: status %q", name, status)
		}
		if source := frontmatter.Scalar(fields["source"]); source != "" {
			t.Errorf("%s: source %s", name, source)
		}
	}
}

// Premise docs-summary-first: a doc with this many ## sections, or an agent file longer than
// agentFileLines, links every section from a table of contents above the first ## heading.
const (
	minSections    = 4
	agentFileLines = 100
)

var (
	agentFile  = regexp.MustCompile(`(^|/)(SKILL|AGENTS|CLAUDE)\.md$|^agents/`)
	fenceLine  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	anchorLink = regexp.MustCompile(`\]\(#([^)\s]+)\)`)
	slugDrop   = regexp.MustCompile(`[^\pL\pN\s_-]`)
	slugSpace  = regexp.MustCompile(`\s`)
)

// sections returns the ## headings outside code fences and the lead text above the first one.
func sections(text string) (headings []string, lead string) {
	var leadLines []string
	fence := ""
	for line := range strings.SplitSeq(text, "\n") {
		mark := fenceLine.FindStringSubmatch(line)
		switch {
		case mark != nil && fence == "":
			fence = mark[1]
		case mark != nil && mark[1][0] == fence[0] && len(mark[1]) >= len(fence) && strings.TrimSpace(mark[2]) == "":
			fence = ""
		case fence == "" && strings.HasPrefix(line, "## "):
			headings = append(headings, line[3:])
		}
		if len(headings) == 0 {
			leadLines = append(leadLines, line)
		}
	}
	return headings, strings.Join(leadLines, "\n")
}

// slugs builds the GitHub anchors of the headings, with -1, -2 for a repeated heading.
func slugs(headings []string) []string {
	seen := map[string]int{}
	out := make([]string, 0, len(headings))
	for _, h := range headings {
		base := slugSpace.ReplaceAllString(slugDrop.ReplaceAllString(strings.ToLower(strings.TrimSpace(h)), ""), "-")
		count := seen[base]
		seen[base] = count + 1
		if count == 0 {
			out = append(out, base)
		} else {
			out = append(out, base+"-"+strconv.Itoa(count))
		}
	}
	return out
}

// contentsProblems returns nil when the file needs no table of contents.
func contentsProblems(path, text string) []string {
	headings, lead := sections(text)
	long := len(strings.Split(text, "\n")) > agentFileLines
	if agentFile.MatchString(path) && !long || !agentFile.MatchString(path) && len(headings) < minSections {
		return nil
	}
	anchors := slugs(headings)
	links := map[string]bool{}
	for _, m := range anchorLink.FindAllStringSubmatch(lead, -1) {
		links[m[1]] = true
	}
	problems := []string{}
	for _, slug := range anchors {
		if !links[slug] {
			problems = append(problems, path+": no contents link to #"+slug)
		}
	}
	for link := range links {
		if !slices.Contains(anchors, link) {
			problems = append(problems, path+": #"+link+" is no ## heading")
		}
	}
	return problems
}

func TestDocsLinkSectionsFromContents(t *testing.T) {
	if got := slugs([]string{"2. Install once", "`brain next`", "Steps", "Steps"}); !slices.Equal(got, []string{"2-install-once", "brain-next", "steps", "steps-1"}) {
		t.Errorf("slugs: %q", got)
	}
	listed := gitIn(t, "..", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.md")
	// The index still lists a file that the work tree deleted until someone stages the delete.
	deleted := strings.Split(gitIn(t, "..", "ls-files", "-z", "--deleted", "--", "*.md"), "\x00")
	checked := 0
	var problems []string
	for path := range strings.SplitSeq(listed, "\x00") {
		// release-please writes CHANGELOG.md, so a table of contents there breaks at the next release.
		if path == "" || path == "CHANGELOG.md" || strings.HasPrefix(path, ".agents/") || slices.Contains(deleted, path) {
			continue
		}
		found := contentsProblems(path, readRepo(t, path))
		if found != nil {
			checked++
			problems = append(problems, found...)
		}
	}
	if checked == 0 {
		t.Error("no file needs a table of contents, so the check tests nothing")
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestCheckPathsPassesWithoutHomePaths(t *testing.T) {
	root := fixture(t, "check-paths.sh", map[string]string{
		"AGENTS.md":     "Run brain root. Use ~/.claude and $HOME/.codex.\n",
		"docs/guide.md": "plain text\n",
		// Only instruction files count, so a home path in code is out of scope.
		"internal/tool.go": "const path = \"/Users/alice/x\"\n",
	})

	r := check(t, root, "check-paths.sh")

	assertPasses(t, r, "paths ok")
	if r.stderr != "" {
		t.Errorf("stderr: %s", r.stderr)
	}
}

func TestCheckPathsFindsEachHomePath(t *testing.T) {
	root := fixture(t, "check-paths.sh", map[string]string{
		"AGENTS.md":                      "see /Users/alice/notes\n",
		"docs/guide.md":                  "ok\nsee /home/bob/x\n",
		"skills/active/brain-x/SKILL.md": "/Users/carol/y\n",
		"memory/premises/rule.md":        "fine\n",
	})

	r := check(t, root, "check-paths.sh")

	assertFails(t, r, "absolute home path found", "paths ok")
	for _, hit := range []string{"AGENTS.md:1:see /Users/alice/notes", "docs/guide.md:2:see /home/bob/x", "skills/active/brain-x/SKILL.md:1:"} {
		if !strings.Contains(r.stdout, hit) {
			t.Errorf("stdout lacks %q: %s", hit, r.stdout)
		}
	}
}

func TestCheckPathsFailsWhenFoldersAreMissing(t *testing.T) {
	root := fixture(t, "check-paths.sh", map[string]string{"AGENTS.md": "see /Users/alice/notes\n"})

	assertFails(t, check(t, root, "check-paths.sh"), "absolute home path found", "paths ok")
}

func TestCheckPathsFailsWithoutFiles(t *testing.T) {
	root := fixture(t, "check-paths.sh", nil)

	assertFails(t, check(t, root, "check-paths.sh"), "no instruction files", "paths ok")
}

// snippetsFixture copies the repo MCP snippets, and the chrome-devtools template when text is not nil.
func snippetsFixture(t *testing.T, text *string) string {
	t.Helper()
	files := map[string]string{}
	if text != nil {
		files[snippetPath] = *text
	}
	names, err := filepath.Glob(filepath.Join("..", "mcp", "snippets", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		files[filepath.Join("mcp", "snippets", filepath.Base(name))] = readRepo(t, strings.TrimPrefix(name, "../"))
	}
	root := fixture(t, "check-snippets.sh", files)
	gitIn(t, root, "init", "-q")
	return root
}

func TestCheckSnippetsPassesTheRepoSnippet(t *testing.T) {
	snippet := readRepo(t, snippetPath)
	root := snippetsFixture(t, &snippet)
	writeFile(t, filepath.Join(root, "mcp", "snippets", "obsidian.key"), "secret")

	assertPasses(t, check(t, root, "check-snippets.sh"), "snippets ok")
}

func TestCheckSnippetsReportsEachProblem(t *testing.T) {
	snippet := readRepo(t, snippetPath)
	cases := []struct {
		name, text, message string
	}{
		{"no statistics flag", strings.Replace(snippet, `"--no-usage-statistics",`, "", 1), "is missing: --no-usage-statistics"},
		{"no header redaction", strings.Replace(snippet, `"--redact-network-headers",`, "", 1), "is missing: --redact-network-headers"},
		{"other profile", strings.Replace(snippet, "${HOME}/.local/share", "/tmp", 1), "is missing: ${HOME}/.local/share"},
		{"isolated", strings.Replace(snippet, `"-y",`, `"-y", "--isolated",`, 1), "contains --isolated"},
		{"auto connect", strings.Replace(snippet, `"-y",`, `"-y", "--autoConnect",`, 1), "contains --autoConnect"},
	}
	t.Run("missing file", func(t *testing.T) {
		assertFails(t, check(t, snippetsFixture(t, nil), "check-snippets.sh"), "missing "+snippetPath, "snippets ok")
	})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.text == snippet {
				t.Fatal("the case does not change the snippet")
			}
			assertFails(t, check(t, snippetsFixture(t, &c.text), "check-snippets.sh"), c.message, "snippets ok")
		})
	}
}

func TestCheckSnippetsRejectsNodeAndTrackedKey(t *testing.T) {
	snippet := readRepo(t, snippetPath)
	t.Run("node snippet", func(t *testing.T) {
		root := snippetsFixture(t, &snippet)
		writeFile(t, filepath.Join(root, "mcp", "snippets", "brain-premises.json"), `{ "command": "node", "args": ["bin/brain.mjs", "mcp"] }`)
		assertFails(t, check(t, root, "check-snippets.sh"), "mcp/snippets/brain-premises.json runs node", "snippets ok")
	})
	t.Run("tracked key", func(t *testing.T) {
		root := snippetsFixture(t, &snippet)
		writeFile(t, filepath.Join(root, "mcp", "snippets", "obsidian.key"), "secret")
		gitIn(t, root, "add", "mcp/snippets/obsidian.key")
		assertFails(t, check(t, root, "check-snippets.sh"), "mcp/snippets/obsidian.key is tracked by git", "snippets ok")
	})
}

// skillsFixture copies the files that check-skills.sh reads.
func skillsFixture(t *testing.T) string {
	t.Helper()
	root := fixture(t, "check-skills.sh", nil)
	for _, dir := range []string{"skills", "agents", "templates", filepath.Join("scripts", "fixtures")} {
		if out, err := exec.Command("cp", "-R", filepath.Join("..", dir), filepath.Join(root, filepath.Dir(dir))+"/").CombinedOutput(); err != nil {
			t.Fatalf("cp %s: %v %s", dir, err, out)
		}
	}
	return root
}

func skill(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\nBody.\n"
}

func edit(t *testing.T, root, path string, change func(string) string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, path), change(string(data)))
}

func TestCheckSkillsPassesTheRepoSkills(t *testing.T) {
	assertPasses(t, check(t, skillsFixture(t), "check-skills.sh"), "skills ok")
}

func TestCheckSkillsReportsEachProblem(t *testing.T) {
	cases := []struct {
		name    string
		change  func(t *testing.T, root string)
		message string
	}{
		{"missing required file", func(t *testing.T, root string) { os.Remove(filepath.Join(root, "templates", "agent-skill.md")) },
			"missing templates/agent-skill.md"},
		{"skill folder without SKILL.md", func(t *testing.T, root string) {
			os.Mkdir(filepath.Join(root, "skills", "active", "brain-empty"), 0o755)
		},
			"missing skills/active/brain-empty/SKILL.md"},
		{"skill without prefix", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "skills/active/review/SKILL.md"), skill("review", "Does one thing."))
		}, "skills/active/review/SKILL.md: a brain skill name starts with brain-"},
		{"third-party prefix", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "skills/active/brain-tp-x/SKILL.md"), skill("brain-tp-x", "Does one thing."))
		}, "starts with brain- and not brain-tp-"},
		{"agent without prefix", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "agents/reviewer.md"), "---\nname: reviewer\n---\n")
		}, "agents/reviewer.md: an agent name starts with brain-"},
		{"skill with an agent name", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "skills/active/brain-reviewer/SKILL.md"), skill("brain-reviewer", "Does one thing."))
		}, "skills/active/brain-reviewer has the name of an agent"},
		{"missing rule text", func(t *testing.T, root string) {
			edit(t, root, "agents/brain-reviewer.md", func(s string) string { return strings.ReplaceAll(s, "premise_list", "list") })
		}, "agents/brain-reviewer.md is missing: premise_list"},
		{"missing slash flag", func(t *testing.T, root string) {
			edit(t, root, "skills/active/brain-learn/SKILL.md", func(s string) string { return strings.Replace(s, `opencode/slash: "true"`, "", 1) })
		}, `skills/active/brain-learn/SKILL.md is missing: opencode/slash: "true"`},
		{"write into active skills", func(t *testing.T, root string) {
			edit(t, root, "skills/active/brain-garden/SKILL.md", func(s string) string { return s + "\nWrite the new skill to skills/active.\n" })
		}, "has write and skills/active on one line"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := skillsFixture(t)
			c.change(t, root)
			assertFails(t, check(t, root, "check-skills.sh"), c.message, "skills ok")
		})
	}
}

// skillProblem returns what is wrong with the frontmatter of the SKILL.md at path, or "": the
// name is the folder name, and the description has 1 to 1024 characters.
func skillProblem(path, text string) string {
	fields, err := frontmatter.Fields(text)
	if _, ok := fields["name"]; err != nil || !ok {
		return "bad frontmatter in " + path
	}
	name := frontmatter.Scalar(fields["name"])
	if name != filepath.Base(filepath.Dir(path)) {
		if name == "" {
			name = "empty"
		}
		return "name mismatch in " + path + ": frontmatter is " + name
	}
	description := strings.TrimSpace(frontmatter.Scalar(fields["description"]))
	if description == "" {
		return path + " has no description"
	}
	if utf8.RuneCountInString(description) > 1024 {
		return path + " description is longer than 1024 characters"
	}
	return ""
}

func TestActiveSkillsHaveValidFrontmatter(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("..", "skills", "active", "*", "SKILL.md"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no active skills: %v", err)
	}
	for _, name := range names {
		path := strings.TrimPrefix(name, "../")
		if problem := skillProblem(path, readRepo(t, path)); problem != "" {
			t.Error(problem)
		}
	}
}

func TestSkillProblemReportsEachProblem(t *testing.T) {
	path := "skills/active/brain-x/SKILL.md"
	cases := []struct{ name, text, want string }{
		{"valid", skill("brain-x", "Does one thing."), ""},
		{"name mismatch", skill("brain-y", "Does one thing."), "name mismatch in " + path + ": frontmatter is brain-y"},
		{"no description", "---\nname: brain-x\n---\n", path + " has no description"},
		{"long description", skill("brain-x", strings.Repeat("a", 1025)), "description is longer than 1024 characters"},
		{"invalid YAML", "---\nname: [brain-x\n---\n", "bad frontmatter in " + path},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := skillProblem(path, c.text); !strings.Contains(got, c.want) || (c.want == "") != (got == "") {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
