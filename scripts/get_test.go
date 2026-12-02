// Package scripts tests the shell scripts of the repo. It holds tests only.
package scripts

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const version = "1.2.3"

// The fake brain writes its arguments as one line to INSTALL_LOG.
const fakeBrain = "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$INSTALL_LOG\"\n"

type box struct {
	base, home, dist, stubs, log string
}

func archiveName() string {
	return fmt.Sprintf("agent-brain_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
}

// newBox makes a scratch HOME and a dist folder with a release archive and its checksums.txt.
func newBox(t *testing.T) *box {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &box{base, filepath.Join(base, "home"), filepath.Join(base, "dist"), filepath.Join(base, "stubs"), filepath.Join(base, "install.log")}
	for _, dir := range []string{b.home, b.dist, b.stubs} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data := tarGz(t, map[string]string{"brain": fakeBrain, "flows/README.md": "flows\n"})
	writeFile(t, filepath.Join(b.dist, archiveName()), string(data))
	sum := sha256.Sum256(data)
	writeFile(t, filepath.Join(b.dist, "checksums.txt"), hex.EncodeToString(sum[:])+"  "+archiveName()+"\n")
	return b
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf strings.Builder
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, text := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return []byte(buf.String())
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

type result struct {
	code           int
	stdout, stderr string
}

// run starts get.sh the way bash runs it from curl. answers nil means no terminal.
func (b *box) run(t *testing.T, flags []string, answers []string, env ...string) result {
	t.Helper()
	tty := filepath.Join(b.base, "no-tty")
	if answers != nil {
		tty = filepath.Join(b.base, "answers")
		writeFile(t, tty, strings.Join(answers, "\n")+"\n")
	}
	cmd := exec.Command("/bin/bash", append([]string{"get.sh"}, flags...)...)
	cmd.Env = append([]string{
		"HOME=" + b.home,
		"PATH=" + b.stubs + ":/usr/bin:/bin",
		"BRAIN_DOWNLOAD_URL=file://" + b.dist,
		"BRAIN_TTY=" + tty,
		"INSTALL_LOG=" + b.log,
	}, env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code, stdout.String(), stderr.String()}
}

func (b *box) installCalls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(b.log)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func (b *box) release() string {
	return filepath.Join(b.home, ".local", "share", "agent-brain", "releases", version)
}

func TestGetWithYesUnpacksAndInstalls(t *testing.T) {
	b := newBox(t)

	out := b.run(t, []string{"--yes"}, nil)

	if out.code != 0 {
		t.Fatalf("exit %d: %s", out.code, out.stderr)
	}
	if !strings.Contains(out.stdout, "Unpacked the brain into "+b.release()+"\n") {
		t.Errorf("stdout: %s", out.stdout)
	}
	if _, err := os.Stat(filepath.Join(b.release(), "flows", "README.md")); err != nil {
		t.Error(err)
	}
	if got := b.installCalls(t); !slices.Equal(got, []string{"install"}) {
		t.Errorf("install calls: %q", got)
	}
}

func TestGetAnswersSetTheInstallOptions(t *testing.T) {
	b := newBox(t)
	if err := os.Mkdir(filepath.Join(b.home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Home folder, home repo, Codex, LSP, git guard, dry run, apply.
	out := b.run(t, nil, []string{"~/my-home", "git@example.com:me/home.git", "n", "n", "", "y", "y"})

	if out.code != 0 {
		t.Fatalf("exit %d: %s", out.code, out.stderr)
	}
	options := "--home " + filepath.Join(b.home, "my-home") + " --home-repo git@example.com:me/home.git --no-codex --no-lsp"
	if got := b.installCalls(t); !slices.Equal(got, []string{"install --dry-run " + options, "install " + options}) {
		t.Errorf("install calls: %q", got)
	}
	if !strings.Contains(out.stderr, "Set up Codex? (Y/n) [Y]: ") || strings.Contains(out.stderr, "agy") {
		t.Errorf("stderr: %s", out.stderr)
	}
}

func TestGetStopsAfterTheDryRunWhenTheUserSaysNo(t *testing.T) {
	b := newBox(t)

	out := b.run(t, nil, []string{"", "-", "", "", "y", "n"})

	if out.code != 0 {
		t.Fatalf("exit %d: %s", out.code, out.stderr)
	}
	if got := b.installCalls(t); !slices.Equal(got, []string{"install --dry-run"}) {
		t.Errorf("install calls: %q", got)
	}
	if !strings.Contains(out.stdout, "Nothing installed. Run "+filepath.Join(b.release(), "brain")+" install to install later.\n") {
		t.Errorf("stdout: %s", out.stdout)
	}
}

func TestGetPassesOptionsToTheInstall(t *testing.T) {
	b := newBox(t)

	out := b.run(t, []string{"--yes", "--", "--no-lsp", "--dry-run"}, nil)

	if out.code != 0 {
		t.Fatalf("exit %d: %s", out.code, out.stderr)
	}
	if got := b.installCalls(t); !slices.Equal(got, []string{"install --no-lsp --dry-run"}) {
		t.Errorf("install calls: %q", got)
	}
}

// serveReleases serves list, with $SRV as the server URL, at /releases, and the files of dist
// at /dl/. It returns the env that points get.sh at the list.
func (b *box) serveReleases(t *testing.T, list string) []string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases" {
			io.WriteString(w, strings.ReplaceAll(list, "$SRV", "http://"+r.Host))
			return
		}
		http.ServeFile(w, r, filepath.Join(b.dist, filepath.Base(r.URL.Path)))
	}))
	t.Cleanup(srv.Close)
	return []string{"BRAIN_DOWNLOAD_URL=", "BRAIN_RELEASES_URL=" + srv.URL + "/releases"}
}

// release is one pretty-printed release object of the GitHub API, with the assets first.
func release(tag, assets string) string {
	return `  {
    "assets": [` + assets + `],
    "tag_name": "` + tag + `",
    "draft": false,
    "prerelease": false,
    "author": {"login": "bot"},
    "body": "notes with } and { and \"tag_name\": \"v0.0.1\""
  }`
}

func asset(name string) string {
	return `
      {"name": "` + name + `", "uploader": {"login": "bot"}, "browser_download_url": "$SRV/dl/` + name + `"}`
}

func TestGetReadsTheGitHubRelease(t *testing.T) {
	b := newBox(t)
	env := b.serveReleases(t, "[\n"+release("v"+version, asset("checksums.txt")+","+asset(archiveName()))+"\n]\n")

	out := b.run(t, []string{"--yes"}, nil, env...)

	if out.code != 0 {
		t.Fatalf("exit %d: %s", out.code, out.stderr)
	}
	if got := b.installCalls(t); !slices.Equal(got, []string{"install"}) {
		t.Errorf("install calls: %q", got)
	}
}

func TestGetSkipsAReleaseWithoutAssets(t *testing.T) {
	b := newBox(t)
	env := b.serveReleases(t, "[\n"+release("v9.9.9", "")+",\n"+release("v"+version, asset(archiveName())+","+asset("checksums.txt"))+"\n]\n")

	out := b.run(t, []string{"--yes"}, nil, env...)

	if out.code != 0 || !strings.Contains(out.stdout, "Downloading the agent brain "+version+" ") {
		t.Fatalf("exit %d: %s %s", out.code, out.stdout, out.stderr)
	}
	if got := b.installCalls(t); !slices.Equal(got, []string{"install"}) {
		t.Errorf("install calls: %q", got)
	}
}

func TestGetStopsWhenNoReleaseHasAssets(t *testing.T) {
	b := newBox(t)
	env := b.serveReleases(t, "[\n"+release("v9.9.9", "")+",\n"+release("v"+version, asset("checksums.txt"))+"\n]\n")

	out := b.run(t, []string{"--yes"}, nil, env...)

	want := fmt.Sprintf("✗ No brain release has a binary for %s/%s yet. See https://github.com/d0whc3r/agent-brain/releases\n", runtime.GOOS, runtime.GOARCH)
	if out.code != 1 || !strings.HasSuffix(out.stderr, want) {
		t.Errorf("exit %d, stderr: %q", out.code, out.stderr)
	}
	if _, err := os.Stat(b.log); err == nil {
		t.Error("brain install ran")
	}
}

func TestGetStops(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, b *box) []string
		flags []string
		want  string
	}{
		{"missing git", func(t *testing.T, b *box) []string { return []string{"PATH=" + b.stubs} },
			[]string{"--yes"}, "✗ git not found. Install it with: "},
		{"no terminal", func(t *testing.T, b *box) []string { return nil },
			nil, "✗ No terminal to ask in. Run with --yes"},
		{"checksum mismatch", func(t *testing.T, b *box) []string {
			writeFile(t, filepath.Join(b.dist, "checksums.txt"), strings.Repeat("0", 64)+"  "+archiveName()+"\n")
			return nil
		}, []string{"--yes"}, "✗ checksum mismatch for " + archiveName()},
		{"unsupported OS", func(t *testing.T, b *box) []string {
			writeFile(t, filepath.Join(b.stubs, "uname"), "#!/bin/sh\necho Windows_NT\n")
			return nil
		}, []string{"--yes"}, "✗ unsupported OS: Windows_NT."},
		{"unsupported CPU", func(t *testing.T, b *box) []string {
			writeFile(t, filepath.Join(b.stubs, "uname"), "#!/bin/sh\ncase \"$1\" in -s) echo Linux ;; *) echo riscv64 ;; esac\n")
			return nil
		}, []string{"--yes"}, "✗ unsupported CPU: riscv64."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := newBox(t)
			env := c.setup(t, b)

			out := b.run(t, c.flags, nil, env...)

			if out.code != 1 || !strings.Contains(out.stderr, c.want) {
				t.Errorf("exit %d, stderr: %s", out.code, out.stderr)
			}
			if _, err := os.Stat(b.log); err == nil {
				t.Error("brain install ran")
			}
		})
	}
}

func TestGetPrefersTheLatestReleaseOverAStaleList(t *testing.T) {
	b := newBox(t)
	latest := release("v"+version, asset(archiveName())+","+asset("checksums.txt"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			io.WriteString(w, "[\n"+release("v0.0.1", "")+"\n]\n")
		case "/releases/latest":
			io.WriteString(w, strings.ReplaceAll(latest, "$SRV", "http://"+r.Host))
		default:
			http.ServeFile(w, r, filepath.Join(b.dist, filepath.Base(r.URL.Path)))
		}
	}))
	t.Cleanup(srv.Close)

	out := b.run(t, []string{"--yes"}, nil, "BRAIN_DOWNLOAD_URL=", "BRAIN_RELEASES_URL="+srv.URL+"/releases?per_page=20")

	if out.code != 0 || !strings.Contains(out.stdout, "Downloading the agent brain "+version+" ") {
		t.Fatalf("exit %d: %s %s", out.code, out.stdout, out.stderr)
	}
}
