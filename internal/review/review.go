// Package review holds review comments and persists them as JSON meant to be
// read (and answered) by an LLM or any other tool.
package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SchemaVersion is the version of the JSON document written by rvw.
const SchemaVersion = 1

// Instructions is embedded in every review file so a reader needs no other
// documentation to act on it.
const Instructions = `This is a code review produced with rvw on the output of "diff_command". ` +
	`Working tree reviews also include non-ignored untracked files as additions unless "no_untracked" is true. ` +
	`Each entry in "comments" targets a file of that diff. "side" is "new" for lines of the ` +
	`changed file (diff lines starting with "+" or " "), "old" for removed lines (starting ` +
	`with "-"), or "file" for comments about the whole file. "line" (and "start_line" for ` +
	`ranges) are 1-based line numbers on that side; "code" holds the exact diff lines the ` +
	`reviewer selected. "kind" is the reviewer's intent: "issue" must be fixed, "suggestion" ` +
	`proposes a change, "question" asks for clarification and expects an answer, "nit" is ` +
	`minor, "comment" is general feedback. "thread" is the conversation, oldest first. ` +
	`To answer, append a message with "role": "assistant", "author", "body" and an RFC 3339 ` +
	`"created_at" to that comment's thread. Keep other fields and statuses untouched. ` +
	`If you changed code, include "diffs" on that message, an array of unified diff strings. ` +
	`Include ALL and ONLY the edits made for this reply, relative to the files immediately ` +
	`before your edits. Use one small block per change, with --- a/path, +++ b/path, ` +
	`accurate @@ -old,count +new,count @@ headers and context, - and + lines. Include all ` +
	`affected files, even outside the original diff. Omit diffs for text-only replies. ` +
	`rvw finds each block's + and context lines in the current files to show, check and ` +
	`stage the change, so copy them exactly. When several comments change the same lines, ` +
	`describe each comment's own edit; rvw stages shared lines together. ` +
	`Comments with "status": "resolved" need no action; "outdated": true means the code no ` +
	`longer appears in the diff. "rounds" lists the submitted rounds: each "commit" is a Git ` +
	`snapshot of the working tree at that submit, with the review at .rvw/review.json, ` +
	`including resolved comments since removed from this file (listed in "archived"). ` +
	`When present, "patch" is the full diff the review was made ` +
	`on and "view" is the reviewer's screen state (cursor, open dialogs, terminal).`

// Status of the whole review.
type Status string

// Review statuses.
const (
	StatusInProgress Status = "in_progress"
	StatusSubmitted  Status = "submitted"
)

// Verdict is the reviewer's overall decision on submit.
type Verdict string

// Review verdicts.
const (
	VerdictComment        Verdict = "comment"
	VerdictApprove        Verdict = "approve"
	VerdictRequestChanges Verdict = "request_changes"
)

// Verdicts in the order they are offered when submitting.
var Verdicts = []Verdict{VerdictComment, VerdictRequestChanges, VerdictApprove}

// Label is a human readable form of the verdict.
func (v Verdict) Label() string {
	switch v {
	case VerdictApprove:
		return "approve"
	case VerdictRequestChanges:
		return "request changes"
	default:
		return "comment"
	}
}

// Side identifies which version of a file a comment points at.
type Side string

// Comment sides.
const (
	SideOld  Side = "old"
	SideNew  Side = "new"
	SideFile Side = "file"
)

// Kind is the intent of a comment.
type Kind string

// Comment kinds.
const (
	KindComment    Kind = "comment"
	KindQuestion   Kind = "question"
	KindIssue      Kind = "issue"
	KindSuggestion Kind = "suggestion"
	KindNit        Kind = "nit"
)

// Kinds in the order the editor cycles through them.
var Kinds = []Kind{KindComment, KindQuestion, KindIssue, KindSuggestion, KindNit}

// Next returns the kind following k in Kinds.
func (k Kind) Next() Kind {
	for i, x := range Kinds {
		if x == k {
			return Kinds[(i+1)%len(Kinds)]
		}
	}
	return Kinds[0]
}

// CommentStatus tracks a comment's lifecycle.
type CommentStatus string

// Comment statuses.
const (
	// CommentPending comments are drafts until the review is submitted.
	CommentPending   CommentStatus = "pending"
	CommentSubmitted CommentStatus = "submitted"
	CommentResolved  CommentStatus = "resolved"
)

// Roles of thread message authors.
const (
	RoleReviewer  = "reviewer"
	RoleAssistant = "assistant"
)

// Message is one entry of a comment thread.
type Message struct {
	Author    string    `json:"author"`
	Role      string    `json:"role"`
	Body      string    `json:"body"`
	Diffs     []string  `json:"diffs,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// Comment is a thread anchored to a line (or range, or whole file) of the diff.
type Comment struct {
	ID        string        `json:"id"`
	File      string        `json:"file"`
	OldFile   string        `json:"old_file,omitempty"`
	Side      Side          `json:"side"`
	Line      int           `json:"line,omitempty"`
	StartSide Side          `json:"start_side,omitempty"`
	StartLine int           `json:"start_line,omitempty"`
	Kind      Kind          `json:"kind"`
	Status    CommentStatus `json:"status"`
	Outdated  bool          `json:"outdated,omitempty"`
	Hunk      string        `json:"hunk,omitempty"`
	// Code holds the selected diff lines, each prefixed with "+", "-" or " ".
	Code      []string  `json:"code,omitempty"`
	Thread    []Message `json:"thread"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IsRange reports whether the comment spans several lines.
func (c *Comment) IsRange() bool {
	return c.StartLine != 0 && (c.StartLine != c.Line || c.StartSide != c.Side)
}

// Location renders the comment target as "path:line" style text.
func (c *Comment) Location() string {
	switch {
	case c.Side == SideFile:
		return c.File
	case c.IsRange():
		return fmt.Sprintf("%s:%s", c.File, c.LineRange())
	default:
		return fmt.Sprintf("%s:%d", c.File, c.Line)
	}
}

// LineRange renders the commented lines: "42", "40-42", or "-40..+42" when
// the range starts on removed lines and ends on the new side.
func (c *Comment) LineRange() string {
	switch {
	case !c.IsRange():
		return fmt.Sprint(c.Line)
	case c.StartSide == c.Side:
		return fmt.Sprintf("%d-%d", c.StartLine, c.Line)
	default:
		return fmt.Sprintf("%s%d..%s%d", sideSign(c.StartSide), c.StartLine, sideSign(c.Side), c.Line)
	}
}

func sideSign(s Side) string {
	if s == SideOld {
		return "-"
	}
	return "+"
}

// AnchorText is the content of the last commented line (without prefix).
func (c *Comment) AnchorText() (string, bool) {
	if len(c.Code) == 0 {
		return "", false
	}
	l := c.Code[len(c.Code)-1]
	if l == "" {
		return "", true
	}
	return l[1:], true
}

// Review is the persisted review document.
type Review struct {
	Schema       int        `json:"schema_version"`
	Tool         string     `json:"tool"`
	Instructions string     `json:"instructions"`
	Repository   string     `json:"repository,omitempty"`
	Branch       string     `json:"branch,omitempty"`
	HeadCommit   string     `json:"head_commit,omitempty"`
	DiffArgs     []string   `json:"diff_args"`
	DiffCommand  string     `json:"diff_command"`
	NoUntracked  bool       `json:"no_untracked,omitempty"`
	Reviewer     string     `json:"reviewer"`
	Status       Status     `json:"status"`
	Verdict      Verdict    `json:"verdict,omitempty"`
	Summary      string     `json:"summary,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	SubmittedAt  *time.Time `json:"submitted_at,omitempty"`
	ViewedFiles  []string   `json:"viewed_files,omitempty"`
	Comments     []*Comment `json:"comments"`
	// Rounds are the snapshots taken at each submit, oldest first.
	Rounds []Round `json:"rounds,omitempty"`
	// Patch is the diff the review was made on. It is set in self-contained
	// review files (snapshots, exports, reviews of a diff read from stdin);
	// opening such a file shows this diff instead of running git diff.
	Patch string `json:"patch,omitempty"`
	// View is the viewer state saved with a snapshot.
	View *ViewState `json:"view,omitempty"`
}

// Round is a submitted round, snapshotted in Git.
type Round struct {
	Number      int       `json:"number"`
	Commit      string    `json:"commit"`
	SubmittedAt time.Time `json:"submitted_at"`
	// Archived lists the resolved comments moved into the snapshot.
	Archived []string `json:"archived,omitempty"`
}

// New creates an empty review.
func New(reviewer string, now time.Time) *Review {
	return &Review{
		Schema:    SchemaVersion,
		Tool:      "rvw",
		Reviewer:  reviewer,
		Status:    StatusInProgress,
		CreatedAt: now,
		UpdatedAt: now,
		Comments:  []*Comment{},
	}
}

// NextID returns an unused comment id ("c1", "c2", ...), never one of an
// archived comment.
func (r *Review) NextID() string {
	n := 0
	use := func(id string) {
		if v, err := strconv.Atoi(strings.TrimPrefix(id, "c")); err == nil && v > n {
			n = v
		}
	}
	for _, c := range r.Comments {
		use(c.ID)
	}
	for _, round := range r.Rounds {
		for _, id := range round.Archived {
			use(id)
		}
	}
	return "c" + strconv.Itoa(n+1)
}

// Archive removes the resolved comments and records them in a new round
// snapshotted as commit. It returns the round.
func (r *Review) Archive(commit string, now time.Time) Round {
	round := Round{Number: len(r.Rounds) + 1, Commit: commit, SubmittedAt: now}
	kept := r.Comments[:0]
	for _, c := range r.Comments {
		if c.Status == CommentResolved {
			round.Archived = append(round.Archived, c.ID)
		} else {
			kept = append(kept, c)
		}
	}
	clear(r.Comments[len(kept):])
	r.Comments = kept
	r.Rounds = append(r.Rounds, round)
	return round
}

// Encode renders the review as saved.
func (r *Review) Encode() ([]byte, error) {
	r.Schema = SchemaVersion
	r.Tool = "rvw"
	r.Instructions = Instructions
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Pending returns the comments not yet submitted.
func (r *Review) Pending() []*Comment {
	var out []*Comment
	for _, c := range r.Comments {
		if c.Status == CommentPending {
			out = append(out, c)
		}
	}
	return out
}

// Delete removes a comment by id.
func (r *Review) Delete(id string) {
	for i, c := range r.Comments {
		if c.ID == id {
			r.Comments = append(r.Comments[:i], r.Comments[i+1:]...)
			return
		}
	}
}

// Touch records a modification, reopening a submitted review when it has
// pending comments again.
func (r *Review) Touch(now time.Time) {
	r.UpdatedAt = now
	if len(r.Pending()) > 0 {
		r.Status = StatusInProgress
	}
}

// Submit confirms every pending comment and marks the review submitted.
func (r *Review) Submit(verdict Verdict, summary string, now time.Time) {
	for _, c := range r.Comments {
		if c.Status == CommentPending {
			c.Status = CommentSubmitted
			c.UpdatedAt = now
		}
	}
	r.Verdict = verdict
	r.Summary = strings.TrimSpace(summary)
	r.Status = StatusSubmitted
	r.SubmittedAt = &now
	r.UpdatedAt = now
}

// IsViewed reports whether the reviewer marked the file as viewed.
func (r *Review) IsViewed(path string) bool {
	return slices.Contains(r.ViewedFiles, path)
}

// SetViewed marks or unmarks a file as viewed.
func (r *Review) SetViewed(path string, viewed bool) {
	out := r.ViewedFiles[:0]
	for _, p := range r.ViewedFiles {
		if p != path {
			out = append(out, p)
		}
	}
	if viewed {
		out = append(out, path)
	}
	r.ViewedFiles = out
}

// DefaultPath is where a repository's review is stored by default.
func DefaultPath(root string) string {
	return filepath.Join(root, ".rvw", "review.json")
}

// Load reads a review file. It returns (nil, nil) when the file does not exist.
func Load(path string) (*Review, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return r, nil
}

// Decode parses a review document, such as one archived in a snapshot.
func Decode(data []byte) (*Review, error) {
	var r Review
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.Comments == nil {
		r.Comments = []*Comment{}
	}
	return &r, nil
}

// EnsureDir creates the review directory and keeps new .rvw directories
// out of Git, including when a diagram is the first file saved there.
func EnsureDir(dir string) error {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if filepath.Base(dir) == ".rvw" {
			_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
		}
	}
	return nil
}

// Save writes the review atomically.
func Save(path string, r *Review) error {
	dir := filepath.Dir(path)
	if err := EnsureDir(dir); err != nil {
		return err
	}
	data, err := r.Encode()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".review-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
