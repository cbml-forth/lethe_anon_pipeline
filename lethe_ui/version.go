package main

import (
	_ "embed"
	"runtime/debug"
	"strings"
)

// versionFile is written by the CI build with
// `git describe --tags --always --dirty` (e.g. "v0.11.6" on a tag, or
// "v0.11.6-4-g647e2b6" after it). It is committed empty.
//
//go:embed version.txt
var versionFile string

// appVersion returns the version of this build: the git tag or commit from
// version.txt, else the commit Go recorded when building from a git checkout,
// else "development build" (wails build passes -buildvcs=false, so only a
// plain `go build` records the commit).
func appVersion() string {
	if v := strings.TrimSpace(versionFile); v != "" {
		return v
	}
	return vcsVersion(debug.ReadBuildInfo())
}

func vcsVersion(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return "development build"
	}
	var rev string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev == "" {
		return "development build"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	v := "commit " + rev
	if modified {
		v += " (modified)"
	}
	return v
}

// Version is called by the frontend.
func (a *App) Version() string { return appVersion() }
