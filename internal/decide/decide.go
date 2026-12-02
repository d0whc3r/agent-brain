// Package decide asks the local decision model of the decide block in brain.config.json.
// The model is served by the Ollama /v1/systemone API. Each answer is a hint: a caller keeps
// its own path without it.
package decide

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/premise"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

const (
	defaultURL = "http://localhost:11434/v1/systemone"
	// A cold start loads the model first, which takes a few seconds.
	timeout = 10 * time.Second
	none    = "none"
)

// Criterion is one choice of a question and its description.
type Criterion struct {
	Key  string
	Text string
}

// Criteria keeps the choices in order, which a JSON object from a map would sort.
type Criteria []Criterion

// MarshalJSON writes the criteria as one object in their order.
func (c Criteria) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, item := range c {
		if i > 0 {
			buf.WriteByte(',')
		}
		fmt.Fprintf(&buf, "%s:%s", cli.Quote(item.Key), cli.Quote(item.Text))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (c Criteria) text(key string) (string, bool) {
	i := slices.IndexFunc(c, func(item Criterion) bool { return item.Key == key })
	if i < 0 {
		return "", false
	}
	return c[i].Text, true
}

// Question is one choice question for the model.
type Question struct {
	Type         string   `json:"type"`
	Instructions string   `json:"instructions"`
	Criteria     Criteria `json:"criteria"`
}

// Answer is the choice of the model and its confidence.
type Answer struct {
	Choice     string
	Confidence float64
}

// Repeat is an existing premise that the local model sees as the same rule.
type Repeat struct {
	ID         string  `json:"id"`
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

type settings struct {
	Model  string   `json:"model,omitempty"`
	Scopes []string `json:"scopes"`
	URL    string   `json:"url"`
}

// load returns the decide block, or nil when it is missing or does not list the scope.
func load(config scope.Config, scopeName string) (*settings, error) {
	if config.Decide == nil {
		return nil, nil
	}
	var s settings
	if err := json.Unmarshal(config.Decide, &s); err != nil {
		return nil, fmt.Errorf("brain.config.json: decide: %w", err)
	}
	if s.Scopes == nil {
		s.Scopes = []string{scope.AnyScope}
	}
	if !slices.Contains(s.Scopes, scope.AnyScope) && !slices.Contains(s.Scopes, scopeName) {
		return nil, nil
	}
	if s.URL == "" {
		s.URL = defaultURL
	}
	return &s, nil
}

// Decide asks one choice question about the state. It returns nil when the decide block is
// missing or does not list the scope. It fails when the server fails or the choice is not a criterion.
func Decide(config scope.Config, scopeName, state string, q Question) (*Answer, error) {
	s, err := load(config, scopeName)
	if err != nil || s == nil {
		return nil, err
	}
	request := map[string]any{"state": state, "questions": map[string]Question{"answer": q}}
	if s.Model != "" {
		request["model"] = s.Model
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var body struct {
		Error   any `json:"error"`
		Answers struct {
			Answer map[string]any `json:"answer"`
		} `json:"answers"`
	}
	decodeErr := json.NewDecoder(res.Body).Decode(&body)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		if decodeErr == nil && body.Error != nil {
			return nil, fmt.Errorf("%v", body.Error)
		}
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("local model at %s returned invalid JSON", s.URL)
	}
	return checkAnswer(body.Answers.Answer, q)
}

func checkAnswer(answer map[string]any, q Question) (*Answer, error) {
	choice, isText := answer["choice"].(string)
	if _, listed := q.Criteria.text(choice); !isText || !listed {
		return nil, fmt.Errorf("answer is not a listed choice: %s", jsText(answer["choice"]))
	}
	confidence, isNumber := answer["confidence"].(float64)
	if !isNumber {
		return nil, fmt.Errorf("answer has no number confidence: %s", jsText(answer["confidence"]))
	}
	return &Answer{Choice: choice, Confidence: confidence}, nil
}

// jsText writes a value as JSON.stringify does, and a missing value as undefined.
func jsText(v any) string {
	if v == nil {
		return "undefined"
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}

// repoState holds the fields of the repo state that SuggestFlow writes in the prompt. They
// carry the JSON names of the flows context.
type repoState struct {
	Repo    string   `json:"repo"`
	Scope   string   `json:"scope"`
	Branch  string   `json:"branch"`
	OnMain  bool     `json:"onMain"`
	Ahead   int      `json:"ahead"`
	Behind  int      `json:"behind"`
	Dirty   bool     `json:"dirty"`
	PR      string   `json:"pr"`
	Changed []string `json:"changed"`
	Kinds   []string `json:"kinds"`
}

// Flow is a matched flow name and its description, which the model reads as the choice.
type Flow struct {
	Name        string
	Description string
}

// Suggestion is the flow that the model picks and its confidence.
type Suggestion struct {
	Flow       string  `json:"flow"`
	Confidence float64 `json:"confidence"`
}

// SuggestFlow picks one of the flows that match the repo state, or none, for the request.
// context is the repo state as the flows package writes it in JSON. It returns nil when no flow
// matches or the decide block is off for the scope, and fails when the model picks a name
// outside the list.
func SuggestFlow(config scope.Config, context any, request string, flows []Flow) (*Suggestion, error) {
	if len(flows) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(context)
	if err != nil {
		return nil, err
	}
	var state repoState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, err
	}
	criteria := Criteria{}
	for _, f := range flows {
		criteria = append(criteria, Criterion{Key: f.Name, Text: or(f.Description, f.Name)})
	}
	criteria = append(criteria, Criterion{Key: none, Text: "No listed flow fits the request."})
	branchKind := "feature"
	if state.OnMain {
		branchKind = "main"
	}
	tree := "clean tree"
	if state.Dirty {
		tree = "uncommitted changes"
	}
	lines := []string{
		fmt.Sprintf("Repo %s, scope %s, branch %s (%s).", state.Repo, or(state.Scope, "none"), or(state.Branch, "detached"), branchKind),
		fmt.Sprintf("Ahead %d, behind %d, %s, PR %s, %d changed files, kinds %s.",
			state.Ahead, state.Behind, tree, state.PR, len(state.Changed), or(strings.Join(state.Kinds, ", "), "none")),
		"User request: " + cli.Quote(request),
	}
	q := Question{
		Type:         "choice",
		Instructions: "Which brain flow best serves the user request in this repo state? Choose none when no flow fits the request.",
		Criteria:     criteria,
	}
	answer, err := Decide(config, state.Scope, strings.Join(lines, "\n"), q)
	if err != nil || answer == nil {
		return nil, err
	}
	return &Suggestion{Flow: answer.Choice, Confidence: answer.Confidence}, nil
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// RepeatOf names the premise of the same scope that states the same rule as p, or nil when
// the decide block is off for the scope or the model sees no repeat. A repeat counts toward a
// candidate, so a second premise for one rule splits its count.
func RepeatOf(config scope.Config, store *premise.Store, p premise.Premise) (*Repeat, error) {
	s, err := load(config, p.Scope)
	if err != nil || s == nil {
		return nil, err
	}
	all, err := store.List(premise.Filter{})
	if err != nil {
		return nil, err
	}
	criteria := Criteria{}
	for _, other := range all {
		sameScope := p.Scope == scope.AnyScope || other.Scope == scope.AnyScope || other.Scope == p.Scope
		if other.ID != p.ID && sameScope {
			criteria = append(criteria, Criterion{Key: other.ID, Text: other.Text})
		}
	}
	if len(criteria) == 0 {
		return nil, nil
	}
	criteria = append(criteria, Criterion{Key: none, Text: "No listed premise states the same rule."})
	q := Question{
		Type:         "choice",
		Instructions: "Which existing premise states the same rule as the new rule? Choose none when no premise states it.",
		Criteria:     criteria,
	}
	answer, err := Decide(config, p.Scope, "New rule: "+cli.Quote(p.Text), q)
	if err != nil || answer.Choice == none {
		return nil, err
	}
	text, _ := criteria.text(answer.Choice)
	return &Repeat{ID: answer.Choice, Text: text, Confidence: answer.Confidence}, nil
}
