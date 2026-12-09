// Command rvw is a terminal diff viewer for reviewing code: it shows git diff
// output with word-level change highlighting and lets you leave review
// comments that are saved as JSON for an LLM (or anyone) to act on.
package main

import (
	"os"

	"github.com/gusfcarvalho/rvw/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
