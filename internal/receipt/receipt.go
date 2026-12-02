// Package receipt runs brain installed: it prints, writes, or removes the install receipt.
package receipt

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/install"
	"github.com/d0whc3r/agent-brain/internal/paths"
)

// Run runs brain installed [write --bin-dir DIR [--target PATH ...] [--claude] | remove].
// BRAIN_DRY_RUN=1 makes remove print the links and remove nothing.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return 2, err
	}
	if len(args) == 0 {
		return show(home, stdout, stderr)
	}
	if args[0] != "write" && (args[0] != "remove" || len(args) > 1) {
		return 1, cli.Usage("")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	root = strings.TrimSuffix(root, "/")
	if args[0] == "write" {
		return write(root, home, args[1:], stdout)
	}
	removed, notes, err := install.RemoveReceipt(root, install.ReceiptOptions{Home: home, DryRun: os.Getenv("BRAIN_DRY_RUN") == "1"})
	printRemoved(stdout, removed)
	if err != nil {
		return 2, err
	}
	for _, note := range notes {
		fmt.Fprintf(stdout, "note\t%s\n", note)
	}
	return 0, nil
}

func write(root, home string, args []string, stdout io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"target": cli.List, "bin-dir": cli.String, "claude": cli.Bool})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("")
	}
	if f.Str("bin-dir") == "" {
		return 1, cli.Usage("installed write needs --bin-dir DIR")
	}
	old, err := install.ReadReceipt(install.ReceiptPath(home))
	if err != nil {
		return 2, err
	}
	o := install.ReceiptOptions{Home: home, BinDir: f.Str("bin-dir"), Targets: f.List("target"), Claude: f.Bool("claude")}
	// installed write takes no install options, so it keeps the ones the last install recorded.
	if old != nil {
		o.Args = old.Options
	}
	items, removed, err := install.WriteReceipt(root, o)
	printRemoved(stdout, removed)
	if err != nil {
		return 2, err
	}
	fmt.Fprintf(stdout, "%d items in %s\n", len(items), install.ReceiptPath(home))
	return 0, nil
}

func printRemoved(stdout io.Writer, removed []install.Item) {
	for _, item := range removed {
		fmt.Fprintf(stdout, "removed\t%s\t%s\n", item.Type, item.Where)
	}
}

func show(home string, stdout, stderr io.Writer) (int, error) {
	r, err := install.ReadReceipt(install.ReceiptPath(home))
	if err != nil {
		return 2, err
	}
	if r == nil {
		io.WriteString(stderr, "no receipt. Run brain install\n")
		return 1, nil
	}
	fmt.Fprintf(stdout, "root\t%s\n", r.Root)
	if len(r.Options) > 0 {
		fmt.Fprintf(stdout, "options\t%s\n", strings.Join(r.Options, "\t"))
	}
	for _, i := range r.Items {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", i.Type, i.Name, i.Where)
	}
	return 0, nil
}
