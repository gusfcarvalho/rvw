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

// Stager returns a whole-file staging action only for working-tree diffs.
// Git's default paths are repo-relative even when invoked in a subdirectory.
func Stager(root string, args []string) func(*diff.File) error {
	if root == "" {
		return nil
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
			return nil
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
			return nil
		}
	}
	if relative {
		prefix = output("rev-parse", "--show-prefix")
	}
	return func(f *diff.File) error {
		paths := []string{f.Path()}
		if f.Status == diff.StatusRenamed && f.OldPath != "" && f.OldPath != f.Path() {
			paths = append(paths, f.OldPath)
		}
		for i, name := range paths {
			name = filepath.Join(prefix, filepath.FromSlash(name))
			if name == "." || !filepath.IsLocal(name) {
				return errors.New("invalid working tree path")
			}
			info, err := os.Lstat(filepath.Join(root, name))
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
		ls.Dir = root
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
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
}
