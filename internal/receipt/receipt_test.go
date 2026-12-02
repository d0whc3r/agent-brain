package receipt

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestShowPrintsTheReceipt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var out, errOut bytes.Buffer

	code, err := Run(nil, &out, &errOut)
	if code != 1 || err != nil || errOut.String() != "no receipt. Run brain install\n" {
		t.Fatalf("code %d, err %v, stderr %q", code, err, errOut.String())
	}

	path := filepath.Join(home, ".local", "share", "agent-brain", "installed.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("root\t/r\t1.0.0\nbin\tbrain\t/b/brain\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, err = Run(nil, &out, &errOut)
	if code != 0 || err != nil || out.String() != "root\t/r\nbin\tbrain\t/b/brain\n" {
		t.Fatalf("code %d, err %v, stdout %q", code, err, out.String())
	}
}

func TestBadArgsAreUsage(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"remove", "x"}} {
		if code, err := Run(args, &bytes.Buffer{}, &bytes.Buffer{}); code != 1 || err == nil {
			t.Errorf("%v: code %d, err %v", args, code, err)
		}
	}
}
