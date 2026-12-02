package install

import (
	"os"
	"path/filepath"
	"testing"
)

// receiptHome returns a home and a root with the hook catalog, which the receipt reads.
func receiptHome(t *testing.T) (home, root string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(home, "brain")
	write(t, filepath.Join(root, "hooks", "catalog.json"), newCatalog)
	return home, root
}

func TestReceiptListsEachHookTool(t *testing.T) {
	home, root := receiptHome(t)
	pluginDir := filepath.Join(root, "hooks", "opencode")
	link := filepath.Join(home, ".config", "opencode", "plugins", "brain-session-premises.js")
	write(t, filepath.Join(pluginDir, "session-premises.js"), "export {}\n")
	symlink(t, filepath.Join(pluginDir, "session-premises.js"), link)
	write(t, filepath.Join(home, ".claude", "settings.json"), `"/b/brain" hook session-start`+"\n")
	write(t, filepath.Join(home, ".codex", "hooks.json"), "node session-premises.mjs\n")

	items, _, err := WriteReceipt(root, ReceiptOptions{Home: home, BinDir: filepath.Join(home, "bin")})
	if err != nil {
		t.Fatal(err)
	}
	var where []string
	for _, i := range items {
		if i.Type == "hook" {
			where = append(where, i.Where)
		}
	}
	equal(t, where, []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".codex", "hooks.json"), link})
}

func TestReceiptNamesDroppedItems(t *testing.T) {
	home, root := receiptHome(t)
	skills := filepath.Join(home, ".claude", "skills")
	agents := filepath.Join(home, ".claude", "agents")
	bin := filepath.Join(home, "bin")
	mkdir(t, filepath.Join(root, "skills", "active", "brain-a"))
	write(t, filepath.Join(root, "agents", "brain-x.md"), "x\n")
	write(t, filepath.Join(root, "brain"), "x\n")
	symlink(t, filepath.Join(root, "agents", "brain-x.md"), filepath.Join(agents, "brain-x.md"))
	symlink(t, filepath.Join(root, "skills", "active", "brain-a"), filepath.Join(skills, "brain-a"))
	symlink(t, filepath.Join(home, "elsewhere"), filepath.Join(skills, "foreign"))
	symlink(t, filepath.Join(root, "brain"), filepath.Join(bin, "brain"))
	write(t, filepath.Join(home, ".claude", "settings.json"), `{"hooks":"\"/b/brain\" hook session-start"}`)
	o := ReceiptOptions{Home: home, BinDir: bin, Targets: []string{skills}, Claude: true}

	items, removed, err := WriteReceipt(root, o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, len(removed), 0)
	var got []string
	for _, i := range items {
		if i.Type != "mcp" {
			got = append(got, i.Type+" "+i.Name)
		}
	}
	equal(t, got, []string{"skills brain-a", "agents brain-x", "bin brain", "hook session-premises"})
	path := ReceiptPath(home)
	match(t, read(t, path), "^root\t.*\nskills\tbrain-a\t")

	// A new version drops the agent, so its link breaks. The skill link is already gone.
	for _, p := range []string{filepath.Join(root, "agents", "brain-x.md"), filepath.Join(skills, "brain-a")} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	_, removed, err = WriteReceipt(root, o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, removed, []Item{{"agents", "brain-x", filepath.Join(agents, "brain-x.md")}})
	if exists(filepath.Join(agents, "brain-x.md")) || !exists(filepath.Join(skills, "foreign")) {
		t.Error("the dropped link stays, or the foreign link is gone")
	}

	o.DryRun = true
	removed, notes, err := RemoveReceipt(root, o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, removed, []Item{{"bin", "brain", filepath.Join(bin, "brain")}})
	equal(t, len(notes), 0)
	if !exists(filepath.Join(bin, "brain")) || !exists(path) {
		t.Error("a dry run removed something")
	}

	o.DryRun = false
	removed, _, err = RemoveReceipt(root, o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, removed, []Item{{"bin", "brain", filepath.Join(bin, "brain")}})
	if exists(filepath.Join(bin, "brain")) || exists(path) || !exists(filepath.Join(skills, "foreign")) {
		t.Error("the bin link or the receipt stays, or the foreign link is gone")
	}

	_, notes, err = RemoveReceipt(root, o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, notes, []string{"no receipt"})
}

func TestReceiptOfOtherRootStays(t *testing.T) {
	home, root := receiptHome(t)
	other := filepath.Join(home, "other")
	mkdir(t, other)
	write(t, ReceiptPath(home), "root\t"+other+"\nbin\tbrain\t/x/brain\n")

	_, notes, err := RemoveReceipt(root, ReceiptOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, notes, []string{"receipt belongs to " + other + ". Skipped."})
	if !exists(ReceiptPath(home)) {
		t.Error("the receipt is gone")
	}
}

// movedHome writes a receipt whose root is gone: a dead skill link, and a bin link that another
// tool replaced since.
func movedHome(t *testing.T) (home, root, gone, skill, bin string) {
	home, root = receiptHome(t)
	gone = filepath.Join(home, "gone")
	skill = filepath.Join(home, "skills", "brain-a")
	bin = filepath.Join(home, "bin", "brain")
	symlink(t, filepath.Join(gone, "skills", "active", "brain-a"), skill)
	symlink(t, filepath.Join(home, "skills"), bin)
	write(t, ReceiptPath(home), "root\t"+gone+"\nskills\tbrain-a\t"+skill+"\nbin\tbrain\t"+bin+"\n")
	return home, root, gone, skill, bin
}

func TestOrphanReceiptGoesWithItsDeadLinks(t *testing.T) {
	home, root, gone, skill, bin := movedHome(t)

	removed, notes, err := RemoveReceipt(root, ReceiptOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, removed, []Item{{"skills", "brain-a", skill}})
	equal(t, notes, []string{"removed the receipt of " + gone + ", a checkout that is gone"})
	if exists(skill) || !exists(bin) || exists(ReceiptPath(home)) {
		t.Error("wrong links or receipt after the remove")
	}
}

func TestReceiptAfterMoveRemovesDeadLinks(t *testing.T) {
	home, root, _, skill, bin := movedHome(t)

	_, removed, err := WriteReceipt(root, ReceiptOptions{Home: home, BinDir: filepath.Join(home, "bin")})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, removed, []Item{{"skills", "brain-a", skill}})
	if exists(skill) || !exists(bin) {
		t.Error("wrong links after the write")
	}
	match(t, read(t, ReceiptPath(home)), "^root\t"+root+"\tdev\n")
}

func TestParseReceipt(t *testing.T) {
	equal(t, ParseReceipt("root\t/r\t1.0.0\nbin\tbrain\t/b\n"), Receipt{Root: "/r", Version: "1.0.0", Items: []Item{{"bin", "brain", "/b"}}})
	equal(t, ParseReceipt("root\t/r\n"), Receipt{Root: "/r"})
	equal(t, ParseReceipt("junk\n"), Receipt{})
}

func TestReceiptKeepsInstallOptions(t *testing.T) {
	home, root := receiptHome(t)
	args := []string{"--home", "/my brain/home", "--no-lsp", "--no-git-guard"}

	if _, _, err := WriteReceipt(root, ReceiptOptions{Home: home, BinDir: filepath.Join(home, "bin"), Args: args}); err != nil {
		t.Fatal(err)
	}

	match(t, read(t, ReceiptPath(home)), "\noptions\t--home\t/my brain/home\t--no-lsp\t--no-git-guard\n")
	r, err := ReadReceipt(ReceiptPath(home))
	if err != nil {
		t.Fatal(err)
	}
	equal(t, r.Options, args)
	equal(t, ParseReceipt("root\t/r\t1.0.0\nbin\tbrain\t/b\n").Options, []string(nil))
}
