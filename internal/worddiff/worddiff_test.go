package worddiff

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

func changed(segs []diff.Segment) []string {
	var out []string
	for _, s := range segs {
		if s.Changed {
			out = append(out, s.Text)
		}
	}
	return out
}

func joined(segs []diff.Segment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

func TestTokenize(t *testing.T) {
	got := Tokenize("foo_bar(x,  y) == 42")
	want := []string{"foo_bar", "(", "x", ",", "  ", "y", ")", " ", "=", "=", " ", "42"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tokenize = %q, want %q", got, want)
	}
}

func TestCompareInsertion(t *testing.T) {
	old := "| every generator spec type | `!has(self.providerConfig) \\|\\| (<no inline field is set>)`, with the kind's inline fields listed | inline fields must be empty when `providerConfig` is set |"
	inserted := "; a field with a schema default counts as unset while it equals that default ([VALIDATION.md](./VALIDATION.md) G2)"
	cur := strings.Replace(old, "listed |", "listed"+inserted+" |", 1)

	r := Compare(old, cur)
	if joined(r.Old) != old || joined(r.New) != cur {
		t.Fatal("segments do not reassemble the input lines")
	}
	if got := changed(r.Old); len(got) != 0 {
		t.Errorf("old line changes = %q, want none", got)
	}
	if got, want := changed(r.New), []string{inserted}; !reflect.DeepEqual(got, want) {
		t.Errorf("new line changes = %q, want %q", got, want)
	}
	if r.Similarity < 0.7 {
		t.Errorf("similarity = %v, want high", r.Similarity)
	}
}

func TestCompareReplacementMergesSmallEqualities(t *testing.T) {
	r := Compare("return foo(a, b)", "return bar(c, d)")
	if got, want := changed(r.Old), []string{"foo", "a", "b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("old changes = %q, want %q", got, want)
	}
	if got, want := changed(r.New), []string{"bar", "c", "d"}; !reflect.DeepEqual(got, want) {
		t.Errorf("new changes = %q, want %q", got, want)
	}

	// Words separated only by whitespace collapse into a single run.
	r = Compare("x := one two three", "x := uno dos tres")
	if got, want := changed(r.New), []string{"uno dos tres"}; !reflect.DeepEqual(got, want) {
		t.Errorf("new changes = %q, want %q", got, want)
	}
}

func TestCompareWordChange(t *testing.T) {
	r := Compare("the quick brown fox jumps", "the quick red fox jumps")
	if got := changed(r.Old); !reflect.DeepEqual(got, []string{"brown"}) {
		t.Errorf("old changes = %q", got)
	}
	if got := changed(r.New); !reflect.DeepEqual(got, []string{"red"}) {
		t.Errorf("new changes = %q", got)
	}
}

func TestAnnotateHunkPairsSimilarLines(t *testing.T) {
	h := &diff.Hunk{Lines: []*diff.Line{
		{Kind: diff.Removed, Content: "alpha := computeAlpha(x)"},
		{Kind: diff.Removed, Content: "beta := computeBeta(y)"},
		{Kind: diff.Added, Content: "// a totally unrelated comment line here"},
		{Kind: diff.Added, Content: "beta := computeBeta(y, z)"},
	}}
	AnnotateHunk(h)
	if h.Lines[0].Segments != nil {
		t.Errorf("alpha line should stay unpaired, got %v", h.Lines[0].Segments)
	}
	if h.Lines[2].Segments != nil {
		t.Errorf("comment line should stay unpaired, got %v", h.Lines[2].Segments)
	}
	if got := changed(h.Lines[3].Segments); !reflect.DeepEqual(got, []string{", z"}) {
		t.Errorf("beta new changes = %q, want [\", z\"]", got)
	}
}

func TestDissimilarLinesAreNotHighlighted(t *testing.T) {
	h := &diff.Hunk{Lines: []*diff.Line{
		{Kind: diff.Removed, Content: "import os"},
		{Kind: diff.Added, Content: "func main() { fmt.Println(42) }"},
	}}
	AnnotateHunk(h)
	if h.Lines[0].Segments != nil || h.Lines[1].Segments != nil {
		t.Fatalf("expected no word highlighting for unrelated lines")
	}
}
