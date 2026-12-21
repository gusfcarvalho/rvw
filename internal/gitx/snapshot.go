package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RoundsRef chains the snapshots of every submitted round, newest first.
const RoundsRef = "refs/rvw/rounds"

// SnapshotReview is where a snapshot keeps the review it was taken with.
const SnapshotReview = ".rvw/review.json"

// Snapshot records the working tree, untracked files included, as a commit
// on RoundsRef with the review at SnapshotReview. The index and working
// tree are left untouched. It returns the commit.
func (w *Worktree) Snapshot(review []byte, message string) (string, error) {
	dir, err := os.MkdirTemp("", "rvw-snapshot-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	if source := output("-C", w.root, "rev-parse", "--path-format=absolute", "--git-path", "index"); source != "" {
		if data, err := os.ReadFile(source); err == nil {
			if err := os.WriteFile(index, data, 0o600); err != nil {
				return "", err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	// rvw's own files never belong to the snapshot of the code.
	env := append(os.Environ(), "GIT_INDEX_FILE="+index,
		"GIT_AUTHOR_NAME=rvw", "GIT_AUTHOR_EMAIL=rvw@localhost",
		"GIT_COMMITTER_NAME=rvw", "GIT_COMMITTER_EMAIL=rvw@localhost")
	git := func(stdin []byte, args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + dir, "-c", "core.splitIndex=false"}, args...)...)
		cmd.Dir, cmd.Env = w.root, env
		if stdin != nil {
			cmd.Stdin = bytes.NewReader(stdin)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("snapshot: git %s: %s", args[0], firstLine(strings.TrimSpace(stderr.String()+" "+err.Error())))
		}
		return strings.TrimSpace(stdout.String()), nil
	}
	if _, err := git(nil, "add", "-A", "--", ":/", ":(top,exclude).rvw"); err != nil {
		return "", err
	}
	for _, path := range w.exclude {
		abs, err := filepath.Abs(path)
		if err != nil || path == "" {
			continue
		}
		if rel, err := filepath.Rel(w.root, abs); err == nil && filepath.IsLocal(rel) {
			if _, err := git(nil, "rm", "-q", "--cached", "--ignore-unmatch", "--", ":(top,literal)"+filepath.ToSlash(rel)); err != nil {
				return "", err
			}
		}
	}
	blob, err := git(review, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	if _, err := git(nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+SnapshotReview); err != nil {
		return "", err
	}
	tree, err := git(nil, "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", tree, "-m", message}
	parent := output("-C", w.root, "rev-parse", "--verify", "--quiet", RoundsRef)
	if parent != "" {
		args = append(args, "-p", parent)
	}
	commit, err := git(nil, args...)
	if err != nil {
		return "", err
	}
	// Only move the ref from the parent read above, in case another rvw
	// recorded a round meanwhile.
	update := []string{"update-ref", "-m", message, RoundsRef, commit}
	if parent != "" {
		update = append(update, parent)
	} else {
		update = append(update, "")
	}
	if _, err := git(nil, update...); err != nil {
		return "", err
	}
	return commit, nil
}
