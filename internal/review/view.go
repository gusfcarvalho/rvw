package review

import "time"

// ViewState is the viewer state stored in a snapshot, so a review can be
// reopened, or shown to someone else, exactly as it looked on screen.
type ViewState struct {
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Theme     string  `json:"theme,omitempty"`
	NoPretty  bool    `json:"no_pretty,omitempty"`
	Wrap      bool    `json:"wrap"`
	XOffset   int     `json:"x_offset,omitempty"`
	Top       int     `json:"top"`
	Cursor    *Anchor `json:"cursor,omitempty"`
	Selection *Anchor `json:"selection,omitempty"`
	// Collapsed lists the folded files.
	Collapsed []string `json:"collapsed,omitempty"`
	// AllRemoved shows every unrelated removed line; Expanded lists the runs
	// of them unfolded one by one.
	AllRemoved bool `json:"all_removed,omitempty"`
	// AllFiles shows every file at once instead of one file at a time.
	AllFiles bool      `json:"all_files,omitempty"`
	Expanded []*Anchor `json:"expanded,omitempty"`
	// Overlay is the open dialog: help, files, comments, submit, quit or
	// delete.
	Overlay   string        `json:"overlay,omitempty"`
	HelpTop   int           `json:"help_top,omitempty"`
	Filter    string        `json:"filter,omitempty"`
	ListIndex int           `json:"list_index,omitempty"`
	Target    string        `json:"target,omitempty"`
	Summary   *SummaryState `json:"summary,omitempty"`
	Editor    *EditorState  `json:"editor,omitempty"`
	Submit    *SubmitState  `json:"submit,omitempty"`
	Status    string        `json:"status,omitempty"`
	// Terminal records the environment the snapshot was taken in (TERM,
	// COLORTERM, color profile, ...), which matters for rendering issues.
	Terminal map[string]string `json:"terminal,omitempty"`
	Version  string            `json:"rvw_version,omitempty"`
	SavedAt  time.Time         `json:"saved_at"`
}

// Anchor identifies a diff line (or a file header when Side is "file").
type Anchor struct {
	File string `json:"file"`
	Side Side   `json:"side"`
	Line int    `json:"line,omitempty"`
}

// EditorState is an in-progress comment.
type EditorState struct {
	// Mode is "new", "reply" or "edit".
	Mode    string  `json:"mode"`
	Comment string  `json:"comment,omitempty"`
	Message int     `json:"message,omitempty"`
	Kind    Kind    `json:"kind"`
	Start   *Anchor `json:"start,omitempty"`
	Anchor  *Anchor `json:"anchor"`
	Text    string  `json:"text"`
}

// SubmitState is an open submit dialog.
type SubmitState struct {
	Verdict Verdict `json:"verdict"`
	Text    string  `json:"text"`
}

// Find returns the comment with the given id, or nil.
func (r *Review) Find(id string) *Comment {
	for _, c := range r.Comments {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// SummaryState identifies a selected card and, optionally, a change within
// one message. Message is a thread index, not a reply number.
type SummaryState struct {
	Comment string `json:"comment"`
	Offset  int    `json:"offset,omitempty"`
	Detail  bool   `json:"detail,omitempty"`
	Inline  bool   `json:"inline,omitempty"`
	Thread  bool   `json:"thread,omitempty"`
	Message int    `json:"message,omitempty"`
	Block   int    `json:"block,omitempty"`
	Top     int    `json:"top,omitempty"`
}
