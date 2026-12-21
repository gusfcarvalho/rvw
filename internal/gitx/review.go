package gitx

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

// Blob is optional context for a live patch. Avoid large objects and
// network fetches in partial clones. Failure falls back to hunk context.
func Blob(id string) []byte {
	read := func(mode string) []byte {
		cmd := exec.Command("git", "cat-file", mode, id)
		cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
		out, _ := cmd.Output()
		return out
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(read("-s"))))
	if err != nil || n > 2<<20 {
		return nil
	}
	return read("blob")
}

// Worktree runs the Git operations of a live review of the working tree
// against the index or a single commit: staging and round snapshots.
type Worktree struct {
	root, prefix string
	// zero is set when the diff has no context lines (-U0).
	zero bool
	// untracked includes untracked files in fresh diffs; exclude lists
	// files kept out of them (the review file).
	untracked bool
	exclude   []string
}

// NewWorktree returns nil unless the diff args compare the working tree
// with the index or a single commit.
func NewWorktree(root string, args []string, untracked bool, exclude ...string) *Worktree {
	prefix, ok := stagePrefix(root, args)
	if !ok || prefix != "" && !filepath.IsLocal(filepath.FromSlash(prefix)) {
		return nil
	}
	return &Worktree{root: root, prefix: prefix, zero: zeroContext(args), untracked: untracked, exclude: exclude}
}

// path resolves a diff path to one relative to the repository root.
func (w *Worktree) path(name string) (string, error) {
	p := filepath.Join(filepath.FromSlash(w.prefix), filepath.FromSlash(name))
	if p == "." || !filepath.IsLocal(p) {
		return "", errors.New("invalid working tree path")
	}
	return p, nil
}

// StageFile runs git add on a file of the diff, both paths of a rename.
func (w *Worktree) StageFile(f *diff.File) error {
	paths := []string{f.Path()}
	if f.Status == diff.StatusRenamed && f.OldPath != "" && f.OldPath != f.Path() {
		paths = append(paths, f.OldPath)
	}
	for i, name := range paths {
		name, err := w.path(name)
		if err != nil {
			return err
		}
		info, err := os.Lstat(filepath.Join(w.root, name))
		deleted := i > 0 || f.Status == diff.StatusDeleted
		if deleted && !os.IsNotExist(err) || !deleted && (err != nil || info.IsDir()) {
			return fmt.Errorf("%s changed since review, reopen rvw", name)
		}
		paths[i] = name
	}
	// A literal path can still match an entire tracked directory when
	// the worktree has replaced it with a file. Avoid staging siblings
	// or descendants that weren't in the confirmation.
	ls := exec.Command("git", append([]string{"--literal-pathspecs", "ls-files", "-z", "--"}, paths...)...)
	ls.Dir = w.root
	index, err := ls.Output()
	if err != nil {
		return fmt.Errorf("read Git index: %w", err)
	}
	tracked := strings.Split(string(index), "\x00")
	for _, trackedPath := range tracked {
		if trackedPath != "" && !slices.Contains(paths, filepath.FromSlash(trackedPath)) {
			return errors.New("staging would also change other paths in the index")
		}
	}
	// With rvw HEAD the rename may already be staged, in which case
	// passing the vanished old path would make git add fail.
	if len(paths) == 2 && !slices.Contains(tracked, filepath.ToSlash(paths[1])) {
		paths = paths[:1]
	}
	cmd := exec.Command("git", append([]string{"--literal-pathspecs", "add", "-A", "--"}, paths...)...)
	cmd.Dir = w.root
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// stagePrefix reports whether the diff compares the working tree with the
// index or a single commit, and the directory its paths are relative to.
// Git's default paths are repo-relative even when invoked in a subdirectory.
func stagePrefix(root string, args []string) (string, bool) {
	if root == "" {
		return "", false
	}
	relative := output("config", "--bool", "diff.relative") == "true"
	prefix := ""
	var positional []string
	for _, arg := range args {
		if arg == "--" {
			break
		}
		switch {
		case arg == "--cached", arg == "--staged", arg == "--no-index", arg == "-R", arg == "--reverse":
			return "", false
		case arg == "--relative":
			relative = true
		case arg == "--no-relative":
			relative = false
			prefix = ""
		case strings.HasPrefix(arg, "--relative="):
			relative = false
			prefix = strings.TrimPrefix(arg, "--relative=")
		case !strings.HasPrefix(arg, "-"):
			positional = append(positional, arg)
		}
	}
	if len(positional) > 0 {
		revs := output(append([]string{"rev-parse", "--revs-only", "--no-flags", "--end-of-options"}, positional...)...)
		if len(strings.Fields(revs)) > 1 {
			return "", false
		}
	}
	if relative {
		prefix = output("rev-parse", "--show-prefix")
	}
	return prefix, true
}

// Apply applies a patch made from a fresh Diff to the index. Hunks
// without leading or trailing context must otherwise sit at the start or
// end of the file, which keeps a change from applying twice.
func (w *Worktree) Apply(patch string) error {
	args := []string{"apply", "--cached", "--whitespace=nowarn"}
	if w.zero {
		args = append(args, "--unidiff-zero")
	}
	if w.prefix != "" {
		args = append(args, "--directory="+w.prefix)
	}
	cmd := exec.Command("git", append(args, "-")...)
	cmd.Dir = w.root
	cmd.Stdin = strings.NewReader(patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("does not apply to the index: %s", strings.TrimPrefix(firstLine(msg), "error: "))
	}
	return nil
}

// Diff is the current diff of one file from the index to the working tree,
// the diff staging patches are made from. Paths are relative like the
// review's. It is empty when the file has nothing left to stage.
func (w *Worktree) Diff(name string) (string, error) {
	p, err := w.path(name)
	if err != nil {
		return "", err
	}
	args := []string{"--no-renames"}
	if w.zero {
		args = append(args, "-U0")
	}
	if w.prefix != "" {
		args = append(args, "--relative="+w.prefix)
	}
	args = append(args, "--", ":(top,literal)"+filepath.ToSlash(p))
	if !w.untracked {
		return Diff(args)
	}
	return DiffWithUntracked(args, w.exclude...)
}

// Read returns the current lines of a working tree file, none when it was
// deleted.
func (w *Worktree) Read(name string) ([]string, error) {
	p, err := w.path(name)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(w.root, p))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return diff.SplitLines(data), err
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// zeroContext reports whether the diff has hunks without context lines.
func zeroContext(args []string) bool {
	lines := output("config", "--int", "diff.context")
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if n, ok := strings.CutPrefix(arg, "--unified="); ok {
			lines = n
		} else if n, ok := strings.CutPrefix(arg, "-U"); ok && n != "" {
			lines = n
		}
	}
	return lines == "0"
}
