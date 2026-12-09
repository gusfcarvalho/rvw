package cmd

import (
	"reflect"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in       []string
		own, git []string
	}{
		{
			in:  []string{"main...HEAD", "--print", "-f", "r.json", "--cached"},
			own: []string{"--print", "-f", "r.json"},
			git: []string{"main...HEAD", "--cached"},
		},
		{
			in:  []string{"--color", "HEAD", "--theme=light", "--review-file", "x"},
			own: []string{"--color", "--theme=light", "--review-file", "x"},
			git: []string{"HEAD"},
		},
		{
			in:  []string{"--no-prefix", "--src-prefix=x/", "HEAD", "--", "--print", "path"},
			git: []string{"HEAD", "--", "--print", "path"},
		},
		{
			in:  []string{"-U5", "-w", "-h"},
			own: []string{"-h"},
			git: []string{"-U5", "-w"},
		},
	}
	for _, c := range cases {
		own, git := splitArgs(c.in)
		if !reflect.DeepEqual(own, c.own) || !reflect.DeepEqual(git, c.git) {
			t.Errorf("splitArgs(%q) = %q, %q; want %q, %q", c.in, own, git, c.own, c.git)
		}
	}
}

func TestIsPassthrough(t *testing.T) {
	for _, args := range [][]string{{"--stat"}, {"HEAD", "--name-only"}, {"--word-diff=color"}, {"-X5"}, {"--output=x"}} {
		if !isPassthrough(args) {
			t.Errorf("isPassthrough(%q) = false", args)
		}
	}
	for _, args := range [][]string{{"HEAD"}, {"--cached", "-U10"}, {"--", "--stat"}} {
		if isPassthrough(args) {
			t.Errorf("isPassthrough(%q) = true", args)
		}
	}
}

func TestShellJoin(t *testing.T) {
	got := shellJoin([]string{"git", "diff", "main...HEAD", "--", "a b.go", "it's"})
	want := `git diff main...HEAD -- 'a b.go' 'it'\''s'`
	if got != want {
		t.Errorf("shellJoin = %s, want %s", got, want)
	}
}
