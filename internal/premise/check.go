package premise

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

// Strengths are the strengths a premise can have.
var Strengths = []string{"always", "never", "prefer"}

// Statuses are the statuses of a stored premise. A candidate waits for repeats in seen.
// Reviews apply only active premises.
var Statuses = []string{"active", "candidate"}

var (
	// One seen entry: date, repo, and origin. A correction comes from the user, a defect from a review.
	seenPattern    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} [A-Za-z0-9._*-]+ (correction|defect)$`)
	scopePattern   = regexp.MustCompile(`^(\*|[a-z0-9]+(-[a-z0-9]+)*)$`)
	sourcePattern  = regexp.MustCompile(`^([A-Za-z0-9._-]+/)*[A-Za-z0-9._-]+\.md$`)
	lineBreak      = regexp.MustCompile("[\r\n  \u0085]")
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(api[_-]?key|token|secret|authorization)\s*[:=]\s*\S{8,}`),
		regexp.MustCompile(`\b(ghp_|gho_|github_pat_|xox[abp]-)[A-Za-z0-9_-]{8,}`),
		regexp.MustCompile(`\bsk-(ant-)?[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`(?i)password\s*[:=]\s*\S{8,}`),
	}
)

// Check returns the reason add or update rejects premise. Delete is the only way to drop a
// premise, so add and update keep the status active or candidate.
func Check(p Premise, config scope.Config) error {
	if err := checkText(p.Text); err != nil {
		return err
	}
	if !slices.Contains(Strengths, p.Strength) {
		return errors.New("strength must be always, never, or prefer, not " + cli.Quote(p.Strength))
	}
	if !slices.Contains(Statuses, p.Status) {
		return errors.New("status must be active or candidate, not " + cli.Quote(p.Status) + ". Use delete to drop a premise")
	}
	if slices.ContainsFunc(p.Seen, func(e string) bool { return !validSeen(e) }) {
		return errors.New("seen entries must be YYYY-MM-DD REPO correction|defect, with a real date")
	}
	if !scopePattern.MatchString(p.Scope) || !scope.ValidScope(p.Scope, config) {
		return errors.New(`scope must be a scope name from brain.config.json, or "*" for every scope`)
	}
	if len(p.Repos) == 0 || slices.ContainsFunc(p.Repos, func(r string) bool { return strings.TrimSpace(r) == "" }) {
		return errors.New(`repos must contain at least one repo name. Use "*" for every repo`)
	}
	// The source is a note inside the brain, so the premise stays readable where only the brain is.
	if p.Source != "" && (!sourcePattern.MatchString(p.Source) || strings.Contains(p.Source, "..")) {
		return errors.New("source must be a relative path to a Markdown note inside the brain, such as memory/decisions/<file>.md")
	}
	return nil
}

func checkText(text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("text must be one sentence, not empty")
	}
	if lineBreak.MatchString(text) {
		return errors.New("text must be one line, with no line break")
	}
	if slices.ContainsFunc(secretPatterns, func(p *regexp.Regexp) bool { return p.MatchString(text) }) ||
		strings.Contains(text, "BEGIN PRIVATE KEY") {
		return errors.New("premise text looks like a secret")
	}
	return nil
}

// validSeen rejects a date such as 2026-13-01 or 2026-02-30, which stats cannot age.
func validSeen(entry string) bool {
	if !seenPattern.MatchString(entry) {
		return false
	}
	_, err := time.Parse(time.DateOnly, entry[:10])
	return err == nil
}
