package diff

import (
	"strings"
	"testing"
)

func pickContent(take, done string) func(*Line) Pick {
	return func(l *Line) Pick {
		switch {
		case strings.Contains(take, "<"+l.Content+">"):
			return Take
		case strings.Contains(done, "<"+l.Content+">"):
			return Done
		}
		return Skip
	}
}

func TestPatch(t *testing.T) {
	f := Parse(`diff --git a/f b/f
--- a/f
+++ b/f
@@ -1,4 +1,4 @@
 one
-two
-three
+TWO
+THREE
 four
@@ -10,2 +10,3 @@
 ten
+added
 eleven
`)[0]
	cases := []struct {
		take, done, want string
		n                int
	}{
		{"<two><TWO>", "", "@@ -1,4 +1,4 @@\n one\n-two\n three\n+TWO\n four\n", 2},
		// Later hunks move by the lines staged before them.
		{"<added>", "<two><TWO>", "@@ -10,2 +10,3 @@\n ten\n+added\n eleven\n", 1},
		{"<added>", "<three>", "@@ -9,2 +9,3 @@\n ten\n+added\n eleven\n", 1},
		{"<three><THREE><added>", "<two><TWO>", "@@ -1,4 +1,4 @@\n one\n-three\n TWO\n+THREE\n four\n@@ -10,2 +10,3 @@\n ten\n+added\n eleven\n", 3},
		{"<two>", "", "@@ -1,4 +1,3 @@\n one\n-two\n three\n four\n", 1},
		{"<one>", "", "", 0},
	}
	for _, c := range cases {
		got, n, err := Patch(f, pickContent(c.take, c.done))
		if err != nil || n != c.n {
			t.Fatalf("%s: %d %v", c.take, n, err)
		}
		if c.want != "" {
			c.want = "diff --git a/f b/f\n--- a/f\n+++ b/f\n" + c.want
		}
		if got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.take, got, c.want)
		}
	}
}

func TestPatchCreateDelete(t *testing.T) {
	created := Parse("diff --git a/n b/n\nnew file mode 100755\n--- /dev/null\n+++ b/n\n@@ -0,0 +1,2 @@\n+a\n+b\n\\ No newline at end of file\n")[0]
	got, _, _ := Patch(created, pickContent("<b>", ""))
	if want := "diff --git a/n b/n\nnew file mode 100755\n--- /dev/null\n+++ b/n\n@@ -0,0 +1,1 @@\n+b\n\\ No newline at end of file\n"; got != want {
		t.Errorf("create:\n%s", got)
	}
	// Once part of it is staged the file exists in the index.
	got, _, _ = Patch(created, pickContent("<a>", "<b>"))
	if want := "diff --git a/n b/n\n--- a/n\n+++ b/n\n@@ -1,1 +1,2 @@\n+a\n b\n\\ No newline at end of file\n"; got != want {
		t.Errorf("create rest:\n%s", got)
	}

	deleted := Parse("diff --git a/d b/d\ndeleted file mode 100644\n--- a/d\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-a\n-b\n")[0]
	got, _, _ = Patch(deleted, pickContent("<a>", ""))
	if want := "diff --git a/d b/d\n--- a/d\n+++ b/d\n@@ -1,2 +1,1 @@\n-a\n b\n"; got != want {
		t.Errorf("delete part:\n%s", got)
	}
	got, _, _ = Patch(deleted, pickContent("<b>", "<a>"))
	if want := "diff --git a/d b/d\ndeleted file mode 100644\n--- a/d\n+++ /dev/null\n@@ -1,1 +0,0 @@\n-b\n"; got != want {
		t.Errorf("delete rest:\n%s", got)
	}

	renamed := Parse("diff --git a/x b/y\nsimilarity index 90%\nrename from x\nrename to y\n--- a/x\n+++ b/y\n@@ -1 +1 @@\n-a\n+b\n")[0]
	if _, _, err := Patch(renamed, pickContent("<a><b>", "")); err == nil {
		t.Error("staged part of a rename")
	}
}

func TestPatchPaths(t *testing.T) {
	for name, want := range map[string]string{
		"a b":         "diff --git a/a b b/a b\n--- a/a b\t\n+++ b/a b\t\n",
		`q"\t` + "\t": `diff --git "a/q\"\\t\t" "b/q\"\\t\t"` + "\n" + `--- "a/q\"\\t\t"` + "\n" + `+++ "b/q\"\\t\t"` + "\n",
		"café":        "diff --git a/café b/café\n--- a/café\n+++ b/café\n",
	} {
		f := &File{OldPath: name, NewPath: name, Status: StatusModified, Hunks: []*Hunk{{OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 1, Lines: []*Line{{Kind: Removed, Content: "x"}, {Kind: Added, Content: "y"}}}}}
		got, _, _ := Patch(f, func(*Line) Pick { return Take })
		if !strings.HasPrefix(got, want) {
			t.Errorf("%q:\n%s", name, got)
		}
	}
}
