package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type result struct {
	code           int
	stdout, stderr string
}

// invoke runs brain skills with args. An error is written on stderr with its exit code, as main does.
func invoke(t *testing.T, args ...string) result {
	t.Helper()
	var stdout, stderr strings.Builder
	code, err := Run(args, &stdout, &stderr)
	if err != nil {
		stderr.WriteString(err.Error() + "\n")
	}
	return result{code, stdout.String(), stderr.String()}
}

func seedCatalog(t *testing.T, root string, rows []row) string {
	t.Helper()
	data, err := json.MarshalIndent(catalog{Agents: []string{"claude-code", "opencode", "codex"}, Skills: rows}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data) + "\n"
	put(t, filepath.Join(root, "skills", "third-party.json"), text)
	return text
}

func readCatalogFile(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "skills", "third-party.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// useFakeSkills makes root the brain root and home, and sets BRAIN_SKILLS_BIN to a script
// that logs its arguments, its cwd, and exits with code. It returns the log path.
func useFakeSkills(t *testing.T, root string, code int) string {
	t.Helper()
	log := filepath.Join(root, "skills-log.txt")
	bin := filepath.Join(root, "fake-bin", "skills-bin")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nls -a >> '" + log + ".cwd'\n"
	if code != 0 {
		script += "echo 'install failed' >&2\nexit " + string(rune('0'+code)) + "\n"
	}
	put(t, bin, script)
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, log, "")
	put(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	t.Setenv("BRAIN_ROOT", root)
	t.Setenv("BRAIN_HOME", root)
	t.Setenv("BRAIN_SKILLS_BIN", bin)
	return log
}

func readLog(t *testing.T, log string) string {
	t.Helper()
	data, _ := os.ReadFile(log)
	return string(data)
}

func skill(t *testing.T, root, name string) {
	t.Helper()
	put(t, filepath.Join(root, ".agents", "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: test\n---\n")
}

var twoRows = []row{
	{Name: "alpha-skill", Source: "example/skills-a", Kinds: []string{"review"}},
	{Name: "beta-skill", Source: "example/skills-a", Kinds: []string{"proto", "review"}},
}

func TestSkillsListMarksInstalled(t *testing.T) {
	root := t.TempDir()
	seedCatalog(t, root, twoRows)
	skill(t, root, "beta-skill")
	log := useFakeSkills(t, root, 0)
	want := result{0, "alpha-skill\texample/skills-a\treview\tmissing\nbeta-skill\texample/skills-a\tproto,review\tinstalled\n", ""}
	if got := invoke(t, "list"); got != want {
		t.Errorf("list = %+v", got)
	}
	if readLog(t, log) != "" {
		t.Error("list ran skills")
	}
}

func TestSkillsCheck(t *testing.T) {
	root := t.TempDir()
	before := seedCatalog(t, root, twoRows)
	skill(t, root, "alpha-skill")
	useFakeSkills(t, root, 0)
	if got := invoke(t, "check"); got != (result{1, "beta-skill\n", ""}) {
		t.Errorf("check = %+v", got)
	}
	if readCatalogFile(t, root) != before {
		t.Error("check changed the catalog")
	}
	skill(t, root, "beta-skill")
	if got := invoke(t, "check"); got != (result{0, "", ""}) {
		t.Errorf("check = %+v", got)
	}
}

const addLine = "npx -y skills@1.10.0 add owner/repo --skill demo-skill -a codex --copy -y\n"

func TestSkillsAddWithoutApply(t *testing.T) {
	root := t.TempDir()
	seedCatalog(t, root, twoRows[:1])
	log := useFakeSkills(t, root, 0)
	if got := invoke(t, "add", "owner/repo", "--skill", "demo-skill", "--kind", "go", "--kind", "proto"); got != (result{0, addLine, ""}) {
		t.Errorf("add = %+v", got)
	}
	var c catalog
	if err := json.Unmarshal([]byte(readCatalogFile(t, root)), &c); err != nil {
		t.Fatal(err)
	}
	if want := (row{Name: "demo-skill", Source: "owner/repo", Kinds: []string{"go", "proto"}}); len(c.Skills) != 2 || !reflect.DeepEqual(c.Skills[1], want) {
		t.Errorf("skills = %+v", c.Skills)
	}
	if readLog(t, log) != "" {
		t.Error("add without --apply ran skills")
	}
}

func TestAddRefusesKnownSkill(t *testing.T) {
	root := t.TempDir()
	before := seedCatalog(t, root, twoRows[:1])
	put(t, filepath.Join(root, "skills", "internal.json"), `{"skills":[{"name":"brain-dod"}]}`)
	log := useFakeSkills(t, root, 0)
	for _, name := range []string{"alpha-skill", "brain-dod"} {
		if got := invoke(t, "add", "other/repo", "--skill", name, "--kind", "go", "--apply"); got != (result{1, "", "skill " + name + " already in catalog\n"}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if readCatalogFile(t, root) != before || readLog(t, log) != "" {
		t.Error("a refused add changed something")
	}
}

func TestSkillsAddApplyRunsBin(t *testing.T) {
	root := t.TempDir()
	seedCatalog(t, root, []row{})
	put(t, filepath.Join(root, "skills-lock.json"), "{}\n")
	log := useFakeSkills(t, root, 0)
	if got := invoke(t, "add", "owner/repo", "--skill", "demo-skill", "--kind", "review", "--apply"); got != (result{0, addLine, ""}) {
		t.Errorf("add = %+v", got)
	}
	if got := readLog(t, log); got != "add owner/repo --skill demo-skill -a codex --copy -y\n" {
		t.Errorf("log = %q", got)
	}
	// skills runs outside the brain root, with .agents and skills-lock.json of the root.
	cwd := readLog(t, log+".cwd")
	if !strings.Contains(cwd, ".agents\n") || !strings.Contains(cwd, "skills-lock.json\n") || strings.Contains(cwd, "skills-log.txt") {
		t.Errorf("cwd = %q", cwd)
	}
}

func TestSkillsAddApplyFailureKeepsCatalog(t *testing.T) {
	root := t.TempDir()
	before := seedCatalog(t, root, twoRows[:1])
	useFakeSkills(t, root, 3)
	got := invoke(t, "add", "owner/repo", "--skill", "demo-skill", "--kind", "review", "--apply")
	if got.code != 3 || got.stderr != "install failed\n" {
		t.Errorf("add = %+v", got)
	}
	if readCatalogFile(t, root) != before {
		t.Error("a failed add changed the catalog")
	}
}

var updateRows = []row{
	{Name: "alpha-skill", Source: "example/skills-a", Kinds: []string{"review"}},
	{Name: "beta-skill", Source: "example/skills-a", Kinds: []string{"review"}},
	{Name: "gamma-skill", Source: "example/skills-b", Kinds: []string{"review"}},
}

const updateArgs = "add example/skills-a --skill alpha-skill beta-skill -a codex --copy -y\nadd example/skills-b --skill gamma-skill -a codex --copy -y\n"

func TestSkillsUpdate(t *testing.T) {
	root := t.TempDir()
	seedCatalog(t, root, updateRows)
	log := useFakeSkills(t, root, 0)
	printed := "npx -y skills@1.10.0 " + strings.ReplaceAll(strings.TrimSuffix(updateArgs, "\n"), "\n", "\nnpx -y skills@1.10.0 ") + "\n"
	if got := invoke(t, "update"); got != (result{0, printed, ""}) {
		t.Errorf("update = %+v", got)
	}
	if readLog(t, log) != "" {
		t.Error("update without --apply ran skills")
	}
	if got := invoke(t, "update", "--apply"); got != (result{0, printed, ""}) {
		t.Errorf("update --apply = %+v", got)
	}
	if got := readLog(t, log); got != updateArgs {
		t.Errorf("log = %q", got)
	}
}

func TestSkillsRemove(t *testing.T) {
	root := t.TempDir()
	seedCatalog(t, root, []row{updateRows[0], updateRows[2]})
	log := useFakeSkills(t, root, 0)
	if got := invoke(t, "remove", "not-there"); got != (result{1, "", "skill \"not-there\" not found\n"}) {
		t.Errorf("remove missing = %+v", got)
	}
	if got := invoke(t, "remove", "alpha-skill"); got != (result{0, "", ""}) {
		t.Errorf("remove = %+v", got)
	}
	if got := invoke(t, "remove", "gamma-skill", "--apply"); got != (result{0, "", ""}) {
		t.Errorf("remove --apply = %+v", got)
	}
	var c catalog
	if err := json.Unmarshal([]byte(readCatalogFile(t, root)), &c); err != nil || len(c.Skills) != 0 {
		t.Errorf("catalog = %+v, %v", c, err)
	}
	if got := readLog(t, log); got != "remove gamma-skill -p -y\n" {
		t.Errorf("log = %q", got)
	}
}

func TestSkillsUsageAndMissingCatalog(t *testing.T) {
	root := t.TempDir()
	useFakeSkills(t, root, 0)
	if got := invoke(t, "bogus"); got != (result{1, "", "usage:\n" + skillsUsage}) {
		t.Errorf("bogus = %+v", got)
	}
	if got := invoke(t, "list", "extra"); got != (result{1, "", "list takes no arguments\n"}) {
		t.Errorf("list extra = %+v", got)
	}
	got := invoke(t, "list")
	if !strings.HasPrefix(got.stderr, "catalog not found: ") {
		t.Errorf("list = %+v", got)
	}
}

func TestSkillsChangesNeedADevRoot(t *testing.T) {
	root := t.TempDir()
	seedCatalog(t, root, twoRows)
	skill(t, root, "alpha-skill")
	skill(t, root, "beta-skill")
	log := useFakeSkills(t, root, 0)
	if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "owner/repo", "--skill", "demo-skill", "--kind", "review"}, {"update"}, {"sync"}, {"remove", "alpha-skill"}} {
		want := result{1, "", "brain skills " + args[0] + ": third-party skills come with each brain release. Run brain update to get new ones.\n"}
		if got := invoke(t, args...); got != want {
			t.Errorf("%v = %+v", args, got)
		}
	}
	if got := invoke(t, "check"); got.code != 0 {
		t.Errorf("check = %+v", got)
	}
	if got := invoke(t, "list"); got.code != 0 || got.stdout == "" {
		t.Errorf("list = %+v", got)
	}
	if readLog(t, log) != "" {
		t.Error("a release root ran skills")
	}
}
