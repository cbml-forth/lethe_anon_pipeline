package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/docker/docker/api/types/system"
)

func TestUserTarget(t *testing.T) {
	rootful := system.Info{OperatingSystem: "Ubuntu 24.04 LTS", SecurityOptions: []string{"name=apparmor", "name=seccomp,profile=builtin"}}
	cases := []struct {
		name     string
		goos     string
		uid, gid int
		info     system.Info
		want     string
	}{
		{"linux rootful", "linux", 1000, 1000, rootful, "1000:1000"},
		{"linux, different gid", "linux", 1001, 100, rootful, "1001:100"},
		{"linux as root", "linux", 0, 0, rootful, ""},
		{"rootless docker", "linux", 1000, 1000, system.Info{SecurityOptions: []string{"name=seccomp,profile=builtin", "name=rootless"}}, ""},
		{"docker desktop for linux", "linux", 1000, 1000, system.Info{OperatingSystem: "Docker Desktop"}, ""},
		{"macos", "darwin", 501, 20, system.Info{OperatingSystem: "Docker Desktop"}, ""},
		{"windows", "windows", -1, -1, system.Info{}, ""},
	}
	for _, c := range cases {
		if got, _ := userTarget(c.goos, c.uid, c.gid, c.info); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestRunAsUser(t *testing.T) {
	nonRoot := map[string]string{labelNonRoot: "true"}
	if got := runAsUser("1000:1000", nonRoot); got != "1000:1000" {
		t.Errorf("labelled image: got %q", got)
	}
	if got := runAsUser("1000:1000", nil); got != "" {
		t.Errorf("old image should run as root, got %q", got)
	}
	if got := runAsUser("", nonRoot); got != "" {
		t.Errorf("no target: got %q", got)
	}
}

// The command preview follows the image's support for --user.
func TestCommandPreviewUser(t *testing.T) {
	var m tea.Model = newModel(defaultConfig(), nil, "/state", nil)
	m, _ = m.Update(dockerStatusMsg{version: "28.5.2", target: "1000:1000"})
	img := m.(model).val(fImage)
	if strings.Contains(m.(model).params().shellCommand(), "--user") {
		t.Fatal("unknown image: no --user")
	}
	m, _ = m.Update(imageInfoMsg{image: img, found: true, nonRoot: true})
	if !strings.Contains(m.(model).params().shellCommand(), "docker run --rm -it --user 1000:1000 ") {
		t.Fatalf("labelled image: want --user, got %s", m.(model).params().shellCommand())
	}
	m, _ = m.Update(imageInfoMsg{image: img, found: true, nonRoot: false})
	if strings.Contains(m.(model).params().shellCommand(), "--user") {
		t.Fatal("old image: no --user")
	}
	// Not needed on this host (macOS, rootless, ...): never --user.
	m, _ = m.Update(dockerStatusMsg{version: "28.5.2"})
	m, _ = m.Update(imageInfoMsg{image: img, found: true, nonRoot: true})
	if strings.Contains(m.(model).params().shellCommand(), "--user") {
		t.Fatal("no target: no --user")
	}
}
