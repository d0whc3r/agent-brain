package decide

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/premise"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

type fakeModel struct {
	url      string
	mu       sync.Mutex
	requests []map[string]any
	raw      []string
}

// newModel serves /v1/systemone. reply returns the answer of each request.
func newModel(t *testing.T, reply func() map[string]any) *fakeModel {
	t.Helper()
	m := &fakeModel{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil {
			t.Errorf("request body: %v", err)
		}
		m.mu.Lock()
		m.requests = append(m.requests, body)
		m.raw = append(m.raw, string(data))
		m.mu.Unlock()
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": body["model"], "answers": map[string]any{"answer": reply()}})
	}))
	t.Cleanup(server.Close)
	m.url = server.URL + "/v1/systemone"
	return m
}

func on(url string, scopes ...string) scope.Config {
	block, _ := json.Marshal(map[string]any{"model": "test-model", "scopes": scopes, "url": url})
	return scope.Config{Decide: block}
}

var question = Question{
	Type:         "choice",
	Instructions: "Pick one.",
	Criteria:     Criteria{{Key: "a", Text: "first"}, {Key: "b", Text: "second"}},
}

func answer(choice string, confidence float64) func() map[string]any {
	return func() map[string]any { return map[string]any{"choice": choice, "confidence": confidence} }
}

func TestDecideOffSendsNothing(t *testing.T) {
	m := newModel(t, answer("a", 0.9))
	for _, config := range []scope.Config{{}, on(m.url, "personal")} {
		got, err := Decide(config, "work", "state", question)
		if got != nil || err != nil {
			t.Errorf("got %v, %v", got, err)
		}
	}
	if len(m.requests) != 0 {
		t.Errorf("requests = %d", len(m.requests))
	}
}

func TestDecideAnyScope(t *testing.T) {
	m := newModel(t, answer("b", 0.8))
	for _, s := range []string{"work", "personal", ""} {
		got, err := Decide(on(m.url, "*"), s, "state", question)
		if err != nil || *got != (Answer{Choice: "b", Confidence: 0.8}) {
			t.Errorf("%q: got %v, %v", s, got, err)
		}
	}
	if len(m.requests) != 3 {
		t.Fatalf("requests = %d", len(m.requests))
	}
	want := `{"model":"test-model","questions":{"answer":{"type":"choice","instructions":"Pick one.","criteria":{"a":"first","b":"second"}}},"state":"state"}`
	if m.raw[0] != want {
		t.Errorf("request = %s", m.raw[0])
	}
}

func TestDecideRejectsBadAnswers(t *testing.T) {
	for _, c := range []struct {
		reply   map[string]any
		pattern string
	}{
		{map[string]any{"choice": "c", "confidence": 0.99}, `not a listed choice: "c"`},
		{map[string]any{"choice": "a"}, "confidence"},
	} {
		m := newModel(t, func() map[string]any { return c.reply })
		_, err := Decide(on(m.url, "*"), "personal", "state", question)
		if err == nil || !regexp.MustCompile(c.pattern).MatchString(err.Error()) {
			t.Errorf("%v: err = %v", c.reply, err)
		}
	}
}

func TestDecideRejectsInvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not json")
	}))
	t.Cleanup(server.Close)
	url := server.URL + "/v1/systemone"
	_, err := Decide(on(url, "*"), "personal", "state", question)
	if err == nil || err.Error() != "local model at "+url+" returned invalid JSON" {
		t.Errorf("err = %v", err)
	}
}

func TestDecideServerDown(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL + "/v1/systemone"
	server.Close()
	if _, err := Decide(on(url, "*"), "personal", "state", question); err == nil {
		t.Error("no error")
	}
}

func TestSuggestFlowAsksMatchedFlows(t *testing.T) {
	m := newModel(t, answer("self-review", 0.97))
	state := map[string]any{
		"repo": "repo-a", "scope": "personal", "branch": "feat", "onMain": false, "ahead": 2, "behind": 0,
		"dirty": false, "pr": "none", "changed": []string{"a.js"}, "kinds": []string{"ui"}, "top": "/x",
	}
	flows := []Flow{{Name: "self-review", Description: "Review your own branch."}, {Name: "prepare-pr", Description: "Draft the PR."}}
	got, err := SuggestFlow(on(m.url, "*"), state, "revisa mi rama", flows)
	if err != nil || *got != (Suggestion{Flow: "self-review", Confidence: 0.97}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if !strings.Contains(m.raw[0], `"criteria":{"self-review":"Review your own branch.","prepare-pr":"Draft the PR.","none":`) {
		t.Errorf("request = %s", m.raw[0])
	}
	wantState := "Repo repo-a, scope personal, branch feat (feature).\n" +
		"Ahead 2, behind 0, clean tree, PR none, 1 changed files, kinds ui.\n" +
		`User request: "revisa mi rama"`
	if m.requests[0]["state"] != wantState {
		t.Errorf("state = %q", m.requests[0]["state"])
	}
	if got, err := SuggestFlow(on(m.url, "*"), state, "revisa mi rama", nil); got != nil || err != nil {
		t.Errorf("no flows: %v, %v", got, err)
	}
	if len(m.requests) != 1 {
		t.Errorf("requests = %d", len(m.requests))
	}
}

func TestSuggestFlowRejectsUnlistedFlow(t *testing.T) {
	m := newModel(t, answer("other-flow", 0.9))
	_, err := SuggestFlow(on(m.url, "*"), map[string]any{"scope": "personal"}, "x", []Flow{{Name: "self-review"}})
	if err == nil || !strings.Contains(err.Error(), "not a listed choice") {
		t.Errorf("err = %v", err)
	}
}

func TestRepeatOfSameScope(t *testing.T) {
	choice := "work-rule"
	m := newModel(t, func() map[string]any { return map[string]any{"choice": choice, "confidence": 0.91} })
	root := t.TempDir()
	config := `{"scopes":{"work":{"owners":[]},"personal":{"owners":[]}}}`
	if err := os.WriteFile(filepath.Join(root, "brain.config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := premise.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []premise.Premise{
		{ID: "work-rule", Text: "Use pnpm.", Scope: "work"},
		{ID: "personal-rule", Text: "Use npm.", Scope: "personal"},
		{ID: "new-rule", Text: "Run pnpm, not npm.", Scope: "work"},
		{ID: "global-rule", Text: "Quote each premise.", Scope: "*", Status: "candidate"},
	} {
		p.Strength, p.Repos = "always", []string{"*"}
		if _, err := store.Add(p); err != nil {
			t.Fatal(err)
		}
	}
	decideOn := on(m.url, "*")
	added := premise.Premise{ID: "new-rule", Text: "Run pnpm, not npm.", Scope: "work"}
	got, err := RepeatOf(decideOn, store, added)
	if err != nil || *got != (Repeat{ID: "work-rule", Text: "Use pnpm.", Confidence: 0.91}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if !strings.Contains(m.raw[0], `"criteria":{"global-rule":"Quote each premise.","work-rule":"Use pnpm.","none":`) {
		t.Errorf("request = %s", m.raw[0])
	}
	choice = "none"
	if got, err := RepeatOf(decideOn, store, added); got != nil || err != nil {
		t.Errorf("none: %v, %v", got, err)
	}
	if got, err := RepeatOf(scope.Config{}, store, added); got != nil || err != nil {
		t.Errorf("off: %v, %v", got, err)
	}
	if len(m.requests) != 2 {
		t.Errorf("requests = %d", len(m.requests))
	}
}
