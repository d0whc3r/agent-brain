package home

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
)

type entry struct {
	name, body, link string
	mode             int64
	kind             byte
}

func tarGz(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body)), Typeflag: e.kind, Linkname: e.link}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// goodArchive holds a brain that prints its arguments, a flow, and a symlink inside the release.
func goodArchive(t *testing.T) []byte {
	return tarGz(t, []entry{
		{name: "brain", body: "#!/bin/sh\necho \"new brain $*\"\n", mode: 0o755, kind: tar.TypeReg},
		{name: "flows/", mode: 0o755, kind: tar.TypeDir},
		{name: "flows/a.md", body: "flow\n", mode: 0o644, kind: tar.TypeReg},
		{name: "templates/home/README.md", body: "home\n", mode: 0o600, kind: tar.TypeReg},
		{name: "flows/link.md", link: "a.md", kind: tar.TypeSymlink},
	})
}

// serveRelease serves a release list: a release for each bare version with no assets, then
// version with archive and a checksums.txt, which holds sum, or the sha256 of archive when sum
// is "". An empty version adds no release with assets.
func serveRelease(t *testing.T, version string, archive []byte, sum string, bare ...string) {
	t.Helper()
	name := fmt.Sprintf("agent-brain_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
	if sum == "" {
		raw := sha256.Sum256(archive)
		sum = hex.EncodeToString(raw[:])
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	var rels []map[string]any
	for _, v := range bare {
		rels = append(rels, map[string]any{"tag_name": "v" + v, "body": "## Pending\n", "assets": []any{}})
	}
	if version != "" {
		rels = append(rels, map[string]any{
			"tag_name": "v" + version,
			"body":     "## Faster sync\n\nDetails.\n",
			"assets": []map[string]string{
				{"name": name, "browser_download_url": srv.URL + "/archive"},
				{"name": "checksums.txt", "browser_download_url": srv.URL + "/sums"},
			},
		})
	}
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(rels)
	})
	mux.HandleFunc("/archive", func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  other.tar.gz\n%s  %s\n", strings.Repeat("0", 64), sum, name)
	})
	t.Setenv("BRAIN_RELEASES_URL", srv.URL+"/releases")
}

// releaseEnv runs the brain from a release root at version, with HOME in a temp dir.
func releaseEnv(t *testing.T, version string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BRAIN_ROOT", t.TempDir())
	old := buildinfo.Version
	buildinfo.Version = version
	t.Cleanup(func() { buildinfo.Version = old })
	return filepath.Join(home, ".local", "share", "agent-brain")
}

func TestUpdateReportsLatest(t *testing.T) {
	base := releaseEnv(t, "1.0.0")
	serveRelease(t, "1.1.0", goodArchive(t), "")

	code, stdout, _ := invoke(t, RunUpdate)

	if code != 0 || stdout != "current 1.0.0, latest 1.1.0\nnotes: Faster sync\nrun brain update --apply\n" {
		t.Fatalf("code %d stdout %q", code, stdout)
	}
	if exists(base) {
		t.Fatal("a report changed the install")
	}
}

func TestUpdateAlreadyLatest(t *testing.T) {
	base := releaseEnv(t, "1.1.0")
	serveRelease(t, "1.1.0", goodArchive(t), "")

	code, stdout, _ := invoke(t, RunUpdate, "--apply")

	if code != 0 || !strings.HasSuffix(stdout, "up to date with 1.1.0\n") || exists(base) {
		t.Fatalf("code %d stdout %q", code, stdout)
	}
}

func TestUpdateInstallsRelease(t *testing.T) {
	base := releaseEnv(t, "1.0.0")
	releases := filepath.Join(base, "releases")
	for _, v := range []string{"0.8.0", "1.0.0"} {
		put(t, releases, map[string]string{v + "/brain": "old"})
	}
	if err := os.Symlink(filepath.Join("releases", "1.0.0"), filepath.Join(base, "current")); err != nil {
		t.Fatal(err)
	}
	serveRelease(t, "1.1.0", goodArchive(t), "")

	code, stdout, stderr := invoke(t, RunUpdate, "--apply")

	if code != 0 || !strings.HasSuffix(stdout, "switched to 1.1.0\nnew brain install\n") {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
	if link, _ := os.Readlink(filepath.Join(base, "current")); link != filepath.Join("releases", "1.1.0") {
		t.Fatalf("current -> %q", link)
	}
	names, _ := names(releases)
	if strings.Join(names, ",") != "1.0.0,1.1.0" {
		t.Fatalf("releases = %v", names)
	}
	info, err := os.Stat(filepath.Join(releases, "1.1.0", "templates", "home", "README.md"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, err = %v", info, err)
	}
	if read(t, filepath.Join(releases, "1.1.0", "flows", "link.md")) != "flow\n" {
		t.Fatal("the symlink does not point at the flow")
	}
}

func TestUpdateSkipsAReleaseWithoutAssets(t *testing.T) {
	t.Run("report", func(t *testing.T) {
		releaseEnv(t, "1.1.0")
		serveRelease(t, "1.1.0", goodArchive(t), "", "1.2.0")

		code, stdout, _ := invoke(t, RunUpdate)

		if code != 0 || stdout != "current 1.1.0, latest 1.1.0\nnotes: Faster sync\nup to date with 1.1.0\n" {
			t.Fatalf("code %d stdout %q", code, stdout)
		}
	})
	t.Run("apply", func(t *testing.T) {
		base := releaseEnv(t, "1.0.0")
		serveRelease(t, "1.1.0", goodArchive(t), "", "1.2.0")

		code, stdout, stderr := invoke(t, RunUpdate, "--apply")

		if code != 0 || !strings.HasSuffix(stdout, "switched to 1.1.0\nnew brain install\n") {
			t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
		}
		if link, _ := os.Readlink(filepath.Join(base, "current")); link != filepath.Join("releases", "1.1.0") {
			t.Fatalf("current -> %q", link)
		}
	})
}

func TestUpdateWhenNoReleaseHasAssets(t *testing.T) {
	want := fmt.Sprintf("no brain release has a binary for %s/%s yet", runtime.GOOS, runtime.GOARCH)
	base := releaseEnv(t, "1.0.0")
	serveRelease(t, "", nil, "", "1.2.0", "1.1.0")

	code, stdout, _ := invoke(t, RunUpdate)
	if code != 0 || stdout != "current 1.0.0, "+want+"\n" {
		t.Fatalf("report: code %d stdout %q", code, stdout)
	}
	code, _, stderr := invoke(t, RunUpdate, "--apply")
	if code != 1 || stderr != "brain update: "+want+"\n" || exists(base) {
		t.Fatalf("apply: code %d stderr %q", code, stderr)
	}
}

func TestUpdateReusesInstallOptions(t *testing.T) {
	base := releaseEnv(t, "1.0.0")
	put(t, base, map[string]string{"installed.txt": "root\t/r\t1.0.0\noptions\t--home\t/my home\t--no-lsp\nbin\tbrain\t/b\n"})
	serveRelease(t, "1.1.0", goodArchive(t), "")

	code, stdout, stderr := invoke(t, RunUpdate, "--apply")

	if code != 0 || !strings.HasSuffix(stdout, "new brain install --home /my home --no-lsp\n") {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestUpdateRejectsBadArchives(t *testing.T) {
	brain := entry{name: "brain", body: "x", mode: 0o755, kind: tar.TypeReg}
	for _, c := range []struct {
		name    string
		archive []byte
		sum     string
		want    string
	}{
		{"checksum", goodArchive(t), strings.Repeat("a", 64), "checksum mismatch"},
		{"dotdot", tarGz(t, []entry{brain, {name: "../evil", body: "x", mode: 0o644, kind: tar.TypeReg}}), "", `unsafe path "../evil"`},
		{"absolute", tarGz(t, []entry{brain, {name: "/tmp/evil", body: "x", mode: 0o644, kind: tar.TypeReg}}), "", `unsafe path "/tmp/evil"`},
		{"symlink", tarGz(t, []entry{brain, {name: "out", link: "../../x", kind: tar.TypeSymlink}}), "", "points outside the release"},
		{"no brain", tarGz(t, []entry{{name: "flows/", mode: 0o755, kind: tar.TypeDir}}), "", "has no brain binary"},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := releaseEnv(t, "1.0.0")
			serveRelease(t, "1.1.0", c.archive, c.sum)

			_, err := RunUpdate([]string{"--apply"}, &bytes.Buffer{}, &bytes.Buffer{})

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v", err)
			}
			if exists(filepath.Join(base, "current")) || exists(filepath.Join(base, "releases", "1.1.0")) {
				t.Fatal("a bad archive was installed")
			}
			if left, _ := names(filepath.Join(base, "releases")); len(left) > 0 {
				t.Fatalf("temp files left: %v", left)
			}
		})
	}
}

// checkout makes a bare origin, a clone of it as the brain root, and a second clone that pushes
// one more commit, so the checkout is one commit behind after a fetch.
func checkout(t *testing.T) (brain, seed string) {
	t.Helper()
	origin, seed, brain := t.TempDir(), t.TempDir(), t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	gitIn(t, seed, "clone", "-q", origin, ".")
	gitIn(t, seed, "checkout", "-q", "-b", "main")
	commit(t, seed, "a.txt", "1\n")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, brain, "clone", "-q", origin, ".")
	commit(t, seed, "a.txt", "2\n")
	gitIn(t, seed, "push", "-q", "origin", "main")
	t.Setenv("BRAIN_ROOT", brain)
	return brain, seed
}

func commit(t *testing.T, repo, path, text string) {
	put(t, repo, map[string]string{path: text})
	gitIn(t, repo, "add", path)
	gitIn(t, repo, "commit", "-q", "-m", "change "+path)
}

func TestUpdateCheckoutReports(t *testing.T) {
	brain, _ := checkout(t)
	head := gitIn(t, brain, "rev-parse", "HEAD")

	code, stdout, _ := invoke(t, RunUpdate)

	if code != 0 || stdout != "branch main, default origin/main, behind 1, ahead 0, clean\nrun brain update --apply\n" {
		t.Fatalf("code %d stdout %q", code, stdout)
	}
	if gitIn(t, brain, "rev-parse", "HEAD") != head {
		t.Fatal("a report moved HEAD")
	}
}

func TestUpdateCheckoutRefuses(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, brain string)
		want  string
	}{
		{"dirty", func(t *testing.T, brain string) { put(t, brain, map[string]string{"a.txt": "edit\n"}) }, "work tree has changes"},
		{"branch", func(t *testing.T, brain string) { gitIn(t, brain, "checkout", "-q", "-b", "topic") }, "branch topic is not the default branch origin/main"},
		{"diverged", func(t *testing.T, brain string) { commit(t, brain, "local.txt", "x\n") }, "diverged from origin/main: ahead 1, behind 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			brain, _ := checkout(t)
			c.setup(t, brain)

			code, _, stderr := invoke(t, RunUpdate, "--apply")

			if code != 1 || !strings.Contains(stderr, c.want) {
				t.Fatalf("code %d stderr %q", code, stderr)
			}
		})
	}
}

func TestUpdateCheckoutPulls(t *testing.T) {
	brain, seed := checkout(t)

	code, stdout, _ := invoke(t, RunUpdate, "--apply")

	if code != 0 || !strings.HasPrefix(stdout, "pulled 1 commits from origin/main.") || !strings.Contains(stdout, "go build -o brain ./cmd/brain") {
		t.Fatalf("code %d stdout %q", code, stdout)
	}
	if gitIn(t, brain, "rev-parse", "HEAD") != gitIn(t, seed, "rev-parse", "HEAD") {
		t.Fatal("the pull did not fast-forward")
	}
	code, stdout, _ = invoke(t, RunUpdate, "--apply")
	if code != 0 || stdout != "up to date with origin/main\n" {
		t.Fatalf("code %d stdout %q", code, stdout)
	}
}

func TestPickReleasePrefersLatestOverAStaleList(t *testing.T) {
	name := archiveName("2.0.0")
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"tag_name": "v1.0.0", "assets": []}]`)
	})
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name": "v2.0.0", "assets": [{"name": %q, "browser_download_url": "x"}, {"name": "checksums.txt", "browser_download_url": "y"}]}`, name)
	})

	rel, ok, err := pickRelease(srv.URL + "/releases?per_page=20")

	if err != nil || !ok || rel.TagName != "v2.0.0" {
		t.Fatalf("rel %q ok %v err %v", rel.TagName, ok, err)
	}
}
