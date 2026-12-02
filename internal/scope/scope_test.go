package scope

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseOrigin(t *testing.T) {
	for url, want := range map[string][2]string{
		"git@github.com:org-a/repo-a.git":       {"org-a", "repo-a"},
		"ssh://git@github.com/org-b/repo-b.git": {"org-b", "repo-b"},
		"https://github.com/org-c/repo-c":       {"org-c", "repo-c"},
		"":                                      {"", ""},
	} {
		if owner, repo := ParseOrigin(url); owner != want[0] || repo != want[1] {
			t.Errorf("ParseOrigin(%q) = %q %q", url, owner, repo)
		}
	}
}

func origin(url string) func(string) string { return func(string) string { return url } }

func TestResolveRepo(t *testing.T) {
	config := Config{Scopes: []Scope{{Name: "work", Owners: []string{"org-a"}, Roots: []string{"/w"}}, {Name: "home", Owners: []string{"me"}}}}
	cases := []struct {
		cwd, url string
		want     Repo
	}{
		{"/x/repo-a-copy", "git@github.com:org-a/repo-a.git", Repo{"repo-a", "org-a", "work"}},
		{"/x/tool", "git@github-private.com:me/tool.git", Repo{"tool", "me", "home"}},
		{"/w/local-only", "", Repo{"local-only", "", "work"}},
		{"/x/clone", "https://github.com/stranger/clone", Repo{"clone", "stranger", ""}},
		{"/w/clone", "https://github.com/stranger/clone", Repo{"clone", "stranger", ""}},
	}
	for _, c := range cases {
		if got := resolveWith(c.cwd, config, origin(c.url)); got != c.want {
			t.Errorf("resolve %s = %+v, want %+v", c.cwd, got, c.want)
		}
	}
	dotted := Config{Scopes: []Scope{{Name: "work", Roots: []string{"/w"}}}}
	if got := resolveWith("/w/..cache/repo", dotted, origin("")).Scope; got != "work" {
		t.Errorf("..cache scope = %q", got)
	}
	if got := resolveWith("/x/repo", dotted, origin("")).Scope; got != "" {
		t.Errorf("outside scope = %q", got)
	}
}

func TestLoadConfigRejectsBadScopeKey(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "brain.config.json"), []byte(`{"scopes":{"work\nInjected":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(home)
	if err == nil || err.Error() != `brain.config.json: scope "work\nInjected" is not an id such as work or team-a` {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadConfigKeepsScopeOrder(t *testing.T) {
	home := t.TempDir()
	text := `{"decide":{"model":"m"},"scopes":{"zeta":{"owners":["o"],"roots":["~/z"]},"alpha":{"description":"A"},"mid":{}}}`
	if err := os.WriteFile(filepath.Join(home, "brain.config.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	config, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(config.Names(), []string{"zeta", "alpha", "mid"}) || string(config.Decide) != `{"model":"m"}` {
		t.Fatalf("config = %+v", config)
	}
	userHome, _ := os.UserHomeDir()
	if config.Scopes[0].Roots[0] != filepath.Join(userHome, "z") || config.Scopes[1].Description != "A" {
		t.Fatalf("scopes = %+v", config.Scopes)
	}
	if missing, err := Load(t.TempDir()); err != nil || len(missing.Scopes) != 0 || missing.Decide != nil {
		t.Fatalf("missing config = %+v, %v", missing, err)
	}
}
