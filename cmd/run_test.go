package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/review"
)

// gitRepo creates a repository with one committed file and an unstaged
// change, and makes it the working directory.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write("intro\nthe kind's inline fields listed |\nend\n")
	git("add", ".")
	git("commit", "-qm", "init")
	write("intro\nthe kind's inline fields listed; a default counts as unset |\nend\n")
	return dir
}

func TestExportThenOpen(t *testing.T) {
	dir := gitRepo(t)

	// A review with one comment in the default location.
	rev := review.New("T", time.Now())
	rev.Comments = append(rev.Comments, &review.Comment{
		ID: "c1", File: "doc.md", Side: review.SideNew, Line: 2, Kind: review.KindQuestion,
		Status: review.CommentPending, Code: []string{"+the kind's inline fields listed; a default counts as unset |"},
		Thread: []review.Message{{Author: "T", Role: review.RoleReviewer, Body: "why unset?"}},
	})
	if err := review.Save(review.DefaultPath(dir), rev); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	export := filepath.Join(dir, "shared.json")
	if err := run(&options{export: export, color: "never"}, nil, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	got, err := review.Load(export)
	if err != nil || got == nil {
		t.Fatalf("export not written: %v", err)
	}
	if !strings.Contains(got.Patch, "+the kind's inline fields listed; a default counts as unset |") || len(got.Comments) != 1 {
		t.Fatalf("export missing diff or comments: %+v", got)
	}

	// The working tree changes; the exported file still shows its own diff.
	if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte("something else\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := run(&options{open: export, screen: true, size: "100x20", color: "never"}, nil, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	screen := ansi.Strip(stdout.String())
	for _, want := range []string{"shared.json", "doc.md", "a default counts as unset", "why unset?", "question"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen missing %q:\n%s", want, screen)
		}
	}
	if lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n"); len(lines) != 20 {
		t.Errorf("screen has %d lines, want 20", len(lines))
	}

	// Git diff arguments switch back to the live diff, keeping the comments.
	stdout.Reset()
	if err := run(&options{open: export, color: "never"}, []string{"HEAD"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if out := stdout.String(); !strings.Contains(out, "something else") {
		t.Errorf("expected live diff:\n%s", out)
	}
}

func TestOpenMissingFile(t *testing.T) {
	gitRepo(t)
	err := run(&options{open: "nope.json"}, nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no review file") {
		t.Fatalf("err = %v", err)
	}
}

func TestPartialMarkdownDiagram(t *testing.T) {
	gitRepo(t)
	write := func(label string) {
		t.Helper()
		doc := "# Usage\n\n```mermaid\nflowchart LR\nA[Client] --> B[" + label + "]\n```\n"
		if err := os.WriteFile("doc.md", []byte(doc), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("Server")
	if out, err := exec.Command("git", "add", "doc.md").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	write("Gateway")
	for _, raw := range []bool{false, true} {
		var out, stderr bytes.Buffer
		if err := run(&options{print: true, noPretty: raw, color: "never"}, []string{"-U0"}, &out, &stderr); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if !strings.Contains(got, "Gateway") || !strings.Contains(got, "Server") || strings.Contains(got, "A[Client]") != raw || strings.Contains(got, "Mermaid · before") == raw || strings.Contains(got, "Mermaid · after") == raw {
			t.Errorf("no-pretty=%t\n%s", raw, got)
		}
	}
}

func TestHelpIncludesReplyKeys(t *testing.T) {
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(out.String()), " ")
	if !strings.Contains(help, "t switch between the conversation and the diff") || !strings.Contains(help, "tab/shift+tab") {
		t.Fatal(out.String())
	}
}
