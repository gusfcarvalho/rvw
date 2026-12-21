// Package cmd implements the rvw command line.
package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/gitx"
	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/tui"
	"github.com/gusfcarvalho/rvw/internal/version"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

type options struct {
	reviewFile  string
	print       bool
	color       string
	noColor     bool
	theme       string
	noMouse     bool
	noWrap      bool
	noPretty    bool
	noUntracked bool
	tabWidth    int
	stdin       bool
	reviewer    string
	open        string
	export      string
	screen      bool
	size        string
	allRemoved  bool
	allFiles    bool
	help        bool
	version     bool
}

const longHelp = `rvw is a drop-in replacement for "git diff" built for reviewing.

It runs git diff with the arguments you give it and shows the result in an
interactive viewer: changed words are underlined, and you can leave comments
on any line, range of lines or file. Comments are saved (as you go) to a JSON
file, by default .rvw/review.json at the repository root, written so an LLM
can read it and act on it; it can also reply inside the threads.

Working tree reviews include non-ignored untracked files as additions.
Use --no-untracked for tracked files only. Press A and confirm to stage a file,
or only the selected lines after v.

Any argument rvw does not know is passed to git diff, so everything you do
with git diff works: rvw main...HEAD, rvw --cached, rvw HEAD~3 -- docs/.
Output formats rvw does not render (--stat, --name-only, ...) are handed to
git directly. When stdout is not a terminal (or with --print), the diff is
printed with highlighting and existing comments instead.

Self-contained review files carry the diff along with the comments, so a
review can be reopened anywhere, exactly as it was:
  E (or ctrl+x)            in the viewer: snapshot diff, comments and screen
  rvw --export r.json      write diff + comments for the current diff
  rvw --open r.json        reopen one (changes are saved back to it)
  rvw --open r.json --screen   print the saved screen without a terminal

Keys (press ? in the viewer for the full list):
  j/k ↓/↑  move              c / enter  comment (or reply)    S  submit review
  ←/→      prev/next file    1 … 5      comment, question, issue, suggestion, nit
  n/p      next/prev hunk    v ⇧↑/⇧↓    select lines          q  quit
  P        pretty / source   Y          save diagram          A  stage file/selection
  R        review summary    D          inspect reply changes
  o/O      show removed lines with no counterpart (here/all)

Review replies (R then enter on a card, or D on a commented line):
  t              switch between the conversation and the diff
  ←/→ or p/n     previous / next change in this reply
  tab/shift+tab  next / previous reply with diffs
  a / A          all changes of the comment / stage the change shown
  x              resolve or reopen the thread (H shows resolved threads)
  esc            go back`

func newRootCmd() *cobra.Command {
	o := &options{}
	root := &cobra.Command{
		Use:                "rvw [git-diff-options] [<commit>...] [--] [<path>...]",
		Short:              "Review git diffs in the terminal and save comments for an LLM",
		Long:               longHelp,
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		SilenceUsage:       true,
		SilenceErrors:      true,
		RunE: func(cmd *cobra.Command, args []string) error {
			own, gitArgs := splitArgs(args)
			if err := cmd.Flags().Parse(own); err != nil {
				return err
			}
			switch {
			case o.help:
				return cmd.Help()
			case o.version:
				fmt.Fprintln(cmd.OutOrStdout(), version.String())
				return nil
			}
			return run(o, gitArgs, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	f := root.Flags()
	f.StringVarP(&o.reviewFile, "review-file", "f", "", "review JSON file (default: <repo>/.rvw/review.json)")
	f.BoolVar(&o.print, "print", false, "print the diff instead of opening the interactive viewer")
	f.StringVar(&o.color, "color", "auto", "when to use colors when printing: auto, always, never")
	f.Lookup("color").NoOptDefVal = "always"
	f.BoolVar(&o.noColor, "no-color", false, "same as --color=never")
	f.StringVar(&o.theme, "theme", "auto", "color theme: auto, dark, light")
	f.BoolVar(&o.noMouse, "no-mouse", false, "disable mouse support (keeps native text selection)")
	f.BoolVar(&o.noPretty, "no-pretty", false, "show original source without syntax colors, table formatting or diagram previews")
	f.BoolVar(&o.noWrap, "no-wrap", false, "start with long lines truncated instead of wrapped")
	f.BoolVar(&o.noUntracked, "no-untracked", false, "exclude untracked files from working tree reviews")
	f.IntVar(&o.tabWidth, "tab-width", 4, "tab width")
	f.BoolVar(&o.stdin, "stdin", false, "read the diff from stdin instead of running git diff")
	f.StringVar(&o.reviewer, "reviewer", "", "reviewer name (default: git config user.name)")
	f.StringVar(&o.open, "open", "", "open a review file (a snapshot or export) with its own diff, comments and saved screen")
	f.StringVar(&o.export, "export", "", "write a self-contained review file (diff + comments) to this path and exit")
	f.BoolVar(&o.screen, "screen", false, "print one frame of the viewer (the saved screen with --open) and exit")
	f.StringVar(&o.size, "size", "", "screen size for --screen, as WIDTHxHEIGHT")
	f.BoolVar(&o.allFiles, "all-files", false, "show all files in one scroll instead of one file at a time")
	f.BoolVar(&o.allRemoved, "all-removed", false, "show removed lines that have no counterpart in the new text instead of folding them")
	f.BoolVarP(&o.help, "help", "h", false, "show help")
	f.BoolVar(&o.version, "version", false, "show version")

	root.AddCommand(newCommentsCmd(), newVersionCmd())
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	if err := newRootCmd().Execute(); err != nil {
		if exit, ok := errors.AsType[exitError](err); ok {
			return int(exit)
		}
		fmt.Fprintln(os.Stderr, "rvw:", err)
		return 1
	}
	return 0
}

type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func isTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isTerminal(f)
}

// diffSource is where the diff shown comes from.
type diffSource int

const (
	fromGit diffSource = iota
	fromStdin
	// fromFile is the diff embedded in a self-contained review file.
	fromFile
)

func run(o *options, gitArgs []string, stdout, stderr io.Writer) error {
	if isPassthrough(gitArgs) {
		code, err := gitx.Passthrough(gitArgs)
		if err != nil {
			return err
		}
		if code != 0 {
			return exitError(code)
		}
		return nil
	}
	if o.open != "" {
		if o.reviewFile != "" && o.reviewFile != o.open {
			return errors.New("use either --open or --review-file, not both")
		}
		o.reviewFile = o.open
	}
	path := reviewPath(o)
	stored, err := review.Load(path)
	if err != nil {
		return err
	}
	if o.open != "" && stored == nil {
		return fmt.Errorf("no review file at %s", path)
	}

	interactive := !o.print && !o.screen && o.export == "" && isTerminalWriter(stdout)
	src := fromGit
	switch {
	case o.stdin || (len(gitArgs) == 1 && gitArgs[0] == "-") ||
		(len(gitArgs) == 0 && interactive && !isTerminal(os.Stdin) && stdinIsPipe()):
		src = fromStdin
	case o.reviewFile != "" && stored != nil && (stored.Patch != "" || stored.View != nil) && len(gitArgs) == 0:
		src = fromFile
	case o.open != "" && len(gitArgs) == 0:
		// A plain review file: show the same diff it was made on.
		gitArgs = stored.DiffArgs
		o.noUntracked = o.noUntracked || stored.NoUntracked
	}

	var patch string
	switch src {
	case fromStdin:
		var data []byte
		data, err = io.ReadAll(os.Stdin)
		patch = string(data)
		gitArgs = nil
	case fromFile:
		patch = stored.Patch
	default:
		if o.noUntracked {
			patch, err = gitx.Diff(gitArgs)
		} else {
			patch, err = gitx.DiffWithUntracked(gitArgs, path, o.export)
		}
	}
	if err != nil {
		return err
	}
	files := diff.Parse(patch)
	worddiff.AnnotateFiles(files)
	rev := prepareReview(o, stored, gitArgs, src, patch)

	cfg := tui.Config{
		Files:       files,
		Review:      rev,
		ReviewPath:  path,
		Theme:       o.theme,
		Wrap:        !o.noWrap,
		Mouse:       !o.noMouse,
		TabWidth:    o.tabWidth,
		Title:       rev.DiffCommand,
		Patch:       patch,
		SnapshotDir: filepath.Dir(path),
		AllRemoved:  o.allRemoved,
		AllFiles:    o.allFiles,
		NoPretty:    o.noPretty,
	}
	if src == fromGit {
		cfg.Blob = gitx.Blob
		if interactive {
			if w := gitx.NewWorktree(rev.Repository, gitArgs, !o.noUntracked, path); w != nil {
				cfg.Git = w
			}
		}
	}
	if src == fromFile {
		cfg.Title += "  · " + filepath.Base(path)
		cfg.View = rev.View
	}

	switch {
	case o.export != "":
		return exportReview(o.export, rev, patch, len(files), stderr)
	case o.screen:
		return printScreen(o, cfg, stdout)
	case !interactive:
		return printDiff(o, cfg, stdout)
	}
	if len(files) == 0 && len(rev.Comments) == 0 {
		if src == fromGit && len(gitArgs) == 0 {
			fmt.Fprintln(stderr, "rvw: no changes to review (try rvw --cached, rvw HEAD or rvw main...HEAD)")
		} else {
			fmt.Fprintln(stderr, "rvw: no changes")
		}
		return nil
	}

	res, err := tui.Run(cfg)
	if err != nil {
		return err
	}
	for _, s := range res.Snapshots {
		fmt.Fprintf(stderr, "rvw: snapshot saved → %s (rvw --open %s)\n", relPath(s), relPath(s))
	}
	if res.SaveErr != nil {
		return fmt.Errorf("saving review: %w", res.SaveErr)
	}
	if n := len(rev.Comments); n > 0 || res.Saved {
		rel := relPath(path)
		pending := len(rev.Pending())
		switch {
		case res.Submitted:
			fmt.Fprintf(stderr, "rvw: review submitted (%s, %d comments) → %s\n", rev.Verdict.Label(), n, rel)
			if r := res.Round; r != nil {
				fmt.Fprintf(stderr, "rvw: round %d snapshot %s, %d resolved comments archived (git show %.12s:%s)\n",
					r.Number, gitx.RoundsRef, len(r.Archived), r.Commit, gitx.SnapshotReview)
			}
		case pending > 0:
			fmt.Fprintf(stderr, "rvw: %d comments (%d pending, not submitted) saved → %s\n", n, pending, rel)
		default:
			fmt.Fprintf(stderr, "rvw: %d comments saved → %s\n", n, rel)
		}
	}
	return nil
}

func stdinIsPipe() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeNamedPipe != 0
}

func relPath(p string) string {
	wd, err := os.Getwd()
	if err != nil {
		return p
	}
	if r, err := filepath.Rel(wd, p); err == nil && len(r) < len(p) {
		return r
	}
	return p
}

func reviewPath(o *options) string {
	if o.reviewFile != "" {
		p, err := filepath.Abs(o.reviewFile)
		if err == nil {
			return p
		}
		return o.reviewFile
	}
	root := gitx.RepoRoot()
	if root == "" {
		root, _ = os.Getwd()
	}
	return review.DefaultPath(root)
}

// prepareReview fills in the metadata of the review being shown. A review
// opened with its own diff keeps the metadata it was saved with.
func prepareReview(o *options, rev *review.Review, gitArgs []string, src diffSource, patch string) *review.Review {
	if src == fromFile {
		if o.reviewer != "" {
			rev.Reviewer = o.reviewer
		}
		return rev
	}
	reviewer := o.reviewer
	if reviewer == "" {
		reviewer = gitx.UserName()
	}
	if reviewer == "" {
		reviewer = os.Getenv("USER")
	}
	if rev == nil {
		rev = review.New(reviewer, time.Now())
	}
	if reviewer != "" {
		rev.Reviewer = reviewer
	}
	rev.Repository = gitx.RepoRoot()
	rev.Branch = gitx.Branch()
	rev.HeadCommit = gitx.HeadCommit()
	rev.View = nil
	rev.NoUntracked = src == fromGit && o.noUntracked
	if src == fromStdin {
		// Keep the diff: it cannot be produced again.
		rev.DiffArgs = []string{}
		rev.DiffCommand = "(diff read from stdin)"
		rev.Patch = patch
	} else {
		rev.DiffArgs = append([]string{}, gitArgs...)
		rev.DiffCommand = shellJoin(append([]string{"git", "diff"}, gitArgs...))
		rev.Patch = ""
	}
	return rev
}

// exportReview writes a self-contained copy of the review: comments plus
// the diff they were made on.
func exportReview(path string, rev *review.Review, patch string, files int, stderr io.Writer) error {
	out := *rev
	out.Patch = patch
	out.View = nil
	if err := review.Save(path, &out); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "rvw: wrote %s (%d files, %d comments); open it with: rvw --open %s\n",
		relPath(path), files, len(rev.Comments), relPath(path))
	return nil
}

func pickTheme(name string, probe bool) render.Theme {
	switch name {
	case "light":
		return render.LightTheme()
	case "dark":
		return render.DarkTheme()
	}
	if probe && !lipgloss.HasDarkBackground(os.Stdin, os.Stdout) {
		return render.LightTheme()
	}
	return render.DarkTheme()
}

// colorWriter wraps w to apply the --color setting.
func colorWriter(o *options, w io.Writer) (*colorprofile.Writer, error) {
	if o.noColor {
		o.color = "never"
	}
	cw := colorprofile.NewWriter(w, os.Environ())
	switch o.color {
	case "never":
		cw.Profile = colorprofile.NoTTY
	case "always":
		if p := colorprofile.Env(os.Environ()); p > colorprofile.ASCII {
			cw.Profile = p
		} else {
			cw.Profile = colorprofile.TrueColor
		}
	case "auto", "":
	default:
		return nil, fmt.Errorf("invalid --color %q (want auto, always or never)", o.color)
	}
	return cw, nil
}

func printDiff(o *options, cfg tui.Config, stdout io.Writer) error {
	w, err := colorWriter(o, stdout)
	if err != nil {
		return err
	}
	tty := isTerminalWriter(stdout)
	opts := render.Options{Wrap: !o.noWrap, Raw: o.noPretty}
	if tty {
		if width, _, err := term.GetSize(os.Stdout.Fd()); err == nil {
			opts.Width = width
		}
	}
	r := render.New(pickTheme(o.theme, tty && isTerminal(os.Stdin)), o.tabWidth)
	r.Blob = cfg.Blob
	return r.Print(w, cfg.Files, review.Index(cfg.Files, cfg.Review.Comments), opts, !o.allRemoved)
}

// printScreen prints one frame of the viewer: the saved screen of a
// snapshot, or the initial screen otherwise.
func printScreen(o *options, cfg tui.Config, stdout io.Writer) error {
	w, err := colorWriter(o, stdout)
	if err != nil {
		return err
	}
	width, height := 120, 40
	switch {
	case o.size != "":
		if _, err := fmt.Sscanf(o.size, "%dx%d", &width, &height); err != nil || width < 20 || height < 5 {
			return fmt.Errorf("invalid --size %q (want WIDTHxHEIGHT, e.g. 120x40)", o.size)
		}
	case cfg.View != nil && cfg.View.Width > 0 && cfg.View.Height > 0:
		width, height = cfg.View.Width, cfg.View.Height
	case isTerminalWriter(stdout):
		if tw, th, err := term.GetSize(os.Stdout.Fd()); err == nil {
			width, height = tw, th
		}
	}
	_, err = fmt.Fprintln(w, tui.Screen(cfg, width, height))
	return err
}
