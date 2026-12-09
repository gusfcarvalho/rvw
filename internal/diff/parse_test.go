package diff

import "testing"

const sample = `diff --git a/README.md b/README.md
index 3b18e51..a2c4f1e 100644
--- a/README.md
+++ b/README.md
@@ -1,4 +1,5 @@ intro
 # Title
-old line
+new line
+another
 context
\ No newline at end of file
@@ -10,2 +11,2 @@
-x
+y
 z
diff --git a/new.txt b/new.txt
new file mode 100644
index 0000000..e69de29
--- /dev/null
+++ b/new.txt
@@ -0,0 +1 @@
+hello
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
index e69de29..0000000
--- a/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
--- tricky removed line that looks like a header
diff --git a/old name.go b/new name.go
similarity index 90%
rename from old name.go
rename to new name.go
diff --git a/img.png b/img.png
index 1..2 100644
Binary files a/img.png and b/img.png differ
diff --git "a/t\303\251st.txt" "b/t\303\251st.txt"
old mode 100644
new mode 100755
`

func TestParse(t *testing.T) {
	files := Parse(sample)
	if len(files) != 6 {
		t.Fatalf("got %d files, want 6", len(files))
	}

	f := files[0]
	if f.Path() != "README.md" || f.Status != StatusModified {
		t.Errorf("file 0 = %q %s", f.Path(), f.Status)
	}
	if len(f.Hunks) != 2 || f.Added != 3 || f.Removed != 2 {
		t.Fatalf("file 0 hunks=%d +%d -%d", len(f.Hunks), f.Added, f.Removed)
	}
	h := f.Hunks[0]
	if h.Section != "intro" || len(h.Lines) != 5 {
		t.Errorf("hunk 0 section=%q lines=%d", h.Section, len(h.Lines))
	}
	if l := h.Lines[1]; l.Kind != Removed || l.OldNo != 2 || l.NewNo != 0 || l.Content != "old line" {
		t.Errorf("removed line = %+v", l)
	}
	if l := h.Lines[3]; l.Kind != Added || l.NewNo != 3 {
		t.Errorf("added line = %+v", l)
	}
	if l := h.Lines[4]; l.Kind != Context || l.OldNo != 3 || l.NewNo != 4 || !l.NoNewline {
		t.Errorf("context line = %+v", l)
	}
	if l := f.Hunks[1].Lines[1]; l.NewNo != 11 {
		t.Errorf("second hunk added line = %+v", l)
	}

	if f := files[1]; f.Status != StatusAdded || f.Path() != "new.txt" || f.OldPath != "" {
		t.Errorf("added file = %+v", f)
	}
	if f := files[2]; f.Status != StatusDeleted || f.Path() != "gone.txt" || f.Removed != 1 {
		t.Errorf("deleted file = %+v", f)
	} else if c := f.Hunks[0].Lines[0].Content; c != "-- tricky removed line that looks like a header" {
		t.Errorf("deleted content = %q", c)
	}
	if f := files[3]; f.Status != StatusRenamed || f.OldPath != "old name.go" || f.NewPath != "new name.go" || f.Similarity != 90 {
		t.Errorf("renamed file = %+v", f)
	}
	if f := files[4]; !f.Binary || f.Path() != "img.png" {
		t.Errorf("binary file = %+v", f)
	}
	if f := files[5]; f.Path() != "tést.txt" || f.NewMode != "100755" {
		t.Errorf("mode change file = %+v", f)
	}
}

func TestParsePlainUnifiedDiff(t *testing.T) {
	in := "--- a/x.txt\t2024-01-01 00:00:00\n+++ b/x.txt\t2024-01-02 00:00:00\n@@ -1 +1 @@\n-a\n+b\n--- y.txt\n+++ y.txt\n@@ -1 +1 @@\n-c\n+d\n"
	files := Parse(in)
	if len(files) != 2 {
		t.Fatalf("got %d files", len(files))
	}
	if files[0].Path() != "x.txt" || files[1].Path() != "y.txt" {
		t.Errorf("paths = %q, %q", files[0].Path(), files[1].Path())
	}
}

func TestParseCombined(t *testing.T) {
	in := "diff --cc file.go\nindex 1,2..3\n--- a/file.go\n+++ b/file.go\n@@@ -1,2 -1,2 +1,3 @@@\n  same\n- ours\n +theirs\n++both\n"
	files := Parse(in)
	if len(files) != 1 || !files[0].Unmerged {
		t.Fatalf("files = %+v", files)
	}
	lines := files[0].Hunks[0].Lines
	if len(lines) != 4 {
		t.Fatalf("got %d lines", len(lines))
	}
	if lines[1].Kind != Removed || lines[2].Kind != Added || lines[3].NewNo != 3 {
		t.Errorf("lines = %+v %+v %+v", lines[1], lines[2], lines[3])
	}
}

func TestSplitGitPaths(t *testing.T) {
	cases := []struct{ in, a, b string }{
		{"a/x b/x", "x", "x"},
		{"a/with b/space b/with b/space", "with b/space", "with b/space"},
		{"a/old b/new", "old", "new"},
		{`"a/q\"x" "b/q\"x"`, `q"x`, `q"x`},
	}
	for _, c := range cases {
		a, b := splitGitPaths(c.in)
		if a != c.a || b != c.b {
			t.Errorf("splitGitPaths(%q) = %q, %q; want %q, %q", c.in, a, b, c.a, c.b)
		}
	}
}
