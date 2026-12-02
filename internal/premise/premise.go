// Package premise stores the premises of the user as Markdown notes in memory/premises of the brain home.
package premise

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/frontmatter"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

var idPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// now gives the date of a seen entry. Tests replace it.
var now = time.Now

// Premise is one rule. Body is the note text after the frontmatter, set only by Get.
type Premise struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	Strength string   `json:"strength"`
	Scope    string   `json:"scope"`
	Repos    []string `json:"repos"`
	Status   string   `json:"status"`
	Source   string   `json:"source"`
	Seen     []string `json:"seen"`
	Body     string   `json:"body,omitempty"`
}

// Problem names a note that add or update would reject, and the reason.
type Problem struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// Filter selects premises. Repo "" keeps every repo. A nil Scope keeps every scope, and the
// scope "" is a repo in no scope. Status "" keeps active and candidate premises.
type Filter struct {
	Repo   string
	Scope  *string
	Status string
}

// Changes holds the fields that Update sets. A nil field stays as it is.
type Changes struct {
	Text     *string
	Strength *string
	Scope    *string
	Repos    []string
	Status   *string
	Source   *string
	Seen     []string
}

// Store reads and writes the premise notes of one brain home.
type Store struct {
	Root string
	// Warn gets one line for each note that List skips.
	Warn io.Writer

	mu sync.Mutex
	// ponytail: the lock is per process; two processes can still interleave on one id.
	locks map[string]*sync.Mutex
}

// Open creates memory/premises and memory/dropped in root when missing.
func Open(root string) (*Store, error) {
	for _, dir := range []string{"premises", "dropped"} {
		if err := os.MkdirAll(filepath.Join(root, "memory", dir), 0o755); err != nil {
			return nil, err
		}
	}
	return &Store{Root: root, Warn: os.Stderr, locks: map[string]*sync.Mutex{}}, nil
}

// lock waits for every earlier locked call on the same note, and returns the unlock.
func (s *Store) lock(id string) (func(), error) {
	key, err := noteName(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	m, ok := s.locks[key]
	if !ok {
		m = &sync.Mutex{}
		s.locks[key] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock, nil
}

// List returns the premises that f selects, sorted by id, and writes a warning for each note it skips.
func (s *Store) List(f Filter) ([]Premise, error) {
	if f.Scope != nil && *f.Scope != "" {
		config, err := scope.Load(s.Root)
		if err != nil {
			return nil, err
		}
		if !scope.ValidScope(*f.Scope, config) {
			return nil, errors.New("unknown scope " + cli.Quote(*f.Scope))
		}
	}
	premises, problems, err := s.Scan()
	if err != nil {
		return nil, err
	}
	for _, p := range problems {
		fmt.Fprintf(s.Warn, "skip %s: %s\n", p.File, p.Reason)
	}
	return Select(premises, f), nil
}

// Scan reads every .md note in memory/premises. It returns the valid premises, and the file and
// reason of each note that add or update would reject. Obsidian can drop other notes here, and a
// hand edit can break a premise, so one bad note does not hide every premise.
func (s *Store) Scan() ([]Premise, []Problem, error) {
	dir := filepath.Join(s.Root, "memory", "premises")
	// A broken config fails the scan, so it does not mark every premise invalid.
	config, err := scope.Load(s.Root)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	premises := []Premise{}
	problems := []Problem{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		p, err := readEntry(dir, entry.Name(), config)
		if err != nil {
			// A YAML error ends its first line with ":" before the source excerpt.
			reason := strings.TrimSuffix(frontmatter.FirstLine(err.Error()), ":")
			problems = append(problems, Problem{File: entry.Name(), Reason: reason})
			continue
		}
		premises = append(premises, p)
	}
	return premises, problems, nil
}

// Read returns the text of a premise note. A missing note returns a not-found error.
func (s *Store) Read(id string) (string, error) {
	path, err := s.filePath("premises", id)
	if err != nil {
		return "", err
	}
	return readNote(path, id)
}

// Get returns the premise fields and the body, trimmed. It does not check the fields, so
// show still reaches a note that List skips.
func (s *Store) Get(id string) (Premise, error) {
	document, err := s.Read(id)
	if err != nil {
		return Premise{}, err
	}
	p, err := Parse(document)
	if err != nil {
		return Premise{}, err
	}
	_, _, body, _ := frontmatter.Split(strings.ReplaceAll(document, "\r\n", "\n"))
	p.ID = id
	p.Body = strings.TrimSpace(body)
	return p, nil
}

// Add writes a new premise. An empty id becomes a slug of the text, and an empty status active.
func (s *Store) Add(p Premise) (Premise, error) {
	p.Repos = append([]string{}, p.Repos...)
	p.Seen = append([]string{}, p.Seen...)
	p.Body = ""
	if p.Status == "" {
		p.Status = "active"
	}
	config, err := scope.Load(s.Root)
	if err != nil {
		return Premise{}, err
	}
	if err := Check(p, config); err != nil {
		return Premise{}, err
	}
	if p.ID == "" {
		if p.ID, err = slug(p.Text); err != nil {
			return Premise{}, err
		}
	}
	path, err := s.filePath("premises", p.ID)
	if err != nil {
		return Premise{}, err
	}
	err = writeDocument(path, Format(p), true)
	if errors.Is(err, fs.ErrExist) {
		return Premise{}, fmt.Errorf("premise %s exists. Use update, or pass --id%w", cli.Quote(p.ID), silent{err})
	}
	if err != nil {
		return Premise{}, err
	}
	return p, nil
}

// silent wraps a cause for errors.Is without adding its text to the message.
type silent struct{ err error }

func (s silent) Error() string { return "" }
func (s silent) Unwrap() error { return s.err }

// Update changes only the fields that c sets.
func (s *Store) Update(id string, c Changes) (Premise, error) {
	unlock, err := s.lock(id)
	if err != nil {
		return Premise{}, err
	}
	defer unlock()
	return s.update(id, c)
}

func (s *Store) update(id string, c Changes) (Premise, error) {
	document, err := s.Read(id)
	if err != nil {
		return Premise{}, err
	}
	p, err := Parse(document)
	if err != nil {
		return Premise{}, err
	}
	fields := []frontmatter.Field{{Key: "id", Value: id}}
	set := func(key string, target *string, value *string) {
		if value != nil {
			*target = *value
			fields = append(fields, frontmatter.Field{Key: key, Value: *value})
		}
	}
	set("text", &p.Text, c.Text)
	set("strength", &p.Strength, c.Strength)
	set("scope", &p.Scope, c.Scope)
	if c.Repos != nil {
		p.Repos = append([]string{}, c.Repos...)
		fields = append(fields, frontmatter.Field{Key: "repos", Value: p.Repos})
	}
	set("status", &p.Status, c.Status)
	set("source", &p.Source, c.Source)
	if c.Seen != nil {
		p.Seen = append([]string{}, c.Seen...)
		fields = append(fields, frontmatter.Field{Key: "seen", Value: p.Seen})
	}
	p.ID = id
	config, err := scope.Load(s.Root)
	if err != nil {
		return Premise{}, err
	}
	if err := Check(p, config); err != nil {
		return Premise{}, err
	}
	changed, err := frontmatter.Change(document, fields)
	if err != nil {
		return Premise{}, err
	}
	path, _ := s.filePath("premises", id)
	return p, writeDocument(path, changed, false)
}

// See appends one occurrence of the rule to seen. An empty date is today in local time.
func (s *Store) See(id, date, repo, origin string) (Premise, error) {
	unlock, err := s.lock(id)
	if err != nil {
		return Premise{}, err
	}
	defer unlock()
	if date == "" {
		date = now().Format(time.DateOnly)
	}
	p, err := s.Get(id)
	if err != nil {
		return Premise{}, err
	}
	return s.update(id, Changes{Seen: append(p.Seen, date+" "+repo+" "+origin)})
}

// Delete moves a note to memory/dropped. It takes an id, or the file name of a note that
// check reports, such as Untitled.md, so it reaches every note that List skips. It returns
// the premise fields, or nil for a note whose frontmatter does not parse.
func (s *Store) Delete(id string) (*Premise, error) {
	unlock, err := s.lock(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	name, _ := noteName(id)
	path := filepath.Join(s.Root, "memory", "premises", name)
	document, err := readNote(path, id)
	if err != nil {
		return nil, err
	}
	stem := strings.TrimSuffix(name, ".md")
	archived := document
	p, parseErr := Parse(document)
	if parseErr == nil {
		// A note whose frontmatter does not parse moves unchanged.
		fields := []frontmatter.Field{{Key: "id", Value: stem}, {Key: "status", Value: "dropped"}}
		if archived, err = frontmatter.Change(document, fields); err != nil {
			return nil, err
		}
	}
	dropped := filepath.Join(s.Root, "memory", "dropped")
	err = writeDocument(filepath.Join(dropped, name), archived, true)
	if errors.Is(err, fs.ErrExist) {
		// A reused id keeps both archived versions.
		err = writeDocument(filepath.Join(dropped, stem+"-"+randomHex()+".md"), archived, true)
	}
	if err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, nil
	}
	p.ID = stem
	return &p, nil
}

// Search returns the premises whose id or text holds query, ignoring case. f has the meaning of List.
func (s *Store) Search(query string, f Filter) ([]Premise, error) {
	all, err := s.List(f)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(query)
	out := []Premise{}
	for _, p := range all {
		if strings.Contains(p.ID, needle) || strings.Contains(strings.ToLower(p.Text), needle) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *Store) filePath(dir, id string) (string, error) {
	if err := validateID(id); err != nil {
		return "", err
	}
	return filepath.Join(s.Root, "memory", dir, id+".md"), nil
}

// Select applies the filter of List to premises that a scan already read.
func Select(premises []Premise, f Filter) []Premise {
	out := []Premise{}
	for _, p := range premises {
		if (f.Status == "" || p.Status == f.Status) && matchesRepo(p, f.Repo) && matchesScope(p, f.Scope) {
			out = append(out, p)
		}
	}
	// File names are unique, so no two ids are equal.
	slices.SortFunc(out, func(a, b Premise) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func matchesScope(p Premise, s *string) bool {
	if s == nil {
		return true
	}
	if p.Scope == scope.AnyScope {
		return *s != "" || slices.Contains(p.Repos, "*")
	}
	return p.Scope == *s
}

func matchesRepo(p Premise, repo string) bool {
	return repo == "" || slices.Contains(p.Repos, repo) || slices.Contains(p.Repos, "*")
}

// Parse reads the premise fields of a note and ignores any other key, such as Obsidian tags.
func Parse(document string) (Premise, error) {
	yamlText, _, _, err := frontmatter.Split(strings.ReplaceAll(document, "\r\n", "\n"))
	if err != nil {
		return Premise{}, err
	}
	f, err := frontmatter.Parse(yamlText)
	if err != nil {
		return Premise{}, err
	}
	return Premise{
		ID:       frontmatter.Scalar(f["id"]),
		Text:     frontmatter.Scalar(f["text"]),
		Strength: frontmatter.Scalar(f["strength"]),
		Scope:    frontmatter.Scalar(f["scope"]),
		Repos:    frontmatter.List(f["repos"]),
		Status:   frontmatter.Scalar(f["status"]),
		Source:   frontmatter.Scalar(f["source"]),
		Seen:     frontmatter.List(f["seen"]),
	}, nil
}

// Format returns a new note for p. A premise with no seen entries has no seen key.
func Format(p Premise) string {
	lines := []string{"---"}
	lines = append(lines, frontmatter.Emit("id", p.ID)...)
	lines = append(lines, frontmatter.Emit("text", p.Text)...)
	lines = append(lines, frontmatter.Emit("strength", p.Strength)...)
	lines = append(lines, frontmatter.Emit("scope", p.Scope)...)
	lines = append(lines, frontmatter.Emit("repos", p.Repos)...)
	lines = append(lines, frontmatter.Emit("status", p.Status)...)
	lines = append(lines, frontmatter.Emit("source", p.Source)...)
	if len(p.Seen) > 0 {
		lines = append(lines, frontmatter.Emit("seen", p.Seen)...)
	}
	return strings.Join(append(lines, "---", ""), "\n")
}

// readNote returns the text of the note at path. O_NOFOLLOW refuses a symbolic link, which
// can point outside the brain home.
func readNote(path, id string) (string, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return "", noteError(err, id)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	return string(data), err
}

func noteError(err error, id string) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("premise %s not found: %w", cli.Quote(id), err)
	case errors.Is(err, syscall.ELOOP):
		return fmt.Errorf("premise %s is a symbolic link. Replace it with the file: %w", cli.Quote(id), err)
	}
	return err
}

// noteName returns the file name of an id, or a .md file name with no path in it.
func noteName(id string) (string, error) {
	if idPattern.MatchString(id) {
		return id + ".md", nil
	}
	if !strings.HasSuffix(id, ".md") || id == ".md" || strings.ContainsAny(id, `\/`) {
		return "", errors.New("invalid id " + cli.Quote(id))
	}
	return id, nil
}

// readEntry returns the premise in the note name of dir, or the reason add or update would reject it.
func readEntry(dir, name string, config scope.Config) (Premise, error) {
	id := strings.TrimSuffix(name, ".md")
	if err := validateID(id); err != nil {
		return Premise{}, err
	}
	document, err := readNote(filepath.Join(dir, name), id)
	if err != nil {
		return Premise{}, err
	}
	p, err := Parse(document)
	if err != nil {
		return Premise{}, err
	}
	p.ID = id
	return p, Check(p, config)
}

func validateID(id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("invalid id " + cli.Quote(id))
	}
	return nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(text string) (string, error) {
	var b strings.Builder
	for _, r := range norm.NFD.String(text) {
		if !unicode.Is(unicode.M, r) {
			b.WriteRune(r)
		}
	}
	id := nonSlug.ReplaceAllString(strings.ToLower(b.String()), "-")
	id = strings.TrimSuffix(strings.TrimPrefix(id[:min(len(id), 80)], "-"), "-")
	if id == "" {
		return "", errors.New("cannot make an id from the text. Pass --id")
	}
	return id, nil
}

func randomHex() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeDocument writes a complete temp file, then links it to path for a new note, so it
// never replaces another writer's note, or renames it over path for an update.
func writeDocument(path, text string, create bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".premise-"+randomHex())
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	if create {
		return os.Link(tmp, path)
	}
	return os.Rename(tmp, path)
}
