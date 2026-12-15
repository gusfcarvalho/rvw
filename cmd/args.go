package cmd

import "strings"

// flagArity tells how rvw's own flags consume values.
type flagArity int

const (
	noValue flagArity = iota
	requiredValue
	optionalValue // only as --flag=value
)

// ownLong lists rvw's long flags; everything else is forwarded to git diff.
var ownLong = map[string]flagArity{
	"review-file":  requiredValue,
	"print":        noValue,
	"color":        optionalValue,
	"no-color":     noValue,
	"theme":        requiredValue,
	"no-mouse":     noValue,
	"no-pretty":    noValue,
	"no-wrap":      noValue,
	"no-untracked": noValue,
	"tab-width":    requiredValue,
	"stdin":        noValue,
	"reviewer":     requiredValue,
	"open":         requiredValue,
	"export":       requiredValue,
	"screen":       noValue,
	"size":         requiredValue,
	"all-removed":  noValue,
	"all-files":    noValue,
	"help":         noValue,
	"version":      noValue,
}

var ownShort = map[byte]flagArity{
	'f': requiredValue,
	'h': noValue,
}

// droppedGitFlags change path prefixes and would break parsing; rvw renders
// its own output so they carry no meaning.
var droppedGitFlags = []string{"--no-prefix", "--default-prefix", "--src-prefix=", "--dst-prefix=", "--line-prefix="}

// passthroughGitFlags select output formats rvw does not render (stats,
// name lists, git's own word diff, ...). With any of them rvw just runs git.
var passthroughGitFlags = []string{
	"--stat", "--numstat", "--shortstat", "--dirstat", "-X", "--cumulative", "--summary",
	"--name-only", "--name-status", "--raw", "--check", "-s", "--no-patch",
	"--word-diff", "--color-words", "--compact-summary", "--patch-with-stat",
	"--patch-with-raw", "-z", "--output", "--quiet", "--ext-diff", "--exit-code",
}

// splitArgs separates rvw's own flags from git diff arguments.
func splitArgs(args []string) (own, git []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			git = append(git, args[i:]...)
			break
		}
		if strings.HasPrefix(a, "--") {
			name, _, hasValue := strings.Cut(a[2:], "=")
			if arity, ok := ownLong[name]; ok {
				own = append(own, a)
				if arity == requiredValue && !hasValue && i+1 < len(args) {
					own = append(own, args[i+1])
					i++
				}
				continue
			}
			if dropped(a) {
				continue
			}
		} else if len(a) >= 2 && a[0] == '-' {
			if arity, ok := ownShort[a[1]]; ok {
				own = append(own, a)
				if arity == requiredValue && len(a) == 2 && i+1 < len(args) {
					own = append(own, args[i+1])
					i++
				}
				continue
			}
		}
		git = append(git, a)
	}
	return own, git
}

func dropped(a string) bool {
	for _, d := range droppedGitFlags {
		if a == d || (strings.HasSuffix(d, "=") && strings.HasPrefix(a, d)) {
			return true
		}
	}
	return false
}

// isPassthrough reports whether git args request an output format that rvw
// leaves to git.
func isPassthrough(git []string) bool {
	for _, a := range git {
		if a == "--" {
			return false
		}
		for _, p := range passthroughGitFlags {
			if a == p || strings.HasPrefix(a, p+"=") {
				return true
			}
			// Short flags with attached values: -X<params>.
			if p == "-X" && strings.HasPrefix(a, "-X") {
				return true
			}
		}
	}
	return false
}

func needsQuoting(r rune) bool {
	switch {
	case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		return false
	default:
		return !strings.ContainsRune("-_./=:~^@", r)
	}
}

// shellJoin renders a command line, quoting arguments when needed.
func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a != "" && strings.IndexFunc(a, needsQuoting) < 0 {
			out[i] = a
			continue
		}
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}
