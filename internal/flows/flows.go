// Package flows matches the flows to the repo state.
package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/decide"
	"github.com/d0whc3r/agent-brain/internal/frontmatter"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premise"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

// Flow is one flows/*.md note. Fields holds its frontmatter, and the body holds the steps.
type Flow struct {
	Name   string
	File   string
	Fields map[string]*yaml.Node
}

// Match is a flow that matches the repo state, with the number of signals it lists.
type Match struct {
	Flow
	Score int
}

// Context is the state of a repo that the flows match against.
type Context struct {
	Repo      string   `json:"repo"`
	Scope     string   `json:"scope"`
	Top       string   `json:"top"`
	Branch    string   `json:"branch"`
	Ticket    string   `json:"ticket"`
	OnMain    bool     `json:"onMain"`
	Dirty     bool     `json:"dirty"`
	Untracked int      `json:"untracked"`
	Behind    int      `json:"behind"`
	Ahead     int      `json:"ahead"`
	Changed   []string `json:"changed"`
	Kinds     []string `json:"kinds"`
	PR        string   `json:"pr"`
	Worktrees int      `json:"worktrees"`
}

// The signals a flow can require in its frontmatter, each with its test against the repo
// state. Every listed signal must match. YAML reads dirty and behind as booleans, so the
// tests compare them as text.
var signals = []string{"scopes", "repos", "kinds", "branch", "dirty", "pr", "behind"}

func matches(signal string, want *yaml.Node, ctx Context) bool {
	switch signal {
	case "scopes":
		return slices.Contains(frontmatter.List(want), "*") || slices.Contains(frontmatter.List(want), ctx.Scope)
	case "repos":
		return slices.Contains(frontmatter.List(want), "*") || slices.Contains(frontmatter.List(want), ctx.Repo)
	case "kinds":
		return slices.ContainsFunc(frontmatter.List(want), func(k string) bool { return slices.Contains(ctx.Kinds, k) })
	case "branch":
		return frontmatter.Scalar(want) == branchKind(ctx.OnMain)
	case "dirty":
		return frontmatter.Scalar(want) == strconv.FormatBool(ctx.Dirty)
	case "pr":
		return slices.Contains(frontmatter.List(want), ctx.PR)
	case "behind":
		return frontmatter.Scalar(want) == strconv.FormatBool(ctx.Behind > 0)
	}
	return false
}

func branchKind(onMain bool) string {
	if onMain {
		return "main"
	}
	return "feature"
}

// listed reports whether a flow sets a signal: a missing key or an empty string sets nothing.
func listed(n *yaml.Node) bool {
	if n == nil {
		return false
	}
	return n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" || n.Value != ""
}

// MatchFlows keeps each flow whose listed signals all match, most specific first.
func MatchFlows(flows []Flow, ctx Context) []Match {
	out := []Match{}
	for _, flow := range flows {
		score := 0
		ok := true
		for _, signal := range signals {
			want := flow.Fields[signal]
			if !listed(want) {
				continue
			}
			score++
			ok = ok && matches(signal, want, ctx)
		}
		if ok {
			out = append(out, Match{Flow: flow, Score: score})
		}
	}
	slices.SortStableFunc(out, func(a, b Match) int {
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// LoadFlows reads flows/*.md of the brain, then of the home. A home flow with the name of a
// brain flow replaces it. An empty home reads only the brain. File is the absolute path of the flow.
func LoadFlows(brain, home string, stderr io.Writer) ([]Flow, error) {
	roots := []string{brain}
	if home != "" {
		roots = append(roots, home)
	}
	byName := map[string]Flow{}
	for _, root := range roots {
		flows, err := readFlows(filepath.Join(root, "flows"), stderr)
		if err != nil {
			return nil, err
		}
		for _, flow := range flows {
			byName[flow.Name] = flow
		}
	}
	out := make([]Flow, 0, len(byName))
	for _, flow := range byName {
		out = append(out, flow)
	}
	slices.SortFunc(out, func(a, b Flow) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// The session context prints the flow name, so a name is a slug and carries no other text.
var flowName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func readFlows(dir string, stderr io.Writer) ([]Flow, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	flows := []Flow{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") || name == "README.md" {
			continue
		}
		file := filepath.Join(dir, name)
		fields := frontmatter.ReadFields(file, stderr)
		flow := Flow{Name: frontmatter.Scalar(fields["name"]), File: file, Fields: fields}
		if flow.Name == "" {
			flow.Name = strings.TrimSuffix(name, ".md")
		}
		if !flowName.MatchString(flow.Name) {
			fmt.Fprintf(stderr, "skip %s: flow name must match %s\n", file, flowName.String())
			continue
		}
		flows = append(flows, flow)
	}
	return flows, nil
}

var (
	migrationPath = regexp.MustCompile(`(^|/)(alembic/versions|migrations)/`)
	// Dependency manifests and lockfiles.
	depsPath  = regexp.MustCompile(`(^|/)(package\.json|pnpm-lock\.yaml|package-lock\.json|yarn\.lock|go\.mod|go\.sum|pyproject\.toml|uv\.lock|poetry\.lock|requirements[\w.-]*\.txt)$`)
	testPath  = regexp.MustCompile(`(_test\.go|\.test\.[jt]sx?|\.spec\.[jt]sx?|(^|/)tests?/)`)
	kindByExt = map[string]string{"go": "go", "py": "python", "proto": "proto", "ts": "ui", "tsx": "ui", "jsx": "ui", "js": "ui", "md": "docs"}
)

// KindsOf maps changed paths to the flow kinds: go, python, proto, ui, migration, docs, test, deps.
func KindsOf(changed []string) []string {
	kinds := []string{}
	add := func(kind string) {
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	for _, path := range changed {
		if migrationPath.MatchString(path) {
			add("migration")
		}
		if depsPath.MatchString(path) {
			add("deps")
		}
		if testPath.MatchString(path) {
			add("test")
		}
		ext := path[strings.LastIndex(path, ".")+1:]
		if kind, ok := kindByExt[ext]; ok {
			add(kind)
		}
	}
	slices.Sort(kinds)
	return kinds
}

const prTimeout = 8 * time.Second

// prState reads the pull request of the branch. It returns "unknown" when gh is missing or
// fails for another reason than no pull request, so no pr matcher matches.
func prState(cwd string) string {
	ctx, cancel := context.WithTimeout(context.Background(), prTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "pr", "view", "--json", "state,isDraft,reviewDecision,number")
	cmd.Dir = cwd
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if strings.Contains(stderr.String(), "no pull requests found") {
			return "none"
		}
		return "unknown"
	}
	var pr struct {
		State          string `json:"state"`
		IsDraft        bool   `json:"isDraft"`
		ReviewDecision string `json:"reviewDecision"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return "unknown"
	}
	switch {
	case pr.State != "OPEN":
		return "none"
	case pr.IsDraft:
		return "draft"
	case pr.ReviewDecision == "CHANGES_REQUESTED":
		return "changes_requested"
	case pr.ReviewDecision == "APPROVED":
		return "approved"
	}
	return "open"
}

var ticketPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]+-\d+`)

// RepoContext reads the state of the repo at cwd. It returns false outside a git repo.
// config names the scope of the repo. withPR asks gh for the pull request state, which calls the network.
func RepoContext(cwd string, config scope.Config, withPR bool) (Context, bool) {
	top, ok := gitx.Git(cwd, "rev-parse", "--show-toplevel")
	if !ok {
		return Context{}, false
	}
	found := scope.ResolveRepo(top, config)
	branch, _ := gitx.Git(top, "branch", "--show-current")
	status := statusOf(top)
	base := BaseRef(top)
	changed := []string{}
	// With no base there is no fork point, so only the work tree changes count.
	if base != "" {
		committed, _ := gitx.Git(top, "diff", "--name-only", "-z", base+"...HEAD")
		changed = append(changed, nonEmpty(strings.Split(committed, "\x00"))...)
	}
	untracked := 0
	for _, entry := range status {
		changed = append(changed, entry.path)
		if entry.code == "??" {
			untracked++
		}
	}
	slices.Sort(changed)
	changed = slices.Compact(changed)
	behind, ahead := BehindAhead(top, base)
	pr := "none"
	if withPR {
		pr = prState(top)
	}
	worktrees, _ := gitx.Git(top, "worktree", "list", "--porcelain")
	count := 0
	for line := range strings.SplitSeq(worktrees, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			count++
		}
	}
	return Context{
		Repo:      found.Repo,
		Scope:     found.Scope,
		Top:       top,
		Branch:    branch,
		Ticket:    strings.ToUpper(ticketPattern.FindString(branch)),
		OnMain:    IsDefaultBranch(top, branch, OriginHead(top)),
		Dirty:     len(status) > 0,
		Untracked: untracked,
		Behind:    behind,
		Ahead:     ahead,
		Changed:   changed,
		Kinds:     KindsOf(changed),
		PR:        pr,
		Worktrees: count,
	}, true
}

func nonEmpty(items []string) []string {
	return slices.DeleteFunc(items, func(s string) bool { return s == "" })
}

type statusEntry struct{ code, path string }

// statusOf lists the changed and untracked paths of the work tree with their status code.
func statusOf(top string) []statusEntry {
	out, _ := gitx.Git(top, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	entries := nonEmpty(strings.Split(out, "\x00"))
	status := []statusEntry{}
	for i := 0; i < len(entries); i++ {
		if len(entries[i]) < 4 {
			continue
		}
		code := entries[i][:2]
		status = append(status, statusEntry{code: code, path: entries[i][3:]})
		// With -z, a rename or copy gives the destination followed by the old path.
		if strings.ContainsAny(code, "RC") {
			i++
		}
	}
	return status
}

// BehindAhead counts the commits of base that HEAD lacks, and the commits of HEAD that base lacks.
func BehindAhead(top, base string) (behind, ahead int) {
	out, ok := gitx.Git(top, "rev-list", "--left-right", "--count", base+"...HEAD")
	if !ok {
		return 0, 0
	}
	counts := strings.Fields(out)
	if len(counts) != 2 {
		return 0, 0
	}
	behind, _ = strconv.Atoi(counts[0])
	ahead, _ = strconv.Atoi(counts[1])
	return behind, ahead
}

// OriginHead is the branch that origin/HEAD points to, such as origin/main, or "" in a clone
// without origin/HEAD, as after git remote add.
func OriginHead(cwd string) string {
	head, _ := gitx.Git(cwd, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	return head
}

// IsDefaultBranch tells whether branch is the default branch of the repo: the branch of
// head, the OriginHead of the repo, or main or master in a clone without origin/HEAD.
func IsDefaultBranch(cwd, branch, head string) bool {
	if head == "" {
		return branch == "main" || branch == "master"
	}
	return branch == strings.TrimPrefix(head, "origin/")
}

// BaseRef names the remote default branch that feature branches start from, or "" when the
// repo has no such branch, as a repo with no origin.
func BaseRef(top string) string {
	if head := OriginHead(top); head != "" {
		return head
	}
	for _, ref := range []string{"origin/main", "origin/master"} {
		if _, ok := gitx.Git(top, "rev-parse", "--verify", "--quiet", ref); ok {
			return ref
		}
	}
	return ""
}

// RunNext reads the repo state at --cwd (default: the current directory) and lists the flows
// that match it, most specific first.
func RunNext(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"json": cli.Bool, "no-pr": cli.Bool, "cwd": cli.String, "request": cli.String})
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
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	home := paths.Home()
	config, err := scope.Load(home)
	if err != nil {
		return 2, err
	}
	ctx, ok := RepoContext(cwd, config, !f.Bool("no-pr"))
	if !ok {
		fmt.Fprintf(stderr, "not a git repo: %s\n", cwd)
		return 1, nil
	}
	flows, err := LoadFlows(root, home, stderr)
	if err != nil {
		return 2, err
	}
	matched := MatchFlows(flows, ctx)
	store, err := premise.Open(home)
	if err != nil {
		return 2, err
	}
	store.Warn = stderr
	premises, err := store.List(premise.Filter{Repo: ctx.Repo, Scope: &ctx.Scope, Status: "active"})
	if err != nil {
		return 2, err
	}
	request := f.Str("request")
	var suggested *decide.Suggestion
	if request != "" {
		suggested = suggest(config, ctx, request, matched, stderr)
	}
	if f.Bool("json") {
		return 0, writeNextJSON(stdout, ctx, premises, matched, request, suggested)
	}
	writeNextText(stdout, ctx, premises, matched, suggested)
	return 0, nil
}

// suggest asks the local model for a flow. A model failure prints a warning and suggests nothing.
func suggest(config scope.Config, ctx Context, request string, matched []Match, stderr io.Writer) *decide.Suggestion {
	choices := make([]decide.Flow, len(matched))
	for i, m := range matched {
		choices[i] = decide.Flow{Name: m.Name, Description: frontmatter.Scalar(m.Fields["description"])}
	}
	suggested, err := decide.SuggestFlow(config, ctx, request, choices)
	if err != nil {
		fmt.Fprintf(stderr, "local model: %v\n", err)
		return nil
	}
	return suggested
}

func writeNextText(w io.Writer, ctx Context, premises []premise.Premise, matched []Match, suggested *decide.Suggestion) {
	ticket := ""
	if ctx.Ticket != "" {
		ticket = " (" + ctx.Ticket + ")"
	}
	branch := ctx.Branch
	if branch == "" {
		branch = "detached"
	}
	state := "clean"
	if ctx.Dirty {
		state = "dirty"
	}
	fmt.Fprintf(w, "repo %s, scope %s, branch %s%s, ahead %d, behind %d, %s, pr %s, worktrees %d\n",
		ctx.Repo, orDash(ctx.Scope), branch, ticket, ctx.Ahead, ctx.Behind, state, ctx.PR, ctx.Worktrees)
	fmt.Fprintf(w, "kinds: %s; %d active premises\n", orDash(strings.Join(ctx.Kinds, ", ")), len(premises))
	for i, m := range matched {
		fmt.Fprintf(w, "%d. %s: %s\n", i+1, m.Name, frontmatter.Scalar(m.Fields["description"]))
	}
	if suggested != nil {
		fmt.Fprintf(w, "suggested by the local model: %s (confidence %.2f)\n", suggested.Flow, suggested.Confidence)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func writeNextJSON(w io.Writer, ctx Context, premises []premise.Premise, matched []Match, request string, suggested *decide.Suggestion) error {
	ids := make([]string, len(premises))
	for i, p := range premises {
		ids[i] = p.ID
	}
	flows := make([]object, len(matched))
	for i, m := range matched {
		flows[i] = flowObject(m)
	}
	out := object{{"context", ctx}, {"premises", ids}, {"flows", flows}}
	if request != "" {
		out = out.set("suggested", suggested)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// flowObject is the flow as JSON: every frontmatter key in file order, then name, file, and
// score, as the spread of the fields into a new object orders them.
func flowObject(m Match) object {
	keys := make([]string, 0, len(m.Fields))
	for key := range m.Fields {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b string) int {
		na, nb := m.Fields[a], m.Fields[b]
		if na.Line != nb.Line {
			return na.Line - nb.Line
		}
		return na.Column - nb.Column
	})
	out := object{}
	for _, key := range keys {
		out = out.set(key, nodeValue(m.Fields[key]))
	}
	return out.set("name", m.Name).set("file", m.File).set("score", m.Score)
}

// nodeValue is the YAML value as JSON.parse of the JS brain sees it. A date stays text.
func nodeValue(n *yaml.Node) any {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := object{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			out = out.set(n.Content[i].Value, nodeValue(n.Content[i+1]))
		}
		return out
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, item := range n.Content {
			out[i] = nodeValue(item)
		}
		return out
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return n.Value
	}
	if _, isTime := v.(time.Time); isTime {
		return n.Value
	}
	return v
}

type field struct {
	key   string
	value any
}

// object is a JSON object that keeps its key order.
type object []field

// set replaces the value of key in place, or appends key.
func (o object) set(key string, value any) object {
	i := slices.IndexFunc(o, func(f field) bool { return f.key == key })
	if i < 0 {
		return append(o, field{key, value})
	}
	o[i].value = value
	return o
}

func (o object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteString(cli.Quote(f.key))
		buf.WriteByte(':')
		value, err := marshal(f.value)
		if err != nil {
			return nil, err
		}
		buf.Write(value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// RunFlows prints the name, the model, and the description of each flow.
func RunFlows(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	flows, err := LoadFlows(root, paths.Home(), stderr)
	if err != nil {
		return 2, err
	}
	for _, flow := range flows {
		model := "-"
		if n := flow.Fields["model"]; n != nil && n.ShortTag() != "!!null" {
			model = frontmatter.Scalar(n)
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", flow.Name, model, frontmatter.Scalar(flow.Fields["description"]))
	}
	return 0, nil
}
