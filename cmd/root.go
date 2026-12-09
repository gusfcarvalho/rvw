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
	reviewFile string
	print      bool
	color      string
	noColor    bool
	theme      string
	noMouse    bool
	noWrap     bool
	tabWidth   int
	stdin      bool
	reviewer   string
	help       bool
	version    bool
}

const longHelp = `rvw is a drop-in replacement for "git diff" built for reviewing.

It runs git diff with the arguments you give it and shows the result in an
interactive viewer: changed words are underlined, and you can leave comments
on any line, range of lines or file. Comments are saved (as you go) to a JSON
file, by default .rvw/review.json at the repository root, written so an LLM
can read it and act on it; it can also reply inside the threads.

Any argument rvw does not know is passed to git diff, so everything you do
with git diff works: rvw main...HEAD, rvw --cached, rvw HEAD~3 -- docs/.
Output formats rvw does not render (--stat, --name-only, ...) are handed to
git directly. When stdout is not a terminal (or with --print), the diff is
printed with highlighting and existing comments instead.

Keys (press ? in the viewer for the full list):
  j/k ↑/↓  move          c / enter  comment (or reply)    S  submit review
  n/p      next/prev hunk   v       select a range        q  quit
  ]/[      next/prev file   r e d x reply edit delete resolve`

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
			return run(o, gitArgs)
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
	f.BoolVar(&o.noWrap, "no-wrap", false, "start with long lines truncated instead of wrapped")
	f.IntVar(&o.tabWidth, "tab-width", 4, "tab width")
	f.BoolVar(&o.stdin, "stdin", false, "read the diff from stdin instead of running git diff")
	f.StringVar(&o.reviewer, "reviewer", "", "reviewer name (default: git config user.name)")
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

func run(o *options, gitArgs []string) error {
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

	interactive := !o.print && isTerminal(os.Stdout)
	readStdin := o.stdin || (len(gitArgs) == 1 && gitArgs[0] == "-") ||
		(len(gitArgs) == 0 && interactive && !isTerminal(os.Stdin) && stdinIsPipe())

	var patch string
	var err error
	if readStdin {
		var data []byte
		data, err = io.ReadAll(os.Stdin)
		patch = string(data)
		gitArgs = nil
	} else {
		patch, err = gitx.Diff(gitArgs)
	}
	if err != nil {
		return err
	}
	files := diff.Parse(patch)
	worddiff.AnnotateFiles(files)

	rev, path, err := loadReview(o, gitArgs, readStdin)
	if err != nil {
		return err
	}

	if !interactive {
		return printDiff(o, files, rev)
	}
	if len(files) == 0 {
		if len(gitArgs) == 0 && !readStdin {
			fmt.Fprintln(os.Stderr, "rvw: no unstaged changes (try rvw --cached, rvw HEAD or rvw main...HEAD)")
		} else {
			fmt.Fprintln(os.Stderr, "rvw: no changes")
		}
		return nil
	}

	res, err := tui.Run(tui.Config{
		Files:      files,
		Review:     rev,
		ReviewPath: path,
		Theme:      o.theme,
		Wrap:       !o.noWrap,
		Mouse:      !o.noMouse,
		TabWidth:   o.tabWidth,
		Title:      rev.DiffCommand,
	})
	if err != nil {
		return err
	}
	if res.SaveErr != nil {
		return fmt.Errorf("saving review: %w", res.SaveErr)
	}
	if n := len(rev.Comments); n > 0 || res.Saved {
		rel := relPath(path)
		pending := len(rev.Pending())
		switch {
		case res.Submitted:
			fmt.Fprintf(os.Stderr, "rvw: review submitted (%s, %d comments) → %s\n", rev.Verdict.Label(), n, rel)
		case pending > 0:
			fmt.Fprintf(os.Stderr, "rvw: %d comments (%d pending, not submitted) saved → %s\n", n, pending, rel)
		default:
			fmt.Fprintf(os.Stderr, "rvw: %d comments saved → %s\n", n, rel)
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

func loadReview(o *options, gitArgs []string, fromStdin bool) (*review.Review, string, error) {
	path := reviewPath(o)
	rev, err := review.Load(path)
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	reviewer := o.reviewer
	if reviewer == "" {
		reviewer = gitx.UserName()
	}
	if reviewer == "" {
		reviewer = os.Getenv("USER")
	}
	if rev == nil {
		rev = review.New(reviewer, now)
	}
	if reviewer != "" {
		rev.Reviewer = reviewer
	}
	rev.Repository = gitx.RepoRoot()
	rev.Branch = gitx.Branch()
	rev.HeadCommit = gitx.HeadCommit()
	if fromStdin {
		rev.DiffArgs = []string{}
		rev.DiffCommand = "(diff read from stdin)"
	} else {
		rev.DiffArgs = append([]string{}, gitArgs...)
		rev.DiffCommand = shellJoin(append([]string{"git", "diff"}, gitArgs...))
	}
	return rev, path, nil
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

func printDiff(o *options, files []*diff.File, rev *review.Review) error {
	if o.noColor {
		o.color = "never"
	}
	tty := isTerminal(os.Stdout)
	w := colorprofile.NewWriter(os.Stdout, os.Environ())
	switch o.color {
	case "never":
		w.Profile = colorprofile.NoTTY
	case "always":
		if p := colorprofile.Env(os.Environ()); p > colorprofile.ASCII {
			w.Profile = p
		} else {
			w.Profile = colorprofile.TrueColor
		}
	case "auto", "":
	default:
		return fmt.Errorf("invalid --color %q (want auto, always or never)", o.color)
	}
	opts := render.Options{Wrap: !o.noWrap}
	if tty {
		if width, _, err := term.GetSize(os.Stdout.Fd()); err == nil {
			opts.Width = width
		}
	}
	r := render.New(pickTheme(o.theme, tty && isTerminal(os.Stdin)), o.tabWidth)
	return r.Print(w, files, review.Index(files, rev.Comments), opts)
}
