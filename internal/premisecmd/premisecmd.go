// Package premisecmd runs the brain premise subcommands.
package premisecmd

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/decide"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/premise"
	"github.com/d0whc3r/agent-brain/internal/scope"
	"github.com/d0whc3r/agent-brain/internal/stats"
)

type command func(args []string, stdout, stderr io.Writer) (int, error)

var commands = map[string]command{
	"list":    cmdList,
	"add":     cmdAdd,
	"show":    cmdShow,
	"update":  cmdUpdate,
	"rm":      cmdRm,
	"search":  cmdSearch,
	"stats":   stats.Run,
	"seen":    cmdSeen,
	"promote": cmdPromote,
	"check":   cmdCheck,
}

var filterSpec = map[string]cli.Kind{"repo": cli.String, "scope": cli.String, "status": cli.String}

// Run runs brain premise SUBCOMMAND. An unknown subcommand is a usage error.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 || commands[args[0]] == nil {
		return 1, cli.Usage("")
	}
	return commands[args[0]](args[1:], stdout, stderr)
}

func openStore(stderr io.Writer) (*premise.Store, error) {
	store, err := premise.Open(paths.Home())
	if err != nil {
		return nil, err
	}
	store.Warn = stderr
	return store, nil
}

// filter returns the --repo, --scope, and --status flags as a filter. An unset --scope keeps every scope.
func filter(f cli.Flags, status string) premise.Filter {
	out := premise.Filter{Repo: f.Str("repo"), Status: status}
	if s, ok := f.Value("scope"); ok {
		out.Scope = &s
	}
	return out
}

func cmdList(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, filterSpec)
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("list takes no text")
	}
	status, ok := f.Value("status")
	if !ok {
		status = "active"
	}
	if !slices.Contains(premise.Statuses, status) {
		return 1, cli.Usage("list needs --status active or candidate")
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	list, err := store.List(filter(f, status))
	if err != nil {
		return 2, err
	}
	writePremises(stdout, list)
	return 0, nil
}

func cmdAdd(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := addFlags(args)
	if err != nil {
		return 1, err
	}
	home := paths.Home()
	config, err := scope.Load(home)
	if err != nil {
		return 2, err
	}
	if s, ok := f.Value("scope"); !ok || !scope.ValidScope(s, config) {
		names := append(config.Names(), `"*"`)
		return 1, cli.Usage("add needs --scope " + strings.Join(names, ", "))
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	added, err := store.Add(premise.Premise{
		ID:       f.Str("id"),
		Text:     f.Pos[0],
		Strength: f.Str("strength"),
		Scope:    f.Str("scope"),
		Repos:    f.List("repo"),
		Source:   f.Str("source"),
		Status:   f.Str("status"),
	})
	if err != nil {
		return 2, err
	}
	fmt.Fprintln(stdout, added.ID)
	// The hint goes to stderr, so a script that reads the id from stdout keeps working.
	io.WriteString(stderr, repeatHint(config, store, added))
	return 0, nil
}

// addFlags reads the flags of premise add and checks the text, strength, and status.
func addFlags(args []string) (cli.Flags, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{
		"strength": cli.String,
		"scope":    cli.String,
		"id":       cli.String,
		"source":   cli.String,
		"repo":     cli.List,
		"status":   cli.String,
	})
	if err != nil {
		return f, err
	}
	if len(f.Pos) != 1 {
		return f, cli.Usage("add needs one TEXT argument")
	}
	if !slices.Contains(premise.Strengths, f.Str("strength")) {
		return f, cli.Usage("add needs --strength always, never, or prefer")
	}
	status := f.Str("status")
	if status != "" && !slices.Contains(premise.Statuses, status) {
		return f, cli.Usage("add needs --status active or candidate")
	}
	return f, nil
}

// repeatHint names the premise that the local model sees as the same rule, or the model
// failure. It returns "" when there is nothing to say.
func repeatHint(config scope.Config, store *premise.Store, added premise.Premise) string {
	repeat, err := decide.RepeatOf(config, store, added)
	if err != nil {
		return "local model: " + err.Error() + "\n"
	}
	if repeat == nil {
		return ""
	}
	return fmt.Sprintf("possible repeat of %s (confidence %.2f, local model): %s\n", repeat.ID, repeat.Confidence, repeat.Text)
}

// cmdShow prints the premise line, then the body: the reason and the exceptions.
func cmdShow(args []string, stdout, stderr io.Writer) (int, error) {
	id, err := oneArg(args, "show")
	if err != nil {
		return 1, err
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	p, err := store.Get(id)
	if err != nil {
		return cli.ExitCode(err), err
	}
	writePremises(stdout, []premise.Premise{p})
	if p.Body != "" {
		fmt.Fprintf(stdout, "\n%s\n", p.Body)
	}
	return 0, nil
}

// cmdUpdate changes only the fields that its flags set.
func cmdUpdate(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{
		"text":     cli.String,
		"strength": cli.String,
		"scope":    cli.String,
		"repo":     cli.List,
		"source":   cli.String,
		"status":   cli.String,
	})
	if err != nil {
		return 1, err
	}
	c := premise.Changes{
		Text:     value(f, "text"),
		Strength: value(f, "strength"),
		Scope:    value(f, "scope"),
		Source:   value(f, "source"),
		Status:   value(f, "status"),
	}
	if repos := f.List("repo"); len(repos) > 0 {
		c.Repos = repos
	}
	empty := c.Text == nil && c.Strength == nil && c.Scope == nil && c.Repos == nil && c.Source == nil && c.Status == nil
	if len(f.Pos) != 1 || empty {
		return 1, cli.Usage("update needs one ID and at least one of --text, --strength, --scope, --repo, --source, --status")
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	if _, err := store.Update(f.Pos[0], c); err != nil {
		return cli.ExitCode(err), err
	}
	return 0, nil
}

func value(f cli.Flags, name string) *string {
	if v, ok := f.Value(name); ok {
		return &v
	}
	return nil
}

func cmdRm(args []string, stdout, stderr io.Writer) (int, error) {
	id, err := oneArg(args, "rm")
	if err != nil {
		return 1, err
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	if _, err := store.Delete(id); err != nil {
		return cli.ExitCode(err), err
	}
	return 0, nil
}

func cmdSearch(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, filterSpec)
	if err != nil {
		return 1, err
	}
	if len(f.Pos) != 1 {
		return 1, cli.Usage("search needs one QUERY argument")
	}
	status, ok := f.Value("status")
	if ok && !slices.Contains(premise.Statuses, status) {
		return 1, cli.Usage("search needs --status active or candidate")
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	found, err := store.Search(f.Pos[0], filter(f, status))
	if err != nil {
		return 2, err
	}
	writePremises(stdout, found)
	return 0, nil
}

var origins = []string{"correction", "defect"}

// cmdSeen records one repeat of a rule: today or --date, the repo, and the origin.
func cmdSeen(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"repo": cli.String, "origin": cli.String, "date": cli.String})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) != 1 || f.Str("repo") == "" || !slices.Contains(origins, f.Str("origin")) {
		return 1, cli.Usage("seen needs ID --repo name --origin correction|defect")
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	if _, err := store.See(f.Pos[0], f.Str("date"), f.Str("repo"), f.Str("origin")); err != nil {
		return cli.ExitCode(err), err
	}
	return 0, nil
}

// cmdPromote makes a candidate active, so reviews apply it.
func cmdPromote(args []string, stdout, stderr io.Writer) (int, error) {
	id, err := oneArg(args, "promote")
	if err != nil {
		return 1, err
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	active := "active"
	if _, err := store.Update(id, premise.Changes{Status: &active}); err != nil {
		return cli.ExitCode(err), err
	}
	return 0, nil
}

// cmdCheck prints each note in memory/premises that add or update would reject. list,
// reviews, and the session hook skip such a note.
func cmdCheck(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, nil)
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("check takes no arguments")
	}
	store, err := openStore(stderr)
	if err != nil {
		return 2, err
	}
	premises, problems, err := store.Scan()
	if err != nil {
		return 2, err
	}
	for _, p := range problems {
		fmt.Fprintf(stdout, "%s: %s\n", p.File, p.Reason)
	}
	if len(problems) > 0 {
		return 1, nil
	}
	fmt.Fprintf(stdout, "ok: %d premises\n", len(premises))
	return 0, nil
}

func oneArg(args []string, name string) (string, error) {
	f, err := cli.Parse(args, nil)
	if err != nil {
		return "", err
	}
	if len(f.Pos) != 1 {
		return "", cli.Usage(name + " needs one argument")
	}
	return f.Pos[0], nil
}

func writePremises(stdout io.Writer, items []premise.Premise) {
	for _, p := range items {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", p.ID, p.Scope, p.Strength, p.Text)
	}
}
