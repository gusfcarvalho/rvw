// Package version reports the build version of rvw.
package version

import (
	"fmt"
	"runtime/debug"
)

// Set at build time with -ldflags "-X github.com/gusfcarvalho/rvw/internal/version.Version=...".
var (
	Version = ""
	Commit  = ""
	Date    = ""
)

// String describes the running build.
func String() string {
	v, c, d := Version, Commit, Date
	if info, ok := debug.ReadBuildInfo(); ok {
		if v == "" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
		for _, s := range info.Settings {
			switch {
			case s.Key == "vcs.revision" && c == "":
				c = s.Value
			case s.Key == "vcs.time" && d == "":
				d = s.Value
			}
		}
	}
	if v == "" {
		v = "dev"
	}
	out := "rvw " + v
	if c != "" {
		out += fmt.Sprintf(" (%.12s", c)
		if d != "" {
			out += ", " + d
		}
		out += ")"
	}
	return out
}
