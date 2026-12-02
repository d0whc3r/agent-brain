package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
	"github.com/d0whc3r/agent-brain/internal/skills"
)

// Claude tools that an OpenCode subagent turns off when the agent lacks them. The OpenCode
// name of each one is its Claude name in lower case.
var opencodeTools = []string{"Edit", "Write", "Bash", "WebFetch", "WebSearch"}

var agentFile = regexp.MustCompile(`(?s)^---\n(.*?)\n---\n(.*)$`)

// opencodeAgent turns a Claude Code agent file into an OpenCode subagent file. OpenCode takes
// a tools map, so a tool missing from the Claude list is turned off.
func opencodeAgent(text string) (string, error) {
	m := agentFile.FindStringSubmatch(text)
	if m == nil {
		return "", errors.New("agent file has no frontmatter")
	}
	field := func(name string) string {
		f := regexp.MustCompile(`(?m)^` + name + `:\s*(.*)$`).FindStringSubmatch(m[1])
		if f == nil {
			return ""
		}
		return f[1]
	}
	tools := map[string]bool{}
	for _, t := range strings.Split(field("tools"), ",") {
		tools[strings.TrimSpace(t)] = true
	}
	lines := []string{"---", "description: " + field("description"), "mode: subagent", "tools:"}
	for _, tool := range opencodeTools {
		lines = append(lines, "  "+strings.ToLower(tool)+": "+strconv.FormatBool(tools[tool]))
	}
	return strings.Join(lines, "\n") + "\n---\n" + m[2], nil
}

// writeOpencodeAgents rebuilds the OpenCode copies of the agents, which install links.
func writeOpencodeAgents(root string) error {
	out := filepath.Join(root, ".agents", "linked", "opencode-agents")
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	names, err := filepath.Glob(filepath.Join(root, "agents", "*.md"))
	if err != nil {
		return err
	}
	for _, path := range names {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text, err := opencodeAgent(string(data))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := os.WriteFile(filepath.Join(out, filepath.Base(path)), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func agyPluginDir(root string) string {
	return filepath.Join(root, ".agents", "linked", "agy-plugin", "brain")
}

// writeAgyPlugin rebuilds the agy plugin: the MCP servers, the session premises hook, the brain
// instructions as a rule, and links to the skills. agy runs the hook in the plugin folder, so
// each path is absolute.
func (s *setup) writeAgyPlugin(brainHome string) error {
	rows, err := loadCatalog(s.root)
	if err != nil {
		return err
	}
	row, err := findRow(rows, "agy")
	if err != nil {
		return err
	}
	servers := object{}
	for _, name := range serverNames {
		srv := s.server(name)
		srv.Type = ""
		servers = append(servers, member{name, srv})
	}
	handler := object{{"type", "command"}, {"command", s.fillCommand(row.Command)}, {"timeout", timeoutOf(row)}}
	files := []member{
		{"plugin.json", object{{"name", "brain"}, {"version", buildinfo.Version}}},
		{"mcp_config.json", object{{"mcpServers", servers}}},
		{"hooks.json", object{{"brain", object{{row.Event, []any{handler}}}}}},
	}
	out := agyPluginDir(s.root)
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(out, "rules"), 0o755); err != nil {
		return err
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(out, f.key), []byte(formatJSON(f.val)), 0o644); err != nil {
			return err
		}
	}
	block, err := s.instructionsBlock()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "rules", "AGENTS.md"), []byte(block), 0o644); err != nil {
		return err
	}
	_, err = skills.LinkSkills(s.root, []string{filepath.Join(out, "skills")}, true, brainHome)
	return err
}

var (
	releaseHeading = regexp.MustCompile(`^## \[(\d+\.\d+\.\d+)\][^(]*(?:\([^)]*\))?\s*(\(\d{4}-\d{2}-\d{2}\))?`)
	commitLink     = regexp.MustCompile(` \(\[[0-9a-f]{7,40}\]\([^)]*\)\)$`)
	headingMarks   = regexp.MustCompile(`^#+ `)
)

// changesSince returns the CHANGELOG.md lines of each release newer than version: the version
// with its date, then the lines below the heading, with no blank lines, heading marks, or
// commit links.
func changesSince(text, version string) []string {
	var out []string
	newer := false
	for _, l := range strings.Split(text, "\n") {
		if m := releaseHeading.FindStringSubmatch(l); m != nil {
			newer = compareVersions(m[1], version) > 0
			if newer {
				out = append(out, strings.TrimSpace(m[1]+" "+m[2]))
			}
			continue
		}
		if newer && strings.TrimSpace(l) != "" {
			out = append(out, commitLink.ReplaceAllString(headingMarks.ReplaceAllString(l, ""), ""))
		}
	}
	return out
}

func compareVersions(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range 3 {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p - q
		}
	}
	return 0
}
