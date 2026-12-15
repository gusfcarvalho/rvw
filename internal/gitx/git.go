// Package gitx wraps the git commands rvw relies on.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// diffBase forces a plain, parseable patch regardless of user configuration
// (colors, external diff drivers, custom or missing a/ b/ prefixes, quoting).
var diffBase = []string{
	"-c", "core.quotepath=false",
	"diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/",
}

// DiffCommand is the git command line rvw runs for the given user arguments.
func DiffCommand(args []string) []string {
	return append(append([]string{"git"}, diffBase...), args...)
}

// Diff runs `git diff` with the given arguments and returns the patch.
func Diff(args []string) (string, error) {
	return runDiff(args, nil)
}

func runDiff(args, env []string) (string, error) {
	cmd := exec.Command("git", DiffCommand(args)[1:]...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	// git diff exits 1 when differences exist with --exit-code / --no-index.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 && strings.TrimSpace(stderr.String()) == "" {
		err = nil
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git diff: %s", msg)
	}
	return stdout.String(), nil
}

// Passthrough runs `git diff` attached to the terminal, for output formats
// rvw does not render itself (--stat, --name-only, ...). It returns git's
// exit code.
func Passthrough(args []string) (int, error) {
	cmd := exec.Command("git", append([]string{"diff"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func output(args ...string) string {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// RepoRoot returns the top-level directory of the current repository, or ""
// outside a repository.
func RepoRoot() string { return output("rev-parse", "--show-toplevel") }

// HeadCommit returns the full hash of HEAD, or "" when there is none.
func HeadCommit() string { return output("rev-parse", "--verify", "--quiet", "HEAD") }

// Branch returns the current branch name, or "" when detached.
func Branch() string { return output("symbolic-ref", "--quiet", "--short", "HEAD") }

// UserName returns git's configured user.name.
func UserName() string { return output("config", "user.name") }
