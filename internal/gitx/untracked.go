package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// DiffWithUntracked lets Git treat untracked files as additions in working
// tree comparisons. Using the original diff command keeps pathspecs, filters,
// attributes and revision comparisons under Git's control.
func DiffWithUntracked(args []string, exclude ...string) (string, error) {
	var paths []string
	for i, arg := range args {
		if arg == "--" {
			paths = args[i+1:]
			break
		}
		switch arg {
		case "--cached", "--staged", "--no-index":
			return Diff(args)
		}
	}
	root := RepoRoot()
	if root == "" {
		return Diff(args)
	}
	names, conflicts, err := untrackedFiles(root, paths, exclude)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return Diff(args)
	}

	// Use a private copy, including any partially staged changes. An unborn
	// repository may have no index yet. Never create or lock the real one.
	dir, err := os.MkdirTemp("", "rvw-index-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	source := output("rev-parse", "--git-path", "index")
	if source == "" {
		return "", errors.New("could not locate the Git index")
	}
	data, err := os.ReadFile(source)
	if err == nil {
		if err := os.WriteFile(index, data, 0o600); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	// Intent-to-add writes an empty blob. Keep it and any index hooks out
	// of the repository too. Feed literal NUL-delimited paths via stdin so
	// filenames cannot become options or match other files.
	env := append(os.Environ(), "GIT_INDEX_FILE="+index)
	add := exec.Command("git", "--literal-pathspecs", "-c", "core.hooksPath="+dir, "-c", "core.splitIndex=false",
		"add", "--intent-to-add", "--pathspec-from-file=-", "--pathspec-file-nul")
	add.Dir = root
	add.Env = append(env, "GIT_OBJECT_DIRECTORY="+dir)
	add.Stdin = bytes.NewReader(names)
	if out, err := add.CombinedOutput(); err != nil {
		return "", fmt.Errorf("include untracked files: %w: %s", err, bytes.TrimSpace(out))
	}
	patch, err := runDiff(args, env)
	if err != nil || !conflicts {
		return patch, err
	}

	// A single index cannot contain both "x" and "x/y". Intent-to-add
	// evicts the conflicting tracked paths from the temporary index,
	// hiding their deletions in an unstaged diff. Recover them from Git.
	tracked, err := Diff(args)
	if err != nil {
		return "", err
	}
	return restoreMissingFiles(patch, tracked), nil
}

// Match complete file headers, including Git's quoting and any path prefixes.
// In comparisons against a commit the deletions may already be present.
func restoreMissingFiles(patch, tracked string) string {
	seen := make(map[string]bool)
	for line := range strings.Lines(patch) {
		if strings.HasPrefix(line, "diff --") {
			seen[line] = true
		}
	}
	var missing strings.Builder
	include := false
	for line := range strings.Lines(tracked) {
		if strings.HasPrefix(line, "diff --") {
			include = !seen[line]
		}
		if include {
			missing.WriteString(line)
		}
	}
	return patch + missing.String()
}

func untrackedFiles(root string, paths, exclude []string) (names []byte, conflicts bool, err error) {
	args := []string{"ls-files", "--others", "--killed", "--exclude-standard", "--full-name", "-t", "-z", "--"}
	if len(paths) == 0 {
		// git diff covers the whole repository even from a subdirectory.
		paths = []string{":/"}
	}
	out, err := exec.Command("git", append(args, paths...)...).Output()
	if err != nil {
		return nil, false, fmt.Errorf("list untracked files: %w", err)
	}
	var skip []string
	for _, path := range exclude {
		if path != "" {
			abs, err := filepath.Abs(path)
			if err != nil {
				return nil, false, err
			}
			skip = append(skip, abs)
		}
	}
	for entry := range bytes.SplitSeq(out, []byte{0}) {
		if len(entry) < 3 {
			continue
		}
		if entry[0] == 'K' {
			conflicts = true
			continue
		}
		name := string(entry[2:])
		// Nested repositories are listed as directories. Skip them along
		// with rvw's own files, even if .rvw predates its .gitignore.
		if strings.HasSuffix(name, "/") || strings.HasPrefix(name, ".rvw/") ||
			slices.Contains(skip, filepath.Join(root, name)) {
			continue
		}
		names = append(names, entry[2:]...)
		names = append(names, 0)
	}
	return names, conflicts, nil
}
