package diff

import (
	"maps"
	"slices"
	"testing"
)

func hunkOf(t *testing.T, block string) *Hunk {
	t.Helper()
	files := ParseBlock(block, "f")
	if len(files) != 1 {
		t.Fatalf("parse %q", block)
	}
	return files[0].Hunks[0]
}

func keys(m map[int]bool) []int { return slices.Sorted(maps.Keys(m)) }

func TestLocate(t *testing.T) {
	current := []string{"p1", "p2 +c2 +c4", "p3 +c3", "x", "end", "x", "tail"}
	cases := []struct {
		name, block string
		lines, gaps []int
		ok          bool
	}{
		{"exact", "@@ -1,3 +1,3 @@\n p1\n-p2 +c2\n+p2 +c2 +c4\n p3 +c3\n", []int{2}, []int{2}, true},
		// Another reply changed the trailing context since.
		{"context changed", "@@ -1,3 +1,3 @@\n p1\n-p2 +c2\n+p2 +c2 +c4\n p3\n", []int{2}, []int{2}, true},
		{"superseded", "@@ -1,3 +1,3 @@\n p1\n-p2\n+p2 +c2\n p3\n", nil, nil, false},
		{"deletion", "@@ -4,3 +4,2 @@\n x\n-gone\n end\n", nil, []int{5}, true},
		// Equal matches go to the one nearest the hunk's line numbers.
		{"nearest", "@@ -6,1 +6,2 @@\n+x\n tail\n", []int{6}, nil, true},
		{"nothing to find", "@@ -1,1 +0,0 @@\n-p1\n", nil, nil, false},
	}
	for _, c := range cases {
		r, ok := Locate(hunkOf(t, c.block), current)
		if ok != c.ok || !slices.Equal(keys(r.Lines), c.lines) || !slices.Equal(keys(r.Gaps), c.gaps) {
			t.Errorf("%s: %v lines %v gaps %v", c.name, ok, keys(r.Lines), keys(r.Gaps))
		}
	}
}

func TestRegionPick(t *testing.T) {
	f := Parse("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,6 +1,4 @@\n a\n-b\n+B\n c\n-d\n e\n-f\n")[0]
	picked := func(r Region) []string {
		var out []string
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if r.Pick(f)[l] {
					out = append(out, l.Kind.Prefix()+l.Content)
				}
			}
		}
		return out
	}
	for _, c := range []struct {
		r    Region
		want []string
	}{
		// A rewritten line takes the line it replaced along.
		{Region{Lines: map[int]bool{2: true}}, []string{"-b", "+B"}},
		{Region{Gaps: map[int]bool{4: true}}, []string{"-d"}},
		// A gap at the end of the file.
		{Region{Gaps: map[int]bool{5: true}}, []string{"-f"}},
		{Region{Lines: map[int]bool{3: true}}, nil},
	} {
		if got := picked(c.r); !slices.Equal(got, c.want) {
			t.Errorf("%v: %q", c.r, got)
		}
	}

	all := func(*Line) bool { return true }
	r, ok := SelectRegion(f, all, []string{"a", "B", "c", "e"})
	if !ok || !slices.Equal(keys(r.Lines), []int{2}) || !slices.Equal(keys(r.Gaps), []int{2, 4, 5}) {
		t.Errorf("select: %v %v %v", ok, keys(r.Lines), keys(r.Gaps))
	}
	if _, ok := SelectRegion(f, all, []string{"a", "edited", "c", "e"}); ok {
		t.Error("selected lines that changed since")
	}
	if !r.Overlaps(Region{Gaps: map[int]bool{4: true}}) || r.Overlaps(Region{Lines: map[int]bool{3: true}}) {
		t.Error("overlaps")
	}
}
