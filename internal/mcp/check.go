package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/d0whc3r/agent-brain/internal/premise"
)

type checkResult struct {
	version string
	tools   []string
}

// checkMCP starts exe mcp with BRAIN_ROOT and BRAIN_HOME, and checks the wire contract and the
// shared store at home without writing a premise.
func checkMCP(exe, root, home string) (checkResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.Command(exe, "mcp")
	cmd.Env = append(os.Environ(), "BRAIN_ROOT="+root, "BRAIN_HOME="+home)
	client := mcp.NewClient(&mcp.Implementation{Name: "brain-check", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return checkResult{}, err
	}
	defer session.Close()
	got, err := checkContract(ctx, session)
	if err != nil {
		return checkResult{}, err
	}
	return got, checkStore(ctx, session, home)
}

// checkContract fails when the server version or the tool list differs from this build.
func checkContract(ctx context.Context, session *mcp.ClientSession) (checkResult, error) {
	info := session.InitializeResult().ServerInfo
	if info == nil || info.Name != serverName || info.Version != version() {
		got := ""
		if info != nil {
			got = info.Version
		}
		return checkResult{}, fmt.Errorf("MCP version drift: expected %s, got %s. Reconnect brain-premises.", version(), got)
	}
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		return checkResult{}, err
	}
	want, err := premiseTools()
	if err != nil {
		return checkResult{}, err
	}
	// The SDK lists tools sorted by name, not in the order of tools.json.
	slices.SortFunc(want, func(a, b *mcp.Tool) int { return strings.Compare(a.Name, b.Name) })
	same, err := sameJSON(listed.Tools, want)
	if err != nil {
		return checkResult{}, err
	}
	if !same {
		return checkResult{}, errors.New("MCP tool contract drift. Reconnect brain-premises.")
	}
	names := make([]string, len(listed.Tools))
	for i, tool := range listed.Tools {
		names[i] = tool.Name
	}
	return checkResult{version: info.Version, tools: names}, nil
}

// checkStore fails when premise_list over MCP differs from the CLI store at home.
func checkStore(ctx context.Context, session *mcp.ClientSession, home string) error {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "premise_list", Arguments: map[string]any{"scope": ""}})
	if err != nil {
		return err
	}
	text := ""
	if len(result.Content) > 0 {
		if block, ok := result.Content[0].(*mcp.TextContent); ok {
			text = block.Text
		}
	}
	if result.IsError {
		return errors.New(text)
	}
	store, err := premise.Open(home)
	if err != nil {
		return err
	}
	noScope := ""
	want, err := listOut(store.List(premise.Filter{Scope: &noScope, Status: "active"}))
	if err != nil {
		return err
	}
	same, err := sameJSON(json.RawMessage(text), want)
	if err != nil {
		return err
	}
	if !same {
		return errors.New("MCP premise store differs from the CLI store.")
	}
	return nil
}

// sameJSON compares a and b as JSON values, so key order and Go types do not count.
func sameJSON(a, b any) (bool, error) {
	var x, y any
	if err := remarshal(a, &x); err != nil {
		return false, err
	}
	if err := remarshal(b, &y); err != nil {
		return false, err
	}
	return reflect.DeepEqual(x, y), nil
}

func remarshal(from, to any) error {
	data, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, to)
}
