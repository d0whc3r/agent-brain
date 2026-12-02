package dod

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/d0whc3r/agent-brain/internal/gitx"
)

const runTimeout = 10 * time.Minute

// gitText runs git with no timeout, because a diff of a large tree can take longer than the
// default. A failure gives "", so a missing HEAD or a dir outside git hashes as empty.
func gitText(cwd string, args ...string) string {
	out, err := gitx.Run(cwd, 0, args...)
	if err != nil {
		return ""
	}
	return trimEnd(out)
}

// TreeFingerprint hashes HEAD and the content of each changed or untracked file, so it does
// not depend on the index: git add -N leaves it the same. --no-renames lists both paths of a
// rename, so a later delete of the old path changes the fingerprint. With no commit yet, every
// file in the index counts as changed.
func TreeFingerprint(cwd string) string {
	top := gitText(cwd, "rev-parse", "--show-toplevel")
	head := gitText(top, "rev-parse", "HEAD")
	hash := sha256.New()
	hash.Write([]byte(head))
	changedArgs := []string{"diff", "HEAD", "--name-only", "--no-renames", "-z"}
	if head == "" {
		changedArgs = []string{"ls-files", "-z"}
	}
	paths := strings.Split(gitText(top, changedArgs...), "\x00")
	paths = append(paths, strings.Split(gitText(top, "ls-files", "--others", "--exclude-standard", "-z"), "\x00")...)
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		if path == "" {
			continue
		}
		hash.Write([]byte("\x00" + path + "\x00"))
		data, err := os.ReadFile(filepath.Join(top, path))
		if err != nil {
			data = []byte("missing")
		}
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil))[:12]
}

// noGitAuth turns off git network auth: no ssh, no prompt, and no credential helper, so a push
// that the guarded regex misses fails at once. GIT_CONFIG_COUNT adds to the config pairs of env.
func noGitAuth(env []string) ([]string, error) {
	count := 0
	if raw := jsTrim(os.Getenv("GIT_CONFIG_COUNT")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("GIT_CONFIG_COUNT is not a number: %q", raw)
		}
		count = n
	}
	n := strconv.Itoa(count)
	return append(env,
		"GIT_SSH_COMMAND=false",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT="+strconv.Itoa(count+1),
		"GIT_CONFIG_KEY_"+n+"=credential.helper",
		"GIT_CONFIG_VALUE_"+n+"=",
	), nil
}

// runShell runs command with sh, as spawnSync with shell: true does. The status is the exit
// code, "null" for a kill by a signal, or "ETIMEDOUT".
// ponytail: at the timeout the shell gets SIGTERM, not its children, so a leftover process
// can still write files after the run. Kill the process group if that happens in practice.
func runShell(command, cwd string, env []string) (status, output string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	output = strings.ToValidUTF8(stdout.String()+stderr.String(), "\uFFFD")
	var exitErr *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "ETIMEDOUT", output, nil
	case runErr == nil:
		return "0", output, nil
	case errors.As(runErr, &exitErr) && exitErr.ExitCode() >= 0:
		return strconv.Itoa(exitErr.ExitCode()), output, nil
	case errors.As(runErr, &exitErr):
		return "null", output, nil
	}
	return "", "", runErr
}

// Result is the run of one command check.
type Result struct {
	Criterion     *Criterion
	Status        string
	Missing, Text []string
	Tail          string
	OK            bool
}

func runOne(c *Criterion, top string, env []string) (Result, error) {
	r := Result{Criterion: c}
	for _, m := range quoted.FindAllStringSubmatch(c.Pass, -1) {
		r.Text = append(r.Text, m[1])
	}
	command := commandOf(c)
	if guarded.MatchString(command) {
		r.Status = "refused"
		r.Tail = "refused: a check must not commit, push, reset, clean, or delete a branch"
		return r, nil
	}
	status, output, err := runShell(command, top, env)
	if err != nil {
		return r, err
	}
	for _, t := range r.Text {
		if !strings.Contains(output, t) {
			r.Missing = append(r.Missing, t)
		}
	}
	lines := strings.Split(trimEnd(output), "\n")
	r.Status = status
	r.Tail = strings.Join(lines[max(0, len(lines)-20):], "\n")
	r.OK = status == wantedExit(c) && len(r.Missing) == 0
	return r, nil
}

func quoteList(texts []string) string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = `"` + t + `"`
	}
	return strings.Join(out, ", ")
}

// evidenceText is the evidence of one result: the run, the exit code, and the quoted texts.
func evidenceText(r Result, ran string, stable bool) string {
	parts := []string{ran + " crit " + critHash(r.Criterion) + " exit " + r.Status}
	if len(r.Missing) > 0 {
		parts = append(parts, "missing "+quoteList(r.Missing))
	} else if len(r.Text) > 0 {
		parts = append(parts, "found "+quoteList(r.Text))
	}
	if !stable {
		parts = append(parts, "the checks changed the tree")
	}
	return strings.Join(parts, "; ")
}

// Ran is the outcome of RunDod: the new text of the DoD with the evidence of each command check.
type Ran struct {
	Text    string
	Results []Result
	Stable  bool
	Tree    string
}

// RunDod runs each command check at the repo top and writes its evidence. A criterion is
// checked when the exit code matches and the output holds each quoted text of pass. When
// the checks change the tree, as a formatter does, no criterion is checked: run again.
func RunDod(text, cwd string, now time.Time) (Ran, error) {
	top := gitText(cwd, "rev-parse", "--show-toplevel")
	if top == "" {
		top = cwd
	}
	env, err := noGitAuth(os.Environ())
	if err != nil {
		return Ran{}, err
	}
	before := TreeFingerprint(top)
	var results []Result
	for _, c := range Parse(text) {
		if commandOf(c) == "" {
			continue
		}
		r, err := runOne(c, top, env)
		if err != nil {
			return Ran{}, err
		}
		results = append(results, r)
	}
	tree := TreeFingerprint(top)
	stable := tree == before
	ran := "ran " + now.UTC().Format("2006-01-02T15:04:05.000Z") + " tree " + tree
	lines := splitLines(text)
	// Edit from the end, so an inserted evidence line does not move the lines above it.
	for i := len(results) - 1; i >= 0; i-- {
		r := results[i]
		c := r.Criterion
		evidence := "  - evidence: " + evidenceText(r, ran, stable)
		mark := " "
		if r.OK && stable {
			mark = "x"
		}
		lines[c.Line-1] = "- [" + mark + "] " + c.Outcome
		if c.EvidenceLine > 0 {
			lines[c.EvidenceLine-1] = evidence
			continue
		}
		lines = slices.Insert(lines, c.Last, evidence)
	}
	return Ran{Text: strings.Join(lines, "\n"), Results: results, Stable: stable, Tree: tree}, nil
}
