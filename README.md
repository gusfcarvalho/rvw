# rvw

`rvw` is a drop-in replacement for `git diff` built for **reviewing**. It shows
the diff in an interactive terminal viewer that underlines the exact words that
changed, and lets you leave review comments on lines, ranges or whole files.
Comments are saved as JSON written for an LLM (or any tool) to read, act on and
reply to.

```
▾ M  docs/VALIDATION.md                                                       +1 -1  ● 1
           @@ -12,5 +12,5 @@
  14     - | every generator spec type | `!has(self.providerConfig) …`, with the kind's inline fields listed | …
      14 ●+ | every generator spec type | `!has(self.providerConfig) …`, with the kind's inline fields listed; a field
            with a schema default counts as unset while it equals that default ([VALIDATION.md](./VALIDATION.md) G2) | …
            ╭─ ● question · pending ───────────────────────────────────────────────────── c1 ─╮
            │ Gustavo Carvalho · just now                                                     │
            │ Why does a default count as unset? Feels surprising for users.                   │
            ├─ claude · 2m ago ───────────────────────────────────────────────────────────────┤
            │ Defaults are applied before CEL runs, so a field equal to its default is…        │
            ╰──────────────────────────────────────────── r reply · e edit · d delete · x resolve ─╯
```

In the terminal, `; a field with a schema default … G2)` is underlined, bold and
on a stronger green background: only the words that changed are marked, not the
whole line.

## Features

- **Language-aware highlighting.** Code and Markdown fences use syntax colors
  over the existing diff backgrounds. Markdown tables get aligned columns
  and wrapped cells. Preview Mermaid flowcharts and Excalidraw
  scenes in the terminal, switch to the original text with `P`, or save an
  editable diagram with `Y`.
- **Word-level highlighting.** Removed and added lines are paired by similarity
  and diffed token by token. Changed words are underlined and emphasised; lines
  that were rewritten entirely are not cluttered with noise.
- **Rewrites you can review.** git reports a reworded passage as one block of
  removed lines followed by one block of added lines, so a sentence and its new
  version can end up a screen apart (worse, git often cuts a rewrite at stray
  blank lines, so old sections face unrelated new ones). rvw re-diffs those
  passages itself, ignoring isolated blank or `---` anchors: each line is
  shown right above its rewritten version (with word highlights), lines that are
  the same on both sides become context again, and removed text with no
  counterpart in the new text is folded into a single row (`o` to show it).
- **Untracked files** appear as additions in working tree reviews. Git's
  ignore rules and path filters apply. You can review and comment on new files
  without staging them. Press `A` to stage a file when you’re ready, or select
  lines with `v` and press `A` to stage only those.
- **Everything `git diff` accepts**: `rvw main...HEAD`, `rvw --cached`,
  `rvw HEAD~3 -- docs/`, `rvw --no-index a b`, `git diff | rvw`. Output formats
  rvw does not render (`--stat`, `--name-only`, `--word-diff`, …) go straight to git.
- **Review comments as threads.** Press `c` on a line, `v` to select a range, or
  `c` on a file header for a file-level comment. Pick a kind (`comment`,
  `question`, `issue`, `suggestion`, `nit`), reply, edit, resolve, delete.
- **Pending → submitted.** Comments are drafts (saved as you go) until you
  submit the review with `S`, which confirms all of them with a verdict
  (comment / request changes / approve) and an optional summary.
- **LLM-ready JSON** in `.rvw/review.json` (git-ignored automatically), with the
  exact code each comment refers to and built-in instructions for the reader.
  Replies an LLM appends to a thread show up inline the next time you open rvw.
- **Review replies from the summary.** Select a comment, step through the
  changes attached to one reply at a time, then resolve it or ask a follow-up.
  This works even after a fix removes the original line from the diff. Each
  change is checked against your files (staged, not staged, superseded by a
  later reply, or not in the working tree) and can be staged with `A`.
- **Resolved threads get out of the way.** They are hidden (`H` shows them),
  threads whose changes are all staged resolve themselves, and submitting
  archives resolved threads in a Git snapshot of the round.
- **Comments follow the code.** When lines move, comments move with them; when the
  code is gone they are shown as *outdated* with the snapshot they were made on.
- One file at a time (`←`/`→` to switch, `a` for all files), soft wrapping (or
  truncation with horizontal scroll), folding, "viewed" files,
  file and comment pickers, mouse wheel and click, dark and light themes.
- Non-interactive output when piped (`rvw | less -R`, `rvw --print`) including
  the comment threads.
- **Self-contained review files.** Snapshot the diff, the comments and the exact
  screen (`E` or `ctrl+x`), or export diff + comments (`--export`), and reopen
  them anywhere with `rvw --open`, even after the code changed or outside the repo.

## Install

With Go 1.26+:

```sh
go install github.com/gusfcarvalho/rvw@latest
```

Or download a binary from the [releases](https://github.com/gusfcarvalho/rvw/releases)
(Linux, macOS, Windows; amd64 and arm64).

Optionally make it a git subcommand: `git config --global alias.rv '!rvw'`.

## Usage

```sh
rvw                      # unstaged changes and untracked files
rvw --no-untracked       # tracked changes only, like git diff
rvw --cached             # staged changes
rvw main...HEAD          # a branch against main
rvw HEAD~1 -- cmd/       # any git diff arguments
gh pr diff 42 | rvw      # a diff from stdin
rvw --print | less -R    # non-interactive, colored
```

Working tree reviews such as `rvw`, `rvw HEAD` and `rvw -- docs/` include
untracked files by default. This also applies to printing, snapshots and
exports, so check for private files before sharing. The index and staged
changes stay untouched. rvw skips ignored files, nested repositories, its
own `.rvw/` directory and the active review and export files when collecting
untracked files.

Staged reviews, comparisons between commits, `--no-index`, piped patches
and saved diffs keep their original scope. Git handles output formats such
as `--stat` and `--name-only` directly.

rvw's own flags (everything else is passed to `git diff`):

| Flag | Description |
| --- | --- |
| `-f, --review-file <path>` | review JSON file (default `<repo>/.rvw/review.json`) |
| `--print` | print instead of opening the viewer |
| `--color[=auto\|always\|never]`, `--no-color` | colors when printing |
| `--theme auto\|dark\|light` | color theme (auto asks the terminal) |
| `--no-pretty` | start with original source, without syntax colors, table formatting or diagram previews |
| `--no-wrap` | start with long lines truncated |
| `--no-untracked` | exclude untracked files from working tree reviews |
| `--all-files` | show all files in one scroll instead of one at a time |
| `--all-removed` | show removed lines with no counterpart instead of folding them |
| `--no-mouse` | disable mouse (keeps native text selection) |
| `--tab-width <n>` | tab width (default 4) |
| `--stdin` | read the diff from stdin |
| `--reviewer <name>` | name on your comments (default `git config user.name`) |
| `--open <file>` | open a review file with its own diff, comments and saved screen |
| `--export <file>` | write diff + comments to a self-contained file and exit |
| `--screen` | print one frame of the viewer (the saved one with `--open`) and exit |
| `--size WxH` | screen size for `--screen` (default: saved size, terminal, or 120x40) |

Subcommands:

```sh
rvw comments                 # print the review as Markdown (paste it to an LLM)
rvw comments --format json   # print the raw review JSON
rvw comments --clear         # delete the review file and start over
rvw version
```

A git ref named `comments` or `version` would collide with these; use
`rvw refs/heads/comments` in that case.

### Keys

| Key | Action |
| --- | --- |
| `j`/`k`, `↓`/`↑` | next / previous line |
| `ctrl+d`/`ctrl+u`, `space`/`b` | half page / page down and up |
| `g`/`G` | top / bottom |
| `n`/`p` | next / previous hunk |
| `→`/`←`, `tab` | next / previous file, back where you left it |
| `]`/`[` | next / previous file header |
| `a` | one file at a time / all files |
| `}`/`{` | next / previous comment |
| `c` | comment on a line or file header, or reply to a thread |
| `enter` | comment or reply on a line, fold or unfold a file header, or reveal diagram source |
| `1` … `5` | new comment of a kind: comment, question, issue, suggestion, nit |
| `v`, `shift+↑`/`shift+↓`, `J`/`K` | select a range of lines (`ctrl`/`cmd`/`alt`+arrows too, when the terminal passes them on); then `c` or `1`…`5` |
| `r` / `e` / `d` / `x` | reply / edit / delete / resolve the thread on the line |
| `m` | mark the file as viewed (folds it) |
| `A` | stage the current file, even when folded, or only the selected lines (`enter` confirms, `esc` cancels) |
| `P` | switch between pretty view and original source, including in reply diffs |
| `Y` | save the selected diagram as an editable `.excalidraw` file |
| `z` / `Z` | fold the file / all files |
| `o` / `O` | show or fold removed lines that have no counterpart (here / everywhere) |
| `w` | toggle wrapping; `h`/`l` scroll when not wrapping |
| `f` / `C` | file list / comment list (type to filter, `tab` to inspect a comment) |
| `R` / `D` | review summary / inspect the thread on this line and its reply diffs |
| `S` | submit the review: confirm all pending comments |
| `E`, `ctrl+x` | save a snapshot: diff + comments + this exact screen (`ctrl+x` works anywhere, even while typing a comment) |
| `t` | switch between the conversation and the diff inside an open reply |
| `H` | show or hide resolved threads |
| `?` | open help, scroll with `↑`/`↓` or `space`/`b`, close with `esc` |
| `q` | quit (asks if comments are still pending) |

In the comment editor: `ctrl+s` (or `ctrl+enter` / `alt+enter` where the
terminal supports it) saves, `tab` changes the kind, `esc` cancels.

### Reviewing code and diagrams

rvw picks a syntax highlighter from the filename or the language on a Markdown
fence. The diff keeps its line numbers, red and green backgrounds, and
word-level emphasis. Press `P` to see the original text. This only changes
the display. Comments always quote the source.

Markdown pipe tables render with borders, highlighted headers and left,
center or right alignment from the separator row. Added and removed rows
share column widths. Long cells wrap independently. With wrapping off
(`w`), use `h` and `l` to scroll across the table. Each row keeps its
original line number for comments and selections. Press `P` to inspect
the Markdown, including spacing and alignment markers.

Live Git reviews can recognize tables even when the header falls outside
the diff. Piped patches and saved reviews need the header and separator
in the patch. Very narrow screens fall back to the original lines.

To preview a diagram, put this block in a Markdown file and open its diff in rvw.

````markdown
```mermaid
flowchart LR
  A[Client] --> B{Ready?}
  B -->|Yes| C[Send]
  B -->|No| D[Wait]
```
````

rvw previews Mermaid flowcharts in `mermaid` fences and `.mmd` or `.mermaid`
files. It also reads Excalidraw scenes in `excalidraw` or `json` fences,
`.excalidraw` and `.excalidraw.json` files, and JSON patches with a visible
`"type": "excalidraw"` marker. Live Git reviews can recover surrounding
fences from the original blob. Piped patches and shared reviews only have
the context included in the patch.

- Move to a preview and press `Enter` to inspect the source lines. A diagram
  with comments keeps those lines visible below the preview.
- Press `Y` on a preview in the main diff to save the updated scene, or the
  previous scene for a deletion. rvw writes a new `diagram-*.excalidraw`
  beside the review file, normally under `.rvw/`. Mermaid charts become
  editable shapes, labels, and connectors. Native scenes retain their JSON.
- Previews run locally. Terminal geometry is approximate and styling is
  simplified. Large, incomplete, or unsupported diagrams such as scenes
  with embedded images may display as source. Use `--no-pretty --all-removed`
  to print or review every source line in the patch.

### Staging files

In a live working tree review, press `z` to fold the current file, then
`A` and `Enter` to stage it. You can also press `A` while the file is open.
Check the path in the confirmation and press `Esc` to cancel. Marking a file
viewed with `m` advances to the next file when one is available.

Staging runs `git add` on the entire current file, including any edits made
after opening rvw. It also handles untracked files, deletions, and both paths
of a rename. The file stays in the current review with a staged badge.
Reopen rvw to refresh the diff. Staging is disabled for saved patches, piped
input, staged changes, and comparisons between commits.

To stage part of a file, select lines with `v` (or `shift+↑`/`shift+↓`) and
press `A`. rvw stages the changed lines you selected as they are now in the
working tree, like splitting a hunk in `git add -p`: added lines outside the
selection are left out and removed lines outside it are kept. The patch comes
from a fresh diff against the index, so it applies even in `rvw HEAD` reviews
and after earlier partial staging. Staged lines get a `✓` in the gutter and
the file header counts them. Renamed, binary and conflicted files can only be
staged whole.

Changes attached to replies are staged the same way: rvw finds the lines a
change wrote in the current file and stages the diff of those lines. See
[Staging an answer](#staging-an-answer).

## Sharing a review

A review file normally holds only comments; the diff comes from `git diff`.
Self-contained review files also carry the diff (`patch`), so they can be opened
anywhere and later, exactly as they were:

```sh
# In the viewer, press E (or ctrl+x, even while typing a comment):
#   → .rvw/snapshot-20261209-111500.json  (diff + comments + screen state)
rvw --open .rvw/snapshot-20261209-111500.json            # reopen it, same screen
rvw --open .rvw/snapshot-20261209-111500.json --screen   # print that screen and exit
rvw --export review.json main...HEAD                     # diff + comments, no screen state
rvw --open review.json HEAD                              # its comments, on a live git diff
```

A snapshot records the cursor, scroll position, folds, selection, an open
comment editor (with its text) or dialog, the terminal size and theme, and the
terminal environment (`TERM`, `COLORTERM`, color profile). Changes made after
opening a file are saved back to it.

## Working with an LLM

After a review, point your assistant at the file:

> Read `.rvw/review.json` and address the review. Append an assistant reply
> to each comment you address. For every fix, include all changes made for
> that reply as unified diff strings in the message's `diffs` array.
> Leave the thread status for me to decide.

The file explains itself (`instructions`), but in short:

```jsonc
{
  "schema_version": 1,
  "instructions": "…how to read and answer this file…",
  "diff_command": "git diff main...HEAD",
  "head_commit": "5ed4c5e…",
  "status": "submitted",           // or "in_progress" while comments are pending
  "verdict": "request_changes",    // "comment" | "approve"
  "summary": "Mostly good; please answer c1.",
  "comments": [
    {
      "id": "c1",
      "file": "docs/VALIDATION.md",
      "side": "new",               // "old" for removed lines, "file" for the whole file
      "line": 14,                  // start_side/start_line are set for ranges
      "kind": "question",          // comment | question | issue | suggestion | nit
      "status": "submitted",       // pending | submitted | resolved
      "hunk": "@@ -12,5 +12,5 @@",
      "code": ["+| every generator spec type | … G2) | …"],
      "thread": [
        {"author": "Gustavo Carvalho", "role": "reviewer", "body": "Why does a default count as unset?", "created_at": "…"},
        {"author": "claude", "role": "assistant", "body": "Defaults are applied before CEL runs…", "created_at": "…"}
      ]
    }
  ]
}
```

### Attaching changes to a reply

Each assistant message can include a `diffs` array. For example, a reply that
changes a default and its test could look like this.

```json
{
  "author": "assistant",
  "role": "assistant",
  "body": "Set the default timeout to 30 seconds and updated its test.",
  "created_at": "2026-12-15T14:00:00Z",
  "diffs": [
    "--- a/client.go\n+++ b/client.go\n@@ -12 +12 @@\n-const timeout = 0\n+const timeout = 30",
    "--- a/client_test.go\n+++ b/client_test.go\n@@ -21 +21 @@\n-want := 0\n+want := 30"
  ]
}
```

Use the files immediately before and after that reply's edits. Include every
affected file and leave unrelated work out. rvw looks for each block's `+` and
context lines in the current files, so they must be copied exactly; line
numbers only help to choose between equal matches. The top-level `patch` still holds
the review's original diff in self-contained files. Text-only answers can
omit `diffs`. Fenced `diff` or `patch` blocks in an assistant's `body` work too.

### Reviewing the answer

Reopen `rvw` after the assistant saves its replies. Reviews with assistant
replies open on the summary, even with a clean working tree. Press `R` from
the main diff to see the cards at any time. Saved snapshots restore their
recorded screen.

| Key | In the summary or an open card |
| --- | --- |
| `j` / `k`, `↓` / `↑` | select a card, or scroll inside an open card |
| `enter` or click | inspect a card, starting with the latest reply that has diffs |
| `→` / `←`, `n` / `p` | next / previous change within this reply |
| `tab` / `shift+tab` | cycle between replies with diffs on this comment |
| `t`, `enter` or `D` | switch between the change and the full conversation with the original selection |
| `}` / `{` | next / previous comment |
| `a` | switch between this reply's change and all changes of the comment |
| `A` | stage the change shown, or everything highlighted in all changes |
| `x` | resolve or reopen the selected thread |
| `H` | show or hide resolved threads |
| `r` / `e` / `d` | reply, edit your last message or delete the selected thread |
| `f` | jump to the original location when available |
| `esc` | return to the cards, then to the main diff |

Each change shows one hunk, with its file, line numbers and word highlights.
Incomplete snippets stay readable as supplied. Use `D` on a thread in the
main diff to inspect the same changes in place. In a live working tree
review, each change is checked against your files and marked:

| Mark | Meaning |
| --- | --- |
| not staged | the working tree has the change and the index does not yet |
| ✓ staged | the index has it too (or it was committed) |
| superseded by c4 | a later change rewrote the lines it wrote; stage that one |
| not in the working tree | the files do not have it: the reply's diff may be wrong |

Summary cards count them, for example `3 diff blocks · 1 to stage · 1 superseded`.

### Staging an answer

A reply's diff describes its own edit, from the files before it to the files
after it. When several comments changed the same lines, say c2 and then c4 on
one paragraph, only the last diff still matches the file, and the index may
never have held the text the first one started from. So rvw never applies a
reply's diff to the index. It finds the lines the change wrote in the current
file and stages the current diff of those lines, as `git add -p` would.

- `A` on a change stages its lines. Staging c4 stages the paragraph with both
  fixes, and the confirmation names the other comments whose changes are on
  those lines.
- `a` shows all changes of the comment as staging sees them: the current diff
  around every change of its replies, with what `A` stages highlighted.
- Staged lines include your own unstaged edits on them: the index cannot hold
  a fix without the line it fixes.

A thread resolves itself when the changes of its latest reply are all staged,
including changes superseded by a staged one. This also happens when rvw
opens, after staging outside rvw. Resolved threads are hidden: `H` shows them,
`x` reopens one.

### Rounds

Submitting a live working tree review (`S`) records the round in Git: a commit
under `refs/rvw/rounds` holds the working tree, untracked files included, and
the review at `.rvw/review.json`. Your index, working tree and branches are not
touched. Resolved threads then leave `review.json`, so the next round starts
with open threads only, and are listed in its `rounds` entry:

```sh
git log --oneline refs/rvw/rounds                    # one commit per round
git show refs/rvw/rounds:.rvw/review.json            # the review as submitted
git diff refs/rvw/rounds~1 refs/rvw/rounds -- docs/  # what changed between rounds
```

Delete the ref (`git update-ref -d refs/rvw/rounds`) to drop the history. When
the snapshot fails, the submit still goes through and resolved threads stay.

## Development

```sh
make build      # bin/rvw
make test       # go test -race ./...
make lint       # golangci-lint run
make snapshot   # goreleaser release --snapshot --clean
```

CI runs tests on Linux, macOS and Windows, golangci-lint, and a GoReleaser
snapshot build. Pushing a `v*` tag publishes a GitHub release with binaries for
Linux, macOS and Windows (amd64/arm64) and checksums:

```sh
git tag v0.1.0 && git push origin v0.1.0
```

## License

[Apache License 2.0](LICENSE)
