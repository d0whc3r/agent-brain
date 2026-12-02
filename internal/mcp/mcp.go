// Package mcp serves and checks the premise MCP server.
package mcp

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/decide"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premise"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

const serverName = "brain-premises"

const instructions = `Premises are user rules stored as Markdown, shared by the CLI and Obsidian.
Run brain scope in the working repo, then call premise_list with that repo and scope.
Apply every active always and never premise; quote each one you apply. Search results are incomplete and cannot replace premise_list.
Before you report a finding from a premise, call premise_get and read its body: the reason and the exceptions.
Strength interprets the text: always requires it; never forbids the action described by the text; prefer is a default.
A candidate is not an applicable rule. Search includes candidates to detect repeats; use premise_seen to record an observed repeat.
An explicit lasting instruction can become active. Other corrections start as candidates. Do not store ephemeral session facts as premises.
Use premise_add, premise_update, and premise_delete for changes, including changes requested through Obsidian. Deletion archives the note.
The source field links the decision evidence; it is not another rule. Read it when the rule needs context.
Search matches literal text or an id, not semantic similarity or translation. Use short terms in the stored language.
Obsidian and general memory search are browsing tools, not authorities for premise status or scope.`

const driftText = "Brain code changed after this server started. Reconnect brain-premises to load the current version."

// toolsJSON is the tool contract: names, descriptions, annotations, and input schemas.
//
//go:embed tools.json
var toolsJSON []byte

// Run serves the premise MCP server on stdio, or checks a fresh server with "check".
// Any failure is exit 1.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) > 1 || (len(args) == 1 && args[0] != "check") {
		return 1, cli.Usage("")
	}
	if err := runMCP(args, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1, nil
	}
	return 0, nil
}

func runMCP(args []string, stdout io.Writer) error {
	exe, err := executable()
	if err != nil {
		return err
	}
	if len(args) == 1 {
		root, err := paths.Root()
		if err != nil {
			return err
		}
		got, err := checkMCP(exe, root, paths.Home())
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s %s: %d tools and shared store match\n", serverName, got.version, len(got.tools))
		return nil
	}
	server, err := newServer(exe)
	if err != nil {
		return err
	}
	return server.Run(context.Background(), &mcp.StdioTransport{})
}

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// version is the build version with the short commit as semver build metadata.
func version() string {
	return buildinfo.Version + "+" + buildinfo.Short()
}

// premiseTools returns the tools of tools.json. Each InputSchema stays raw JSON, so tools/list
// publishes it with its key order.
func premiseTools() ([]*mcp.Tool, error) {
	var tools []struct {
		mcp.Tool
		InputSchema json.RawMessage `json:"inputSchema"`
	}
	if err := json.Unmarshal(toolsJSON, &tools); err != nil {
		return nil, err
	}
	out := make([]*mcp.Tool, len(tools))
	for i, t := range tools {
		t.Tool.InputSchema = t.InputSchema
		out[i] = &t.Tool
	}
	return out, nil
}

// newServer registers each premise tool. A change of the file at exe fails each later call.
func newServer(exe string) (*mcp.Server, error) {
	b, err := newBuild(exe)
	if err != nil {
		return nil, err
	}
	tools, err := premiseTools()
	if err != nil {
		return nil, err
	}
	// Empty capabilities drop the default logging capability; the SDK adds tools.
	opts := &mcp.ServerOptions{Instructions: instructions, Capabilities: &mcp.ServerCapabilities{}}
	server := mcp.NewServer(&mcp.Implementation{Name: serverName, Version: version()}, opts)
	for _, tool := range tools {
		schema := &jsonschema.Schema{}
		if err := json.Unmarshal(tool.InputSchema.(json.RawMessage), schema); err != nil {
			return nil, err
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			return nil, err
		}
		server.AddTool(tool, toolHandler(b, tool.Name, resolved))
	}
	return server, nil
}

func toolHandler(b *build, name string, schema *jsonschema.Resolved) mcp.ToolHandler {
	return func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		changed, err := b.changed()
		if err != nil {
			return errorResult(err.Error()), nil
		}
		if changed {
			return errorResult(driftText), nil
		}
		raw := req.Params.Arguments
		if len(raw) == 0 || string(raw) == "null" {
			raw = json.RawMessage("{}")
		}
		var instance any
		if err := json.Unmarshal(raw, &instance); err != nil {
			return errorResult(err.Error()), nil
		}
		if err := schema.Validate(instance); err != nil {
			return errorResult(fmt.Sprintf("Input validation error: Invalid arguments for tool %s: %v", name, err)), nil
		}
		var args callArgs
		if err := json.Unmarshal(raw, &args); err != nil {
			return errorResult(err.Error()), nil
		}
		store, err := premise.Open(paths.Home())
		if err != nil {
			return errorResult(err.Error()), nil
		}
		value, err := handlers[name](store, args)
		if err != nil {
			return errorResult(err.Error()), nil
		}
		text, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil
	}
}

func errorResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// build hashes the executable at start, and again on a call after its size or mtime changed.
type build struct {
	path  string
	start string

	mu    sync.Mutex
	size  int64
	mtime time.Time
	hash  string
}

func newBuild(path string) (*build, error) {
	b := &build{path: path}
	if _, err := b.changed(); err != nil {
		return nil, err
	}
	b.start = b.hash
	return b, nil
}

func (b *build) changed() (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	info, err := os.Stat(b.path)
	if err != nil {
		return false, err
	}
	if b.hash != "" && info.Size() == b.size && info.ModTime().Equal(b.mtime) {
		return b.hash != b.start, nil
	}
	data, err := os.ReadFile(b.path)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(data)
	b.size, b.mtime, b.hash = info.Size(), info.ModTime(), hex.EncodeToString(sum[:])
	return b.start != "" && b.hash != b.start, nil
}

// callArgs holds the arguments of every tool. A nil pointer is an omitted field.
type callArgs struct {
	ID       string   `json:"id"`
	Text     *string  `json:"text"`
	Strength *string  `json:"strength"`
	Scope    *string  `json:"scope"`
	Repos    []string `json:"repos"`
	Source   *string  `json:"source"`
	Status   *string  `json:"status"`
	Repo     string   `json:"repo"`
	Origin   string   `json:"origin"`
	Date     string   `json:"date"`
	Query    string   `json:"query"`
}

// premiseOut is a premise on the wire, in the key order of the JS server.
type premiseOut struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	Strength string   `json:"strength"`
	Scope    string   `json:"scope"`
	Repos    []string `json:"repos"`
	Status   string   `json:"status"`
	Source   string   `json:"source"`
	Seen     []string `json:"seen"`
}

type addOut struct {
	premiseOut
	RepeatOf    *decide.Repeat `json:"repeat_of,omitempty"`
	RepeatError string         `json:"repeat_error,omitempty"`
}

type getOut struct {
	premiseOut
	Body string `json:"body"`
}

type rawDropOut struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Note   string `json:"note"`
}

var handlers = map[string]func(*premise.Store, callArgs) (any, error){
	"premise_list": func(store *premise.Store, args callArgs) (any, error) {
		status := "active"
		if args.Status != nil {
			status = *args.Status
		}
		return listOut(store.List(premise.Filter{Repo: args.Repo, Scope: args.Scope, Status: status}))
	},
	"premise_get": func(store *premise.Store, args callArgs) (any, error) {
		p, err := store.Get(args.ID)
		if err != nil {
			return nil, err
		}
		return getOut{premiseOut: oneOut(p), Body: p.Body}, nil
	},
	"premise_add":    addPremise,
	"premise_update": updatePremise,
	"premise_seen": func(store *premise.Store, args callArgs) (any, error) {
		p, err := store.See(args.ID, args.Date, args.Repo, args.Origin)
		if err != nil {
			return nil, err
		}
		return oneOut(p), nil
	},
	"premise_delete": func(store *premise.Store, args callArgs) (any, error) {
		p, err := store.Delete(args.ID)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return rawDropOut{ID: args.ID, Status: "dropped", Note: "The frontmatter did not parse, so the raw note was archived."}, nil
		}
		p.Status = "dropped"
		return oneOut(*p), nil
	},
	"premise_search": func(store *premise.Store, args callArgs) (any, error) {
		return listOut(store.Search(args.Query, premise.Filter{Repo: args.Repo, Scope: args.Scope, Status: deref(args.Status)}))
	},
}

// addPremise keeps the premise when the repeat hint fails, and reports the failure in repeat_error.
func addPremise(store *premise.Store, args callArgs) (any, error) {
	added, err := store.Add(premise.Premise{
		ID:       args.ID,
		Text:     deref(args.Text),
		Strength: deref(args.Strength),
		Scope:    deref(args.Scope),
		Repos:    args.Repos,
		Source:   deref(args.Source),
		Status:   deref(args.Status),
	})
	if err != nil {
		return nil, err
	}
	out := addOut{premiseOut: oneOut(added)}
	config, err := scope.Load(paths.Home())
	if err != nil {
		out.RepeatError = err.Error()
		return out, nil
	}
	repeat, err := decide.RepeatOf(config, store, added)
	if err != nil {
		out.RepeatError = err.Error()
		return out, nil
	}
	out.RepeatOf = repeat
	return out, nil
}

// updatePremise changes only the fields that args sets. The schema allows no seen field.
func updatePremise(store *premise.Store, args callArgs) (any, error) {
	p, err := store.Update(args.ID, premise.Changes{
		Text:     args.Text,
		Strength: args.Strength,
		Scope:    args.Scope,
		Repos:    args.Repos,
		Status:   args.Status,
		Source:   args.Source,
	})
	if err != nil {
		return nil, err
	}
	return oneOut(p), nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func listOut(premises []premise.Premise, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	out := []premiseOut{}
	for _, p := range premises {
		out = append(out, oneOut(p))
	}
	return out, nil
}

func oneOut(p premise.Premise) premiseOut {
	out := premiseOut{ID: p.ID, Text: p.Text, Strength: p.Strength, Scope: p.Scope, Repos: p.Repos, Status: p.Status, Source: p.Source, Seen: p.Seen}
	if out.Repos == nil {
		out.Repos = []string{}
	}
	if out.Seen == nil {
		out.Seen = []string{}
	}
	return out
}
