package dod

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

// A Definition of Done (DoD) is a Markdown list. Each criterion names an outcome,
// a check, a pass condition, and the evidence that the check passed:
//
//	- [ ] Toggle off pauses the schedule
//	  - check: `pnpm vitest run src/backups --run`
//	  - pass: exit 0, "pauses schedule"
//	  - evidence: ran 2026-10-24T10:40:00.000Z tree 1a2b3c4d5e6f crit 9f8e7d6c exit 0; found "pauses schedule"
//
// tree ties the evidence to the code, and crit ties it to the check and the pass condition.
//
// The patterns match the JS version of the brain, so a DoD lints the same in both: jsRe gives
// \s and \S the JS set of white space, and lineEnd excludes the characters that end a line in JS.

// jsSpaces is the set of characters that \s matches in JS.
const jsSpaces = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// lineEnd matches the text up to the end of a line, as .* does in JS.
const lineEnd = `([^\r\x{2028}\x{2029}]*)$`

func jsRe(pattern string) *regexp.Regexp {
	pattern = strings.ReplaceAll(pattern, `\s`, "["+jsSpaces+"]")
	pattern = strings.ReplaceAll(pattern, `\S`, "[^"+jsSpaces+"]")
	return regexp.MustCompile(pattern)
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

var (
	itemLine     = jsRe(`^[-*+] \[([ xX])\] ` + lineEnd)
	fieldLine    = jsRe(`^\s+[-*+] (check|pass|evidence):\s?` + lineEnd)
	commandCheck = regexp.MustCompile("^`([^`]+)`$")
	exitCode     = regexp.MustCompile(`\bexit (\d+)\b`)
	quoted       = regexp.MustCompile(`"([^"]+)"`)
	placeholder  = regexp.MustCompile(`<[a-z][^>]*>`)
	backticked   = regexp.MustCompile("`[^`]*`")
	spaces       = jsRe(`\s+`)
	endMarks     = regexp.MustCompile(`[.!]+$`)
	// A path starts after a space, so "and/or" is not a path.
	target = jsRe("https?://|(^|\\s)/[\\w.-]|`[^`]+`")
	// A concrete condition names an exit code, a number, quoted text, a path, or a URL.
	concrete = jsRe("\\bexit \\d+\\b|\"[^\"]+\"|`[^`]+`|\\d|(^|\\s)/[\\w.-]|https?://")
	// A date or a time measures nothing, so "done 2026-10-24" stays vague.
	dateOrTime = regexp.MustCompile(`(?i)\b\d{4}-\d{2}-\d{2}(t[\d:.]+z?)?\b|\b\d{1,2}:\d{2}\b`)
	// A claim about the whole change, such as "everything works" or "que todo funcione", checks nothing.
	globalClaim = regexp.MustCompile(`(?i)^(que )?(everything|all( the)?( tests| checks)?|todo|todos( los)?( tests)?|toda|it|the (feature|change|code)|la feature|el cambio|el código)( is| are| está| esta| esté| este| están)? (work\w*|funcion\w*|done|hech[oa]s?|finish\w*|termin\w*|complet\w*|correct\w*|ok|list[oa]s?|ready|pass\w*|pasa\w*)( (fine|bien|well|correctly|correctamente|as expected|como se espera|properly))?$`)
	bareClaim   = regexp.MustCompile(`(?i)^(it |que )?(work\w*|funcion\w*|done|hech[oa]|list[oa]|termin\w*|finish\w*|complet\w*|ok|correct[oa]?)( (bien|fine|correctly|correctamente|as expected|como se espera))?$`)
	// A check that ends in "|| true", or only echoes, passes without the change.
	cannotFail  = jsRe(`(\|\|\s*true|;\s*true)\s*$|^(true|:|exit 0)$|^echo\b`)
	guarded     = guardedPattern()
	runEvidence = jsRe(`^ran \S+ tree ([0-9a-f]{12}) crit ([0-9a-f]{8}) exit (\S+?)(;|$)`)
	failedRun   = regexp.MustCompile(`; missing |changed the tree`)
)

// guardedPattern matches a git commit, push, reset --hard, clean, or forced branch delete.
// Checks run in a child shell, where the ask rules of the agent tool for git do not apply.
// Global options, such as -C dir, -c key=value, or --no-pager, can come before the subcommand.
// This is a lint hint: a denylist cannot catch every form, so runShell also turns off git auth.
func guardedPattern() *regexp.Regexp {
	word := `("[^"]*"|'[^']*'|\S+)`
	globalOption := `\s+(-[Cc]\s*` + word + `|--(git-dir|work-tree|namespace)(=|\s+)` + word + `|-{1,2}[\w-]+(=` + word + `)?)`
	sameCommand := `[^;&|]*\s`
	forceDelete := `(-[a-zA-Z]*D[a-zA-Z]*|--delete\s+--force|--force\s+--delete)\b`
	subcommand := `(commit|push|clean)\b|reset\b` + sameCommand + `--hard\b|branch\b` + sameCommand + forceDelete
	return jsRe(`\bgit["']?(` + globalOption + `)*\s+(` + subcommand + `)`)
}

// Criterion is one outcome of a DoD. Line, Last, and EvidenceLine count from 1.
type Criterion struct {
	Line, Last, EvidenceLine int
	Done                     bool
	Outcome                  string
	Check, Pass, Evidence    string
}

func (c *Criterion) field(key string) *string {
	switch key {
	case "check":
		return &c.Check
	case "pass":
		return &c.Pass
	}
	return &c.Evidence
}

// setField stores a field line in the criterion and returns its problem, or "".
func (c *Criterion) setField(key, value string, at int) string {
	f := c.field(key)
	second := *f != "" || (key == "evidence" && c.EvidenceLine > 0)
	*f = jsTrim(value)
	c.Last = at
	if key == "evidence" {
		c.EvidenceLine = at
	}
	if second {
		return lineMsg(at, "second "+key+" in one criterion")
	}
	return ""
}

func lineMsg(at int, problem string) string {
	return "line " + strconv.Itoa(at) + ": " + problem
}

func splitLines(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

// scan reads the criteria. Any line with other text ends a criterion, so a field below that
// line cannot attach to the criterion above it.
func scan(text string) ([]*Criterion, []string) {
	var criteria []*Criterion
	var problems []string
	var current *Criterion
	for index, line := range splitLines(text) {
		at := index + 1
		item := itemLine.FindStringSubmatch(line)
		field := fieldLine.FindStringSubmatch(line)
		switch {
		case item != nil:
			current = &Criterion{Line: at, Last: at, Done: item[1] != " ", Outcome: jsTrim(item[2])}
			criteria = append(criteria, current)
		case field != nil && current == nil:
			problems = append(problems, lineMsg(at, field[1]+" has no criterion: start the criterion with - [ ] <outcome>"))
		case field != nil:
			if p := current.setField(field[1], field[2], at); p != "" {
				problems = append(problems, p)
			}
		case jsTrim(line) != "":
			current = nil
		}
	}
	return criteria, problems
}

// Parse returns the criteria of a DoD.
func Parse(text string) []*Criterion {
	criteria, _ := scan(text)
	return criteria
}

func commandOf(c *Criterion) string {
	m := commandCheck.FindStringSubmatch(c.Check)
	if m == nil {
		return ""
	}
	return m[1]
}

func vague(text string) bool {
	claim := spaces.ReplaceAllString(endMarks.ReplaceAllString(jsTrim(text), ""), " ")
	return globalClaim.MatchString(claim) || bareClaim.MatchString(claim)
}

func measurable(text string) bool {
	return concrete.MatchString(dateOrTime.ReplaceAllString(text, ""))
}

func wantedExit(c *Criterion) string {
	m := exitCode.FindStringSubmatch(c.Pass)
	if m == nil {
		return "0"
	}
	return m[1]
}

// critHash ties evidence to the check and the pass condition it was written for.
func critHash(c *Criterion) string {
	sum := sha256.Sum256([]byte(c.Check + "\n" + c.Pass))
	return hex.EncodeToString(sum[:])[:8]
}

// Lint returns one problem per line. standing lists the standing criteria of the repo, which
// the task DoD must keep. With done, each criterion must be checked with evidence for tree.
func Lint(text string, standing []*Criterion, done bool, tree string) []string {
	criteria, problems := scan(text)
	if len(criteria) == 0 && len(problems) == 0 {
		return []string{"no criteria: add one line per outcome as - [ ] <outcome>"}
	}
	checks := map[string]bool{}
	for _, c := range criteria {
		checks[c.Check] = true
	}
	for _, c := range criteria {
		problems = append(problems, criterionProblems(c, done, tree)...)
	}
	for _, s := range standing {
		if !checks[s.Check] {
			problems = append(problems, "standing criterion missing: "+s.Outcome+" ("+s.Check+")")
		}
	}
	return problems
}

// criterionProblems lists the problems of one criterion, each with its line number.
func criterionProblems(c *Criterion, done bool, tree string) []string {
	command := commandOf(c)
	var found []string
	fields := [][2]string{{"outcome", c.Outcome}, {"check", c.Check}, {"pass", c.Pass}, {"evidence", c.Evidence}}
	for _, f := range fields {
		// Code such as Array<string> in backticks is not a placeholder.
		if placeholder.MatchString(backticked.ReplaceAllString(f[1], "")) {
			found = append(found, "fill the placeholder in "+f[0])
		}
	}
	if vague(c.Outcome) || len(spaces.Split(c.Outcome, -1)) < 3 {
		found = append(found, "outcome is vague: name a subject and the behavior you can observe")
	}
	found = append(found, checkProblem(c, command), passProblem(c, command))
	if done {
		found = append(found, doneProblems(c, command, tree)...)
	}
	var out []string
	for _, p := range found {
		if p != "" {
			out = append(out, lineMsg(c.Line, p))
		}
	}
	return out
}

// checkProblem names the first problem of the check of a criterion, or returns "".
func checkProblem(c *Criterion, command string) string {
	if c.Check == "" {
		return "no check: add check: `<command>` or check: manual: <tool and target>"
	}
	if command == "" && !strings.HasPrefix(c.Check, "manual:") {
		return "check must be one command in backticks, or start with manual:"
	}
	if command == "" && !target.MatchString(c.Check) {
		return "manual check names no target: add the URL, page path, or endpoint"
	}
	if cannotFail.MatchString(jsTrim(command)) {
		return "check cannot fail: run the test or the tool that proves the outcome"
	}
	if guarded.MatchString(command) {
		return "a check must not commit, push, reset, clean, or delete a branch"
	}
	return ""
}

// passProblem names the first problem of the pass condition of a criterion, or returns "".
func passProblem(c *Criterion, command string) string {
	if c.Pass == "" {
		return "no pass condition: add pass: with an exit code, a number, or quoted text"
	}
	if vague(c.Pass) || !measurable(c.Pass) {
		return "pass condition is vague: name an exit code, a number, or quoted text"
	}
	if command != "" && !exitCode.MatchString(c.Pass) {
		return "a command check needs exit N in pass"
	}
	return ""
}

// doneProblems lists why a criterion is not done: no check mark, or evidence that is missing,
// vague, stale, or from a failed run.
func doneProblems(c *Criterion, command, tree string) []string {
	unchecked := ""
	if !c.Done {
		unchecked = "not checked: the criterion has no passing evidence"
	}
	if c.Evidence == "" {
		return []string{unchecked, "no evidence"}
	}
	if command == "" {
		return []string{unchecked, manualEvidenceProblem(c, tree)}
	}
	return []string{unchecked, runEvidenceProblem(c, tree)}
}

func manualEvidenceProblem(c *Criterion, tree string) string {
	if vague(c.Evidence) || !measurable(c.Evidence) {
		return "manual evidence is vague: name what you saw, with a path, a number, or quoted text"
	}
	if !strings.Contains(c.Evidence, "tree "+tree) {
		return "manual evidence has no current tree: check again, and write the tree line of brain dod run"
	}
	return ""
}

func runEvidenceProblem(c *Criterion, tree string) string {
	run := runEvidence.FindStringSubmatch(c.Evidence)
	if run == nil {
		return "command evidence must come from brain dod run"
	}
	if run[1] != tree {
		return "evidence is stale: the code changed after the run. Run brain dod run again"
	}
	if run[2] != critHash(c) {
		return "evidence is stale: the check or the pass condition changed after the run. Run brain dod run again"
	}
	if run[3] != wantedExit(c) || failedRun.MatchString(c.Evidence) {
		return "evidence shows a failed run"
	}
	return ""
}

const missingStanding = "- [ ] <the check of this repo passes>\n" +
	"  - check: <the check command of this repo, in backticks>\n" +
	"  - pass: exit 0"

// NewDod fills the template with the title and appends the standing criteria. With no
// standing file, a placeholder asks for the check of the repo, so lint fails until it is set.
func NewDod(template, title, standing string) string {
	block := missingStanding
	lines := splitLines(standing)
	for i, line := range lines {
		if itemLine.MatchString(line) {
			block = trimEnd(strings.Join(lines[i:], "\n"))
			break
		}
	}
	return trimEnd(strings.Replace(template, "<title>", title, 1)) + "\n" + block + "\n"
}

func trimEnd(s string) string {
	return strings.TrimRightFunc(s, isJSSpace)
}
