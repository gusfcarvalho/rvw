package worddiff

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

// rewriteHunk builds a hunk in which every old line was removed and every
// new line added, the way git reports a rewritten passage.
func rewriteHunk(t *testing.T, oldFile, newFile string) *diff.Hunk {
	t.Helper()
	read := func(p string) []string {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}
	h := &diff.Hunk{}
	for i, l := range read(oldFile) {
		h.Lines = append(h.Lines, &diff.Line{Kind: diff.Removed, Content: l, OldNo: 100 + i})
	}
	for i, l := range read(newFile) {
		h.Lines = append(h.Lines, &diff.Line{Kind: diff.Added, Content: l, NewNo: 50 + i})
	}
	return h
}

// dump renders a hunk like a unified diff, for test failure messages.
func dump(h *diff.Hunk) string {
	var b strings.Builder
	for _, l := range h.Lines {
		mark := ""
		if l.Unrelated {
			mark = "  (unrelated)"
		}
		fmt.Fprintf(&b, "%s%s%s\n", l.Kind.Prefix(), l.Content, mark)
	}
	return b.String()
}

// followedBy reports whether the removed line old is directly followed by
// the added line new.
func followedBy(h *diff.Hunk, old, new string) bool {
	for i := 0; i+1 < len(h.Lines); i++ {
		a, b := h.Lines[i], h.Lines[i+1]
		if a.Kind == diff.Removed && a.Content == old && b.Kind == diff.Added && b.Content == new {
			return true
		}
	}
	return false
}

func TestRealignRewrittenSection(t *testing.T) {
	h := rewriteHunk(t, "testdata/threats_old.md", "testdata/threats_new.md")
	Realign(h)
	pairs := [][2]string{
		{"### T1: Man-in-the-Middle Attack on gRPC Communication", "### T1: Man-in-the-middle on core ⇄ provider traffic"},
		{"**Mitigation:**", "**Mitigations:**"},
		{"- ✅ Mutual authentication prevents impersonation", "- ✅ Mutual authentication prevents impersonation of either side."},
		{"**Residual Risk:** Low (with proper NetworkPolicy configuration)", "**Residual risk:** Low, with NetworkPolicies in place."},
		{"### T2: Certificate Authority Compromise", "### T2: CA compromise"},
		{"**Residual Risk:** Medium (depends on cluster hardening)", "**Residual risk:** Medium, depending on cluster hardening."},
	}
	for _, p := range pairs {
		if !followedBy(h, p[0], p[1]) {
			t.Errorf("%q should be followed by %q", p[0], p[1])
		}
	}
	var context, unrelated int
	oldNo, newNo := 0, 0
	for _, l := range h.Lines {
		switch {
		case l.Kind == diff.Context:
			context++
		case l.Unrelated:
			unrelated++
		}
		// Each side keeps its order.
		if l.OldNo != 0 {
			if l.OldNo < oldNo {
				t.Fatalf("old lines out of order at %d", l.OldNo)
			}
			oldNo = l.OldNo
		}
		if l.NewNo != 0 {
			if l.NewNo < newNo {
				t.Fatalf("new lines out of order at %d", l.NewNo)
			}
			newNo = l.NewNo
		}
	}
	if context < 5 {
		t.Errorf("blank lines on both sides should become context, got %d context lines", context)
	}
	// T3 was dropped: its lines have no counterpart.
	for _, l := range h.Lines {
		if strings.HasPrefix(l.Content, "### T3") && !l.Unrelated {
			t.Errorf("T3 heading should be unrelated")
		}
	}
	if t.Failed() || os.Getenv("RVW_DUMP") != "" {
		t.Log("\n" + dump(h))
	}
}

func TestRealignKeepsPureBlocks(t *testing.T) {
	h := &diff.Hunk{Lines: []*diff.Line{
		{Kind: diff.Context, Content: "a", OldNo: 1, NewNo: 1},
		{Kind: diff.Removed, Content: "gone", OldNo: 2},
		{Kind: diff.Removed, Content: "also gone", OldNo: 3},
		{Kind: diff.Context, Content: "b", OldNo: 4, NewNo: 2},
	}}
	Realign(h)
	if len(h.Lines) != 4 || h.Lines[1].Unrelated {
		t.Fatalf("pure deletions must stay as they are:\n%s", dump(h))
	}
}

func TestRealignNewlineAtEOFIsNotContext(t *testing.T) {
	h := &diff.Hunk{Lines: []*diff.Line{
		{Kind: diff.Removed, Content: "end", OldNo: 9, NoNewline: true},
		{Kind: diff.Added, Content: "end", NewNo: 9},
	}}
	Realign(h)
	if len(h.Lines) != 2 || h.Lines[0].Kind != diff.Removed {
		t.Fatalf("a newline change must stay a change:\n%s", dump(h))
	}
}

func TestUnrelatedRun(t *testing.T) {
	h := &diff.Hunk{}
	for i, u := range []bool{false, true, true, true, false, true} {
		h.Lines = append(h.Lines, &diff.Line{Kind: diff.Removed, Unrelated: u, OldNo: i + 1})
	}
	if end, ok := h.UnrelatedRun(1); !ok || end != 4 {
		t.Errorf("UnrelatedRun(1) = %d, %v", end, ok)
	}
	if _, ok := h.UnrelatedRun(2); ok {
		t.Error("a run starts at its first line only")
	}
	if _, ok := h.UnrelatedRun(5); ok {
		t.Error("a single line is not worth folding")
	}
}

func BenchmarkRealignLargeRewrite(b *testing.B) {
	var h diff.Hunk
	for i := range 1500 {
		h.Lines = append(h.Lines, &diff.Line{Kind: diff.Removed, OldNo: i + 1,
			Content: fmt.Sprintf("- item %d: the attacker intercepts traffic between component %d and provider", i, i%37)})
	}
	for i := range 1500 {
		h.Lines = append(h.Lines, &diff.Line{Kind: diff.Added, NewNo: i + 1,
			Content: fmt.Sprintf("- item %d: an attacker intercepts requests between part %d and the provider", i, i%41)})
	}
	for b.Loop() {
		hc := diff.Hunk{Lines: make([]*diff.Line, len(h.Lines))}
		for i, l := range h.Lines {
			c := *l
			hc.Lines[i] = &c
		}
		Realign(&hc)
	}
}

// TestRealignIgnoresStrayAnchors reproduces how git cut a rewritten document:
// lone blank lines kept as context split the hunk so that every old section
// faced one added line and every new section faced one removed line.
func TestRealignIgnoresStrayAnchors(t *testing.T) {
	read := func(p string) []string {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}
	oldLines, newLines := read("testdata/threats_old.md"), read("testdata/threats_new.md")
	h := &diff.Hunk{}
	o, n := 1, 1
	add := func(kind diff.LineKind, content string) {
		l := &diff.Line{Kind: kind, Content: content}
		if kind != diff.Added {
			l.OldNo = o
			o++
		}
		if kind != diff.Removed {
			l.NewNo = n
			n++
		}
		h.Lines = append(h.Lines, l)
	}
	add(diff.Removed, "## Threat Analysis")
	add(diff.Added, "## Threat model")
	add(diff.Context, "")
	for _, l := range oldLines {
		add(diff.Removed, l)
	}
	add(diff.Added, "Intro.")
	add(diff.Context, "")
	add(diff.Removed, "old outro")
	for _, l := range newLines {
		add(diff.Added, l)
	}
	add(diff.Context, "")
	add(diff.Context, "## Appendix")
	add(diff.Context, "Unchanged text.")

	Realign(h)
	for _, p := range [][2]string{
		{"### T1: Man-in-the-Middle Attack on gRPC Communication", "### T1: Man-in-the-middle on core ⇄ provider traffic"},
		{"### T2: Certificate Authority Compromise", "### T2: CA compromise"},
	} {
		if !followedBy(h, p[0], p[1]) {
			t.Errorf("%q should be followed by %q", p[0], p[1])
		}
	}
	// The solid context at the end stays put.
	if last := h.Lines[len(h.Lines)-1]; last.Kind != diff.Context || last.Content != "Unchanged text." {
		t.Errorf("trailing context moved: %+v", last)
	}
	if t.Failed() || os.Getenv("RVW_DUMP") != "" {
		t.Log("\n" + dump(h))
	}
}

func TestRealignKeepsSolidContext(t *testing.T) {
	// A code hunk: changes separated by runs of real context stay as git
	// reported them.
	h := &diff.Hunk{Lines: []*diff.Line{
		{Kind: diff.Context, Content: "func a() {", OldNo: 1, NewNo: 1},
		{Kind: diff.Removed, Content: "\treturn 1", OldNo: 2},
		{Kind: diff.Added, Content: "\treturn 2", NewNo: 2},
		{Kind: diff.Context, Content: "}", OldNo: 3, NewNo: 3},
		{Kind: diff.Context, Content: "func b() {", OldNo: 4, NewNo: 4},
		{Kind: diff.Removed, Content: "\treturn 3", OldNo: 5},
		{Kind: diff.Added, Content: "\treturn 4", NewNo: 5},
		{Kind: diff.Context, Content: "}", OldNo: 6, NewNo: 6},
	}}
	Realign(h)
	var got []string
	for _, l := range h.Lines {
		got = append(got, l.Kind.Prefix()+l.Content)
	}
	want := []string{" func a() {", "-\treturn 1", "+\treturn 2", " }", " func b() {", "-\treturn 3", "+\treturn 4", " }"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
