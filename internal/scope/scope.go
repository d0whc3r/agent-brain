// Package scope reads brain.config.json and names the repo and the scope of a directory.
package scope

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/paths"
)

// AnyScope as the scope of a premise applies it in every scope, and in repos with no scope.
const AnyScope = "*"

var scopeKey = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Scope lists the origin owners and the root directories of one scope.
type Scope struct {
	Name        string
	Description string
	Owners      []string
	Roots       []string
}

// Config is brain.config.json. Scopes keep the key order of the file, since the first scope
// that matches a repo wins. Decide is the raw decide block, or nil when it is missing.
type Config struct {
	Scopes []Scope
	Decide json.RawMessage
}

// Find returns the scope with name.
func (c Config) Find(name string) (Scope, bool) {
	i := slices.IndexFunc(c.Scopes, func(s Scope) bool { return s.Name == name })
	if i < 0 {
		return Scope{}, false
	}
	return c.Scopes[i], true
}

// Names returns the scope names in file order.
func (c Config) Names() []string {
	names := make([]string, len(c.Scopes))
	for i, s := range c.Scopes {
		names[i] = s.Name
	}
	return names
}

// ValidScope reports whether scope is "*" or a scope of config.
func ValidScope(scope string, config Config) bool {
	_, ok := config.Find(scope)
	return scope == AnyScope || ok
}

// Load reads brain.config.json in home. A missing file means no scopes, so every repo gets
// only the "*" premises. Invalid JSON returns an error.
func Load(home string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(home, "brain.config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var raw struct {
		Scopes json.RawMessage `json:"scopes"`
		Decide json.RawMessage `json:"decide"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, fmt.Errorf("brain.config.json: %w", err)
	}
	config := Config{}
	if len(raw.Decide) > 0 && string(raw.Decide) != "null" {
		config.Decide = raw.Decide
	}
	if len(raw.Scopes) == 0 || string(raw.Scopes) == "null" {
		return config, nil
	}
	config.Scopes, err = parseScopes(raw.Scopes)
	return config, err
}

// parseScopes reads the scopes object key by key, so the slice keeps the file order.
func parseScopes(data json.RawMessage) ([]Scope, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("brain.config.json: %w", err)
	}
	var scopes []Scope
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("brain.config.json: %w", err)
		}
		name := tok.(string)
		if !scopeKey.MatchString(name) {
			return nil, fmt.Errorf("brain.config.json: scope %s is not an id such as work or team-a", cli.Quote(name))
		}
		var value struct {
			Description string   `json:"description"`
			Owners      []string `json:"owners"`
			Roots       []string `json:"roots"`
		}
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("brain.config.json: scope %s: %w", name, err)
		}
		roots := make([]string, len(value.Roots))
		for i, root := range value.Roots {
			roots[i] = paths.ExpandHome(root)
		}
		scopes = append(scopes, Scope{Name: name, Description: value.Description, Owners: append([]string{}, value.Owners...), Roots: roots})
	}
	return scopes, nil
}

var originPattern = regexp.MustCompile(`[:/]([^/:]+)/([^/]+?)(\.git)?/?$`)

// ParseOrigin reads the owner and the repo name from a git remote URL:
// git@host:owner/repo.git, ssh://git@host/owner/repo.git, or https://host/owner/repo.
func ParseOrigin(url string) (owner, repo string) {
	m := originPattern.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

// Repo names a repo, its origin owner, and its scope. Scope "" is a repo in no scope.
type Repo struct {
	Repo  string `json:"repo"`
	Owner string `json:"owner"`
	Scope string `json:"scope"`
}

// ResolveRepo names the repo at cwd and its scope. The origin owner picks the scope.
// A repo with no origin takes the scope whose root holds it. A repo whose owner is in no
// scope, such as a third-party clone, gets the scope "" even inside a scope root.
func ResolveRepo(cwd string, config Config) Repo {
	return resolveWith(cwd, config, func(dir string) string {
		url, _ := gitx.Git(dir, "remote", "get-url", "origin")
		return url
	})
}

func resolveWith(cwd string, config Config, origin func(string) string) Repo {
	top, ok := gitx.Git(cwd, "rev-parse", "--show-toplevel")
	if !ok || top == "" {
		top = cwd
	}
	owner, repo := ParseOrigin(origin(top))
	name := repo
	if name == "" {
		name = filepath.Base(top)
	}
	if owner != "" {
		for _, s := range config.Scopes {
			if slices.Contains(s.Owners, owner) {
				return Repo{Repo: name, Owner: owner, Scope: s.Name}
			}
		}
		return Repo{Repo: name, Owner: owner}
	}
	for _, s := range config.Scopes {
		if slices.ContainsFunc(s.Roots, func(root string) bool { return within(root, top) }) {
			return Repo{Repo: name, Owner: owner, Scope: s.Name}
		}
	}
	return Repo{Repo: name, Owner: owner}
}

func within(root, path string) bool {
	root, _ = filepath.Abs(root)
	path, _ = filepath.Abs(path)
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}
