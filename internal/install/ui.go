package install

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// ui prints the steps of install and uninstall: a "[n/N] name" line for each step, the
// change, pass, skip, and warn lines below it, and the summary of the changes.
type ui struct {
	out, errOut io.Writer
	cmd         string
	home        string
	tty         bool
	dryRun      bool
	total       int
	count       int
	name        string
	open        bool
	lines       []line
	warnings    []string
	// changes holds "STATUS TYPE", one for each item, such as "added skills".
	changes                              []string
	bold, dim, red, green, yellow, reset string
}

// line is one status line. Status is added, updated, removed, unchanged, skipped, warning,
// or pass. The ui kinds are change, pass, skip, and warn.
type line struct {
	status, text string
}

// failure is an error that the ui prints as the failed step.
type failure struct{ msg string }

func (f failure) Error() string { return f.msg }

func fail(msg string) error { return failure{msg} }

func newUI(stdout, stderr io.Writer, cmd string, total int, dryRun bool) *ui {
	home, _ := os.UserHomeDir()
	u := &ui{out: stdout, errOut: stderr, cmd: cmd, home: home, total: total, dryRun: dryRun}
	u.tty = isTerminal(stdout)
	// Colors print only to a terminal, and never when NO_COLOR is set (https://no-color.org).
	if u.tty && os.Getenv("NO_COLOR") == "" {
		u.bold, u.dim, u.red, u.green, u.yellow, u.reset = "\033[1m", "\033[2m", "\033[31m", "\033[32m", "\033[33m", "\033[0m"
	}
	return u
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func (u *ui) step(name string) {
	u.endStep(false)
	u.count++
	u.name = name
	u.open = true
	u.lines = nil
	if u.tty {
		fmt.Fprintf(u.out, "%s[%d/%d] %s …%s", u.dim, u.count, u.total, name, u.reset)
	}
}

// endStep prints the step. A step without a line prints "no change" on its header line, and
// a step with one check or note prints it there. A failed step prints its lines below.
func (u *ui) endStep(failed bool) {
	if !u.open {
		return
	}
	u.open = false
	if u.tty {
		io.WriteString(u.out, "\r\033[K")
	}
	fmt.Fprintf(u.out, "%s[%d/%d] %s%s", u.bold, u.count, u.total, u.name, u.reset)
	if len(u.lines) == 0 && !failed {
		fmt.Fprintf(u.out, ": %sno change%s\n", u.dim, u.reset)
		return
	}
	if len(u.lines) == 1 && !failed {
		switch l := u.lines[0]; l.status {
		case "pass":
			fmt.Fprintf(u.out, ": %s\n", u.short(l.text))
			return
		case "skip":
			fmt.Fprintf(u.out, ": %s%s%s\n", u.dim, u.short(l.text), u.reset)
			return
		}
	}
	io.WriteString(u.out, "\n")
	for _, l := range u.lines {
		u.printLine(l)
	}
}

func (u *ui) printLine(l line) {
	switch l.status {
	case "change":
		mark := "✓"
		if u.dryRun {
			mark = "~"
		}
		fmt.Fprintf(u.out, "  %s%s%s %s\n", u.green, mark, u.reset, u.short(l.text))
	case "pass":
		fmt.Fprintf(u.out, "  %s✓%s %s\n", u.green, u.reset, u.short(l.text))
	case "skip":
		fmt.Fprintf(u.out, "  %s- %s%s\n", u.dim, u.short(l.text), u.reset)
	case "warn":
		fmt.Fprintf(u.out, "  %s!%s %s\n", u.yellow, u.reset, l.text)
	}
}

// short writes a path under the home directory with ~/. A sibling such as $HOME-repo stays whole.
func (u *ui) short(s string) string {
	return strings.ReplaceAll(s, u.home+"/", "~/")
}

// verb names a status for this run: "added", or "would add" in a dry run.
func (u *ui) verb(status string) string {
	if !u.dryRun {
		return status
	}
	return map[string]string{"added": "would add", "updated": "would update", "removed": "would remove"}[status]
}

// change prints "STATUS TEXT" and records count items of typ for the summary. An empty typ
// prints the line, but the summary does not count it.
func (u *ui) change(status, typ, text string, count int) {
	u.lines = append(u.lines, line{"change", u.verb(status) + " " + text})
	if typ == "" {
		return
	}
	for range count {
		u.changes = append(u.changes, status+" "+typ)
	}
}

// pass prints a check that passed. It is not a change.
func (u *ui) pass(text string) { u.lines = append(u.lines, line{"pass", text}) }

func (u *ui) skip(text string) { u.lines = append(u.lines, line{"skip", text}) }

// warn keeps absolute paths, because a user may paste the fix into a shell, and ~ does not
// expand inside quotes. The summary repeats each warning.
func (u *ui) warn(text string) {
	u.lines = append(u.lines, line{"warn", text})
	u.warnings = append(u.warnings, text)
}

// report prints the status lines of a config edit. An unchanged line prints nothing.
func (u *ui) report(typ string, ls []line) {
	for _, l := range ls {
		switch l.status {
		case "added", "updated", "removed":
			u.change(l.status, typ, l.text, 1)
		case "unchanged":
		case "skipped":
			u.skip("skipped " + l.text)
		case "warning":
			u.warn(l.text)
		default:
			u.pass(l.text)
		}
	}
}

// failed prints the failed step and its error.
func (u *ui) failed(err error) {
	u.endStep(true)
	fmt.Fprintf(u.errOut, "  %s✗ %s%s\n", u.red, u.short(err.Error()), u.reset)
	if u.count == 0 {
		return
	}
	fmt.Fprintf(u.errOut, "\n%s✗ Step %d/%d failed: %s%s\n", u.red+u.bold, u.count, u.total, u.name, u.reset)
	fmt.Fprintf(u.errOut, "Fix the error above, then run %s again. Each step is safe to run again.\n", u.cmd)
}

// plural prints "1 skill link" or "2 skill links".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// tally prints "type count, type count" in the order of the type names.
func tally(types []string) string {
	counts := map[string]int{}
	for _, t := range types {
		counts[t]++
	}
	names := make([]string, 0, len(counts))
	for t := range counts {
		names = append(names, t)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, t := range names {
		parts[i] = fmt.Sprintf("%s %d", t, counts[t])
	}
	return strings.Join(parts, ", ")
}

func (u *ui) tallyOf(status string) string {
	var types []string
	for _, c := range u.changes {
		if s, typ, _ := strings.Cut(c, " "); s == status {
			types = append(types, typ)
		}
	}
	return tally(types)
}

// changesText prints "added agents 4, skills 2; updated hook 1", or nothing.
func (u *ui) changesText() string {
	var parts []string
	for _, status := range []string{"added", "updated", "removed"} {
		if part := u.tallyOf(status); part != "" {
			parts = append(parts, u.verb(status)+" "+part)
		}
	}
	return strings.Join(parts, "; ")
}

func (u *ui) showWarnings() {
	for _, w := range u.warnings {
		fmt.Fprintf(u.out, "%s!%s %s\n", u.yellow, u.reset, w)
	}
}
