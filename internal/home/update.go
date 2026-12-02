package home

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/flows"
	"github.com/d0whc3r/agent-brain/internal/gitx"
	"github.com/d0whc3r/agent-brain/internal/install"
	"github.com/d0whc3r/agent-brain/internal/paths"
)

const (
	releasesURL  = "https://api.github.com/repos/d0whc3r/agent-brain/releases?per_page=20"
	fetchTimeout = 60 * time.Second
	// maxDownload bounds an asset, so a wrong URL cannot fill the disk.
	maxDownload = 256 << 20
)

var httpClient = &http.Client{Timeout: 5 * time.Minute}

type release struct {
	TagName    string `json:"tag_name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// RunUpdate reports the latest release against the running version, and with --apply installs
// it. A brain root that is a git checkout updates with git instead, for development.
func RunUpdate(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"apply": cli.Bool})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("")
	}
	root, err := paths.Root()
	if err != nil {
		return 2, err
	}
	if exists(filepath.Join(root, ".git")) {
		return updateCheckout(root, f.Bool("apply"), stdout, stderr)
	}
	return updateRelease(f.Bool("apply"), stdout, stderr)
}

func updateRelease(apply bool, stdout, stderr io.Writer) (int, error) {
	url := os.Getenv("BRAIN_RELEASES_URL")
	if url == "" {
		url = releasesURL
	}
	rel, ok, err := pickRelease(url)
	if err != nil {
		return 2, fmt.Errorf("brain update: %w", err)
	}
	if !ok {
		msg := fmt.Sprintf("no brain release has a binary for %s/%s yet", runtime.GOOS, runtime.GOARCH)
		if apply {
			fmt.Fprintf(stderr, "brain update: %s\n", msg)
			return 1, nil
		}
		fmt.Fprintf(stdout, "current %s, %s\n", buildinfo.Version, msg)
		return 0, nil
	}
	latest := strings.TrimPrefix(rel.TagName, "v")
	fmt.Fprintf(stdout, "current %s, latest %s\n", buildinfo.Version, latest)
	if line := headline(rel.Body); line != "" {
		fmt.Fprintf(stdout, "notes: %s\n", line)
	}
	if latest == buildinfo.Version {
		fmt.Fprintf(stdout, "up to date with %s\n", latest)
		return 0, nil
	}
	if !apply {
		fmt.Fprintln(stdout, "run brain update --apply")
		return 0, nil
	}
	base := paths.ExpandHome("~/.local/share/agent-brain")
	if err := installRelease(base, rel, latest); err != nil {
		return 2, fmt.Errorf("brain update: %w", err)
	}
	fmt.Fprintf(stdout, "switched to %s\n", latest)
	return runInstall(filepath.Join(base, "releases", latest, "brain"), stdout, stderr)
}

// pickRelease takes <url>/latest when it has the assets of this platform, and else reads the
// list at url. The list of the GitHub API can lag minutes behind a new release, and /latest
// does not. /latest is a 404 before the first release, so the list is the fallback, not an error.
func pickRelease(url string) (release, bool, error) {
	var latest release
	if getJSON(strings.SplitN(url, "?", 2)[0]+"/latest", &latest) == nil {
		if rel, ok := newestWithAssets([]release{latest}); ok {
			return rel, true, nil
		}
	}
	var rels []release
	if err := getJSON(url, &rels); err != nil {
		return release{}, false, err
	}
	rel, ok := newestWithAssets(rels)
	return rel, ok, nil
}

// newestWithAssets picks the first published release with the archive of this platform and
// checksums.txt. release-please publishes a release before GoReleaser uploads its assets.
func newestWithAssets(rels []release) (release, bool) {
	for _, rel := range rels {
		if rel.Draft || rel.Prerelease || rel.TagName == "" {
			continue
		}
		name := archiveName(strings.TrimPrefix(rel.TagName, "v"))
		if assetURL(rel, name) != "" && assetURL(rel, "checksums.txt") != "" {
			return rel, true
		}
	}
	return release{}, false
}

func archiveName(version string) string {
	return fmt.Sprintf("agent-brain_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
}

// headline is the first line of the release notes with its Markdown heading marks cut.
func headline(body string) string {
	for line := range strings.Lines(body) {
		if line = strings.TrimSpace(strings.TrimLeft(line, "# ")); line != "" {
			return line
		}
	}
	return ""
}

// installRelease verifies the archive of this platform against checksums.txt, extracts it into
// releases/<version>, points the current link at it, and keeps only it and the previous release.
func installRelease(base string, rel release, version string) error {
	name := archiveName(version)
	archiveURL, sumsURL := assetURL(rel, name), assetURL(rel, "checksums.txt")
	if archiveURL == "" || sumsURL == "" {
		return fmt.Errorf("release %s has no %s or checksums.txt", rel.TagName, name)
	}
	want, err := checksumFor(sumsURL, name)
	if err != nil {
		return err
	}
	releases := filepath.Join(base, "releases")
	if err := os.MkdirAll(releases, 0o755); err != nil {
		return err
	}
	archive, err := os.CreateTemp(releases, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	if err := download(archiveURL, archive, want); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	dir, err := os.MkdirTemp(releases, ".extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := extract(archive, dir); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "brain")); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%s has no brain binary at its top level", name)
	}
	dest := filepath.Join(releases, version)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.Rename(dir, dest); err != nil {
		return err
	}
	current := filepath.Join(base, "current")
	previous, _ := os.Readlink(current)
	if err := switchLink(current, filepath.Join("releases", version)); err != nil {
		return err
	}
	return pruneReleases(releases, version, filepath.Base(previous))
}

func assetURL(rel release, name string) string {
	for _, a := range rel.Assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

// checksumFor reads the sha256 of name from a checksums.txt in the sha256sum format.
func checksumFor(url, name string) (string, error) {
	body, err := get(url)
	if err != nil {
		return "", err
	}
	defer body.Close()
	scan := bufio.NewScanner(io.LimitReader(body, 1<<20))
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := scan.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksums.txt has no line for %s", name)
}

// download writes url into dst and fails when its sha256 is not want.
func download(url string, dst io.Writer, want string) error {
	body, err := get(url)
	if err != nil {
		return err
	}
	defer body.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(body, maxDownload+1))
	if err != nil {
		return err
	}
	if n > maxDownload {
		return fmt.Errorf("download exceeds %d bytes", maxDownload)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return fmt.Errorf("checksum mismatch: want %s, got %s", want, got)
	}
	return nil
}

// extract unpacks a tar.gz into dir. It rejects an absolute path, a path with "..", a symlink
// that points outside dir, and any entry that is not a file, a folder, or a symlink.
func extract(r io.Reader, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := extractEntry(root, tr, h); err != nil {
			return err
		}
	}
}

func extractEntry(root *os.Root, tr *tar.Reader, h *tar.Header) error {
	name := filepath.FromSlash(h.Name)
	if !filepath.IsLocal(name) {
		return fmt.Errorf("unsafe path %q in the archive", h.Name)
	}
	mode := h.FileInfo().Mode().Perm()
	switch h.Typeflag {
	case tar.TypeDir:
		if err := root.MkdirAll(name, 0o755); err != nil {
			return err
		}
		return root.Chmod(name, mode)
	case tar.TypeReg:
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, tr); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		// OpenFile applies the umask, so set the mode of the archive.
		return root.Chmod(name, mode)
	case tar.TypeSymlink:
		target := filepath.FromSlash(h.Linkname)
		if filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(filepath.Dir(name), target)) {
			return fmt.Errorf("symlink %q points outside the release: %q", h.Name, h.Linkname)
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		return root.Symlink(target, name)
	}
	return fmt.Errorf("unsupported entry %q of type %q in the archive", h.Name, h.Typeflag)
}

// switchLink points link at target in one rename, so no reader sees a missing link.
func switchLink(link, target string) error {
	tmp := link + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, link)
}

// pruneReleases removes every release but keep, the new one, and previous, for a rollback.
func pruneReleases(releases, keep, previous string) error {
	all, err := names(releases)
	if err != nil {
		return err
	}
	for _, name := range all {
		if name == keep || name == previous || strings.HasPrefix(name, ".") {
			continue
		}
		if err := os.RemoveAll(filepath.Join(releases, name)); err != nil {
			return err
		}
	}
	return nil
}

// runInstall runs the install of the new release with the streams of this process, and with
// the install options that the receipt recorded.
func runInstall(brain string, stdout, stderr io.Writer) (int, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return 2, err
	}
	r, err := install.ReadReceipt(install.ReceiptPath(home))
	if err != nil {
		return 2, fmt.Errorf("brain update: %w", err)
	}
	args := []string{"install"}
	if r != nil {
		args = append(args, r.Options...)
	}
	cmd := exec.Command(brain, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		fmt.Fprintf(stderr, "brain update: the install failed with exit %d\n", exit.ExitCode())
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 2, fmt.Errorf("brain update: %w", err)
	}
	return 0, nil
}

func get(url string) (io.ReadCloser, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "agent-brain")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

func getJSON(url string, v any) error {
	body, err := get(url)
	if err != nil {
		return err
	}
	defer body.Close()
	return json.NewDecoder(io.LimitReader(body, 8<<20)).Decode(v)
}

// updateCheckout fetches origin and reports how the checkout at root stands against the default
// branch. With apply it fast-forwards the checkout. The developer builds and installs after.
func updateCheckout(root string, apply bool, stdout, stderr io.Writer) (int, error) {
	if _, err := gitx.Run(root, fetchTimeout, "fetch", "-q", "origin"); err != nil {
		fmt.Fprintf(stderr, "brain update: git fetch failed: %v\n", err)
		return 1, nil
	}
	s, err := readState(root)
	if err != nil {
		return 2, err
	}
	if !apply {
		tree := "clean"
		if s.dirty {
			tree = "dirty"
		}
		fmt.Fprintf(stdout, "branch %s, default %s, behind %d, ahead %d, %s\n", orDetached(s.branch), s.base, s.behind, s.ahead, tree)
		if s.behind > 0 {
			fmt.Fprintln(stdout, "run brain update --apply")
		}
		return 0, nil
	}
	if refusal := refuseReason(root, s); refusal != "" {
		fmt.Fprintf(stderr, "brain update: %s\n", refusal)
		return 1, nil
	}
	if s.behind == 0 {
		fmt.Fprintf(stdout, "up to date with %s\n", s.base)
		return 0, nil
	}
	if _, err := gitx.Run(root, fetchTimeout, "pull", "-q", "--ff-only"); err != nil {
		return 2, err
	}
	fmt.Fprintf(stdout, "pulled %d commits from %s. Build and install the brain:\n  cd %s\n  go build -o brain ./cmd/brain\n  ./brain install\n", s.behind, s.base, root)
	return 0, nil
}

type checkoutState struct {
	base, branch  string
	dirty         bool
	behind, ahead int
}

func readState(root string) (checkoutState, error) {
	base := flows.BaseRef(root)
	if base == "" {
		return checkoutState{}, fmt.Errorf("brain update: %s has no origin default branch", root)
	}
	s := checkoutState{base: base}
	s.branch, _ = gitx.Git(root, "branch", "--show-current")
	status, err := gitx.Run(root, 0, "status", "--porcelain")
	if err != nil {
		return s, err
	}
	s.dirty = strings.TrimSpace(status) != ""
	if counts, ok := gitx.Git(root, "rev-list", "--left-right", "--count", base+"...HEAD"); ok {
		fmt.Sscanf(counts, "%d %d", &s.behind, &s.ahead)
	}
	return s, nil
}

func refuseReason(root string, s checkoutState) string {
	if s.dirty {
		return "the work tree has changes. Commit or remove them first."
	}
	if !flows.IsDefaultBranch(root, s.branch, flows.OriginHead(root)) {
		return fmt.Sprintf("branch %s is not the default branch %s. Switch to it first.", orDetached(s.branch), s.base)
	}
	if s.ahead > 0 && s.behind > 0 {
		return fmt.Sprintf("the branch diverged from %s: ahead %d, behind %d. Rebase or reset it first.", s.base, s.ahead, s.behind)
	}
	return ""
}

func orDetached(branch string) string {
	if branch == "" {
		return "detached"
	}
	return branch
}
