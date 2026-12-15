package diff

import "testing"

func TestParseBlock(t *testing.T) {
	const block = "--- a/a.go\n+++ b/a.go\n@@ -7 +7 @@\n-before\n+after\n"
	files := ParseBlock(block+"--- a/b.go\n+++ /dev/null\n@@ -5 +4,0 @@\n-deleted\n", "fallback")
	if len(files) != 2 || files[1].Path() != "b.go" || files[0].Hunks[0].Lines[1].NewNo != 7 {
		t.Fatalf("bad multi-file block: %+v", files)
	}
	if got := ParseBlock("@@ -5 +5 @@\n-a\n+b", "original"); len(got) != 1 || got[0].Path() != "original" {
		t.Fatalf("missing inherited path: %+v", got)
	}
	for _, bad := range []string{"-a\n+b", block + "+extra", block + "@@ -3 +3 @@\n-missing", block + "@@ broken @@\n+more"} {
		if got := ParseBlock(bad, "fallback"); len(got) != 0 {
			t.Errorf("must fall back to original text for %q", bad)
		}
	}
}
