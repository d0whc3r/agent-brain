package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
)

// TestMain serves a child MCP server when BRAIN_MCP_TEST names one, so the tests can spawn this
// binary as "brain mcp": serve is the real server, version a different build, and tools a server
// without premise_list.
func TestMain(m *testing.M) {
	mode := os.Getenv("BRAIN_MCP_TEST")
	if mode == "" {
		os.Exit(m.Run())
	}
	if mode == "version" {
		buildinfo.Version = "other"
	}
	if mode != "tools" {
		code, _ := Run(nil, os.Stdout, os.Stderr)
		os.Exit(code)
	}
	exe, _ := executable()
	server, err := newServer(exe)
	if err != nil {
		os.Exit(2)
	}
	server.RemoveTools("premise_list")
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		os.Exit(1)
	}
}

// useHome points BRAIN_HOME at a new temp dir until the test ends.
func useHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("BRAIN_HOME", root)
	return root
}

// connect runs a server for the build file exe in memory and returns a client session.
func connect(t *testing.T, exe string) *mcp.ClientSession {
	t.Helper()
	server, err := newServer(exe)
	if err != nil {
		t.Fatal(err)
	}
	serverT, clientT := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := server.Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0.0.1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func buildFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain")
	if err := os.WriteFile(path, []byte("build one"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

type toolRes struct {
	isError bool
	text    string
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) toolRes {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := ""
	if len(res.Content) > 0 {
		if block, ok := res.Content[0].(*mcp.TextContent); ok {
			text = block.Text
		}
	}
	return toolRes{isError: res.IsError, text: text}
}

// callTool runs one call on a new server, as a fresh client does.
func callTool(t *testing.T, name string, args map[string]any) toolRes {
	t.Helper()
	return call(t, connect(t, buildFile(t)), name, args)
}

// A failed call returns a tool error, so the model can read the message and correct the call.
func wantToolError(t *testing.T, res toolRes, pattern string) {
	t.Helper()
	if !res.isError || !regexp.MustCompile(pattern).MatchString(res.text) {
		t.Errorf("want tool error matching %q, got %+v", pattern, res)
	}
}

func decode[T any](t *testing.T, res toolRes) T {
	t.Helper()
	if res.isError {
		t.Fatalf("tool error: %s", res.text)
	}
	var v T
	if err := json.Unmarshal([]byte(res.text), &v); err != nil {
		t.Fatalf("%s: %v", res.text, err)
	}
	return v
}

func TestMCPAddAndList(t *testing.T) {
	useHome(t)
	wantToolError(t, callTool(t, "premise_add", map[string]any{"text": "Rule without a repo", "strength": "always", "scope": "*"}), "repos")
	add := callTool(t, "premise_add", map[string]any{"text": "New RPC lands in service-a", "strength": "always", "scope": "*", "repos": []string{"repo-a"}})
	if add.isError {
		t.Fatal(add.text)
	}
	wantToolError(t, callTool(t, "premise_update", map[string]any{"id": "new-rpc-lands-in-service-a", "repos": []string{}}), "repos")
	items := decode[[]premiseOut](t, callTool(t, "premise_list", map[string]any{}))
	want := []premiseOut{{ID: "new-rpc-lands-in-service-a", Text: "New RPC lands in service-a", Strength: "always", Scope: "*", Repos: []string{"repo-a"}, Status: "active", Seen: []string{}}}
	if !slices.EqualFunc(items, want, func(a, b premiseOut) bool { return sameOut(a, b) }) {
		t.Errorf("list = %+v", items)
	}
}

func sameOut(a, b premiseOut) bool {
	same, _ := sameJSON(a, b)
	return same
}

func TestMCPCandidate(t *testing.T) {
	useHome(t)
	callTool(t, "premise_add", map[string]any{"id": "maybe", "text": "Maybe rule", "strength": "never", "scope": "*", "repos": []string{"*"}, "status": "candidate"})
	if got := callTool(t, "premise_list", map[string]any{}).text; got != "[]" {
		t.Errorf("list = %s", got)
	}
	seen := callTool(t, "premise_seen", map[string]any{"id": "maybe", "repo": "repo-a", "origin": "defect", "date": "2026-10-24"})
	if seen.isError {
		t.Fatal(seen.text)
	}
	got := decode[[]premiseOut](t, callTool(t, "premise_list", map[string]any{"status": "candidate"}))
	if len(got) != 1 || !slices.Equal(got[0].Seen, []string{"2026-10-24 repo-a defect"}) {
		t.Errorf("candidates = %+v", got)
	}
	callTool(t, "premise_update", map[string]any{"id": "maybe", "status": "active"})
	if n := len(decode[[]premiseOut](t, callTool(t, "premise_list", map[string]any{}))); n != 1 {
		t.Errorf("active = %d", n)
	}
}

func TestMCPRejectsUnknownScope(t *testing.T) {
	root := useHome(t)
	if err := os.WriteFile(filepath.Join(root, "brain.config.json"), []byte(`{"scopes":{"personal":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rule := map[string]any{"id": "scoped", "text": "Scoped rule", "strength": "always", "scope": "unknown", "repos": []string{"repo-a"}}
	wantToolError(t, callTool(t, "premise_add", rule), "scope")
	rule["scope"] = "personal"
	callTool(t, "premise_add", rule)
	wantToolError(t, callTool(t, "premise_update", map[string]any{"id": "scoped", "scope": "unknown"}), "scope")
	if got := decode[getOut](t, callTool(t, "premise_get", map[string]any{"id": "scoped"})); got.Scope != "personal" {
		t.Errorf("scope = %q", got.Scope)
	}
}

func TestMCPChecksAdvertisedInputs(t *testing.T) {
	useHome(t)
	wantToolError(t, callTool(t, "premise_list", map[string]any{"status": "dropped"}), "status")
	wantToolError(t, callTool(t, "premise_list", map[string]any{"scop": "personal"}), "scop|additional")
	wantToolError(t, callTool(t, "premise_list", map[string]any{"repo": 5}), "repo")
	wantToolError(t, callTool(t, "premise_add", map[string]any{"text": "x", "strength": "always", "scope": "*", "repos": []string{""}}), "repos")
	callTool(t, "premise_add", map[string]any{"id": "rule", "text": "Rule", "strength": "always", "scope": "*", "repos": []string{"*"}})
	wantToolError(t, callTool(t, "premise_seen", map[string]any{"id": "rule", "origin": "correction"}), "repo")
	if got := decode[getOut](t, callTool(t, "premise_get", map[string]any{"id": "rule"})); len(got.Seen) != 0 {
		t.Errorf("seen = %v", got.Seen)
	}
}

func TestMCPGetReturnsBody(t *testing.T) {
	root := useHome(t)
	callTool(t, "premise_add", map[string]any{"id": "rule", "text": "Rule", "strength": "always", "scope": "*", "repos": []string{"*"}})
	f, err := os.OpenFile(filepath.Join(root, "memory", "premises", "rule.md"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\nWhy: a reason.\n\nSkip generated files.\n")
	f.Close()
	if got := decode[getOut](t, callTool(t, "premise_get", map[string]any{"id": "rule"})); got.Body != "Why: a reason.\n\nSkip generated files." {
		t.Errorf("body = %q", got.Body)
	}
	listed := decode[[]map[string]any](t, callTool(t, "premise_list", map[string]any{}))
	if _, ok := listed[0]["body"]; ok {
		t.Error("list has body")
	}
}

// The repeat hint is optional: a model failure goes in repeat_error, and the premise stays added.
func TestMCPAddReportsModelFailure(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":"model not found"}`))
	}))
	t.Cleanup(model.Close)
	root := useHome(t)
	config := `{"decide":{"model":"test-model","url":"` + model.URL + `/v1/systemone"}}`
	if err := os.WriteFile(filepath.Join(root, "brain.config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	rule := map[string]any{"strength": "always", "scope": "*", "repos": []string{"*"}, "id": "first", "text": "First rule"}
	callTool(t, "premise_add", rule)
	rule["id"], rule["text"] = "second", "Second rule"
	got := decode[addOut](t, callTool(t, "premise_add", rule))
	if got.ID != "second" || got.RepeatError != "model not found" {
		t.Errorf("add = %+v", got)
	}
	if n := len(decode[[]premiseOut](t, callTool(t, "premise_list", map[string]any{}))); n != 2 {
		t.Errorf("list = %d", n)
	}
}

func TestMCPDeleteRemovesUnparsableNote(t *testing.T) {
	root := useHome(t)
	premises := filepath.Join(root, "memory", "premises")
	os.MkdirAll(premises, 0o755)
	if err := os.WriteFile(filepath.Join(premises, "broken.md"), []byte("---\nid: [broken\n---\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := callTool(t, "premise_delete", map[string]any{"id": "broken"})
	if res.isError || !strings.Contains(res.text, "raw note") {
		t.Errorf("delete = %+v", res)
	}
	if names := dirNames(t, premises); len(names) != 0 {
		t.Errorf("premises = %v", names)
	}
	if names := dirNames(t, filepath.Join(root, "memory", "dropped")); !slices.Equal(names, []string{"broken.md"}) {
		t.Errorf("dropped = %v", names)
	}
	callTool(t, "premise_add", map[string]any{"id": "rule", "text": "Rule", "strength": "always", "scope": "*", "repos": []string{"*"}})
	got := decode[premiseOut](t, callTool(t, "premise_delete", map[string]any{"id": "rule"}))
	if got.ID != "rule" || got.Text != "Rule" || got.Status != "dropped" {
		t.Errorf("delete = %+v", got)
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestRunningMCPRejectsOldCode(t *testing.T) {
	useHome(t)
	exe := buildFile(t)
	cs := connect(t, exe)
	if before := call(t, cs, "premise_list", map[string]any{}); before.isError {
		t.Fatal(before.text)
	}
	if err := os.WriteFile(exe, []byte("build two"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantToolError(t, call(t, cs, "premise_list", map[string]any{}), "(?i)reconnect")
}

func TestToolsKeepSchemaBytes(t *testing.T) {
	tools, err := premiseTools()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	want := []string{"premise_list", "premise_get", "premise_add", "premise_update", "premise_seen", "premise_delete", "premise_search"}
	if !slices.Equal(names, want) {
		t.Errorf("names = %v", names)
	}
	data, err := json.Marshal(tools[0].InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), `{"type":"object","additionalProperties":false,"properties":{"repo":`) {
		t.Errorf("schema = %s", data)
	}
}

func TestVersion(t *testing.T) {
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = "dev", "unknown" })
	if got := version(); got != "dev+unknown" {
		t.Errorf("version = %q", got)
	}
	buildinfo.Version, buildinfo.Commit = "1.2.3", "0123456789abcdef"
	if got := version(); got != "1.2.3+0123456789ab" {
		t.Errorf("version = %q", got)
	}
}

// helper returns a command that runs this test binary as "brain mcp" in mode.
func helper(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	exe, err := executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "mcp")
	cmd.Env = append(os.Environ(), "BRAIN_MCP_TEST="+mode)
	return cmd
}

func TestMCPStdio(t *testing.T) {
	useHome(t)
	cmd := helper(t, "serve")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"0.0.1"}}}`
	stdin.Write([]byte(init + "\n"))
	lines := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		lines <- line
	}()
	var line string
	select {
	case line = <-lines:
	case <-time.After(2 * time.Second):
		t.Fatalf("no stdio response: stderr=%q", stderr.String())
	}
	var msg struct {
		ID     int `json:"id"`
		Result struct {
			ServerInfo mcp.Implementation `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	if msg.ID != 1 || msg.Result.ServerInfo.Name != "brain-premises" {
		t.Errorf("initialize = %s", line)
	}
	stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Errorf("exit: %v, stderr=%q", err, stderr.String())
	}
}
