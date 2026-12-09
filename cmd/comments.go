package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/version"
)

func newCommentsCmd() *cobra.Command {
	var file, format string
	var clear bool
	c := &cobra.Command{
		Use:     "comments",
		Aliases: []string{"export"},
		Short:   "Print the saved review (markdown or json), or clear it",
		Long: `Print the saved review so it can be piped to an LLM or pasted elsewhere:

  rvw comments                 # markdown
  rvw comments --format json   # the raw review file
  rvw comments --clear         # delete the review file and start over`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := reviewPath(&options{reviewFile: file})
			if clear {
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					return err
				}
				fmt.Fprintln(cmd.ErrOrStderr(), "rvw: removed", relPath(path))
				return nil
			}
			rev, err := review.Load(path)
			if err != nil {
				return err
			}
			if rev == nil {
				return fmt.Errorf("no review found at %s", relPath(path))
			}
			out := cmd.OutOrStdout()
			switch format {
			case "md", "markdown":
				_, err = fmt.Fprint(out, review.Markdown(rev))
			case "json":
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				enc.SetEscapeHTML(false)
				err = enc.Encode(rev)
			default:
				err = fmt.Errorf("invalid --format %q (want md or json)", format)
			}
			return err
		},
	}
	c.Flags().StringVarP(&file, "review-file", "f", "", "review JSON file (default: <repo>/.rvw/review.json)")
	c.Flags().StringVar(&format, "format", "md", "output format: md or json")
	c.Flags().BoolVar(&clear, "clear", false, "delete the review file")
	return c
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the rvw version",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), version.String())
		},
	}
}
