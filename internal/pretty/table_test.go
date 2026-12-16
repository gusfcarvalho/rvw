package pretty

import (
	"slices"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

func TestMarkdownTable(t *testing.T) {
	f := diff.Parse("--- /dev/null\n+++ b/docs.md\n@@ -0,0 +1,5 @@\n+Name | Status | Count\n+:--- | :----: | ----:\n+|a \\| b| `a|b` | 42 |\n+| 東京 | |\n+After the table\n")[0]
	lines := f.Hunks[0].Lines
	format := Format(f, nil)
	header := format[lines[0]].Table
	if !header.Top || !header.Header || !slices.Equal(header.Align, []Alignment{Left, Center, Right}) || !slices.Equal(header.Widths, []int{5, 6, 5}) {
		t.Fatalf("header %+v", header)
	}
	if !format[lines[1]].Table.Divider || !format[lines[3]].Table.Bottom {
		t.Fatal("missing divider or bottom border")
	}
	row := format[lines[2]].Table
	if len(row.Cells) != 3 {
		t.Fatalf("pipes split a cell: %+v", row.Cells)
	}
	c := row.Cells[1]
	if got := lines[2].Content[c.Start:c.End]; got != "`a|b`" {
		t.Fatal(got)
	}
	if p := format[lines[4]]; p != nil && p.Table != nil {
		t.Fatal("table consumed following prose")
	}
}

func TestMarkdownTableExclusions(t *testing.T) {
	for _, patch := range []string{
		"--- /dev/null\n+++ b/doc.md\n@@ -0,0 +1,4 @@\n+```markdown\n+Name | Value\n+--- | ---\n+```\n",
		"--- /dev/null\n+++ b/doc.md\n@@ -0,0 +1,3 @@\n+Name | Value\n+--- | --- | ---\n+extra | data\n",
		"--- /dev/null\n+++ b/doc.md\n@@ -0,0 +1,2 @@\n+Name | Value\n+some | prose\n",
		"--- /dev/null\n+++ b/doc.txt\n@@ -0,0 +1,2 @@\n+Name | Value\n+--- | ---\n",
	} {
		f := diff.Parse(patch)[0]
		for l, p := range Format(f, nil) {
			if p.Table != nil {
				t.Fatalf("false table on %q", l.Content)
			}
		}
	}
}

func TestTableInPartialHunk(t *testing.T) {
	f := diff.Parse("diff --git a/doc.md b/doc.md\nindex abcdef1..abcdef2 100644\n--- a/doc.md\n+++ b/doc.md\n@@ -4 +4 @@\n-| old value | 4 |\n+| new | 127 |\n")[0]
	format := Format(f, func(string) []byte { return []byte("Name | Count\n--- | ---:\nhello | 1\n| old value | 4 |\n") })
	if len(format) != 2 {
		t.Fatalf("wanted only patch rows, got %d", len(format))
	}
	for i, l := range f.Hunks[0].Lines {
		row := format[l].Table
		if row.Top != (i == 0) || row.Bottom != (i == 1) || !slices.Equal(row.Widths, []int{9, 3}) || row.Align[1] != Right {
			t.Fatalf("row %d %+v", i, row)
		}
	}
}
