package main

import (
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/system"
)

func testForm(t *testing.T, mut func(*Config)) Form {
	t.Helper()
	cfg := defaultConfig()
	cfg.InputDir = t.TempDir()
	cfg.OutputDir = filepath.Join(t.TempDir(), "out")
	if mut != nil {
		mut(&cfg)
	}
	return formFromConfig(cfg)
}

func TestArgsDefaults(t *testing.T) {
	got := testForm(t, nil).args()
	want := []string{"run", "--ctp", "--threads", "10", "--hierarchical", "--tags-extract", "-v", "TEST"}
	if !slices.Equal(got, want) {
		t.Fatalf("args\n got %q\nwant %q", got, want)
	}
}

func TestArgsAllOptions(t *testing.T) {
	f := testForm(t, func(c *Config) {
		c.SiteID = "MOZ"
		c.CTP = false
		c.Pseudonymize = true
		c.PseudonymPrefix = "X_{site_id}_"
		c.OCR = "paddle"
		c.Threads = 4
		c.Hierarchical = false
		c.ExtractTags = false
		c.Verbose = 0
	})
	want := []string{"run", "--no-ctp", "--pseudonymize", "--pseudonym-prefix", "X_{site_id}_",
		"--paddle-ocr", "--threads", "4", "--no-hierarchical", "--no-tags-extract", "MOZ"}
	if got := f.args(); !slices.Equal(got, want) {
		t.Fatalf("args\n got %q\nwant %q", got, want)
	}
}

func TestShellCommand(t *testing.T) {
	p := runParams{Image: "img", InputDir: "/data/my scans", OutputDir: "/out", StateDir: "/st",
		Args: []string{"run", "--pseudonym-prefix", "{site_id}_", "S1"}}
	cmd := p.shellCommand()
	for _, s := range []string{"docker run --rm -it -v '/data/my scans:/input:ro' -v /out:/output -v /st:/app/db",
		"img run --pseudonym-prefix '{site_id}_' S1"} {
		if !strings.Contains(cmd, s) {
			t.Errorf("command %q lacks %q", cmd, s)
		}
	}
	p.User = "1000:1000"
	if !strings.HasPrefix(p.shellCommand(), "docker run --rm -it --user 1000:1000 -v ") {
		t.Errorf("missing --user: %s", p.shellCommand())
	}
}

func TestValidate(t *testing.T) {
	f := testForm(t, func(c *Config) { c.SiteID = "bad id" })
	f.Threads = "0"
	errs := f.validate()
	for _, k := range []string{"siteId", "threads"} {
		if errs[k] == "" {
			t.Errorf("expected an error for %s, got %v", k, errs)
		}
	}
	if errs["inputDir"] != "" || errs["outputDir"] != "" {
		t.Errorf("unexpected folder errors: %v", errs)
	}
	f = testForm(t, func(c *Config) { c.InputDir = "/does/not/exist" })
	if f.validate()["inputDir"] != "does not exist" {
		t.Errorf("missing input folder not reported")
	}
	f = testForm(t, nil)
	f.OutputDir = f.InputDir
	if f.validate()["outputDir"] == "" {
		t.Errorf("output == input not reported")
	}
}

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadConfig(dir)
	if err != nil || cfg != defaultConfig() {
		t.Fatalf("fresh config: %+v %v", cfg, err)
	}
	f := formFromConfig(cfg)
	f.OCR, f.Threads, f.Pseudonymize = "tesseract", "7", true
	if err := saveConfig(dir, f.toConfig()); err != nil {
		t.Fatal(err)
	}
	got, _ := loadConfig(dir)
	if got.OCR != "tesseract" || got.Threads != 7 || !got.Pseudonymize {
		t.Fatalf("round trip: %+v", got)
	}
}

func TestUserTarget(t *testing.T) {
	rootful := system.Info{OperatingSystem: "Ubuntu 24.04 LTS"}
	cases := []struct {
		goos     string
		uid, gid int
		info     system.Info
		want     string
	}{
		{"linux", 1000, 1000, rootful, "1000:1000"},
		{"linux", 0, 0, rootful, ""},
		{"linux", 1000, 1000, system.Info{SecurityOptions: []string{"name=rootless"}}, ""},
		{"linux", 1000, 1000, system.Info{OperatingSystem: "Docker Desktop"}, ""},
		{"darwin", 501, 20, system.Info{}, ""},
	}
	for _, c := range cases {
		if got, _ := userTarget(c.goos, c.uid, c.gid, c.info); got != c.want {
			t.Errorf("%+v: got %q want %q", c, got, c.want)
		}
	}
	if runAsUser("1:1", map[string]string{labelNonRoot: "true"}) != "1:1" || runAsUser("1:1", nil) != "" {
		t.Error("runAsUser")
	}
}

func TestLineWriterAndANSI(t *testing.T) {
	var got []string
	w := &lineWriter{emit: func(s string) { got = append(got, stripANSI(s)) }}
	w.Write([]byte("\x1b[1;32mok\x1b[0m\nprogress 1\rprogress 2\npartial"))
	w.flush()
	want := []string{"ok", "progress 2", "partial"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestVCSVersion(t *testing.T) {
	info := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "647e2b6a1b2c3d4e"},
		{Key: "vcs.modified", Value: "true"},
	}}
	if got := vcsVersion(info, true); got != "commit 647e2b6 (modified)" {
		t.Errorf("got %q", got)
	}
	if got := vcsVersion(&debug.BuildInfo{}, true); got != "development build" {
		t.Errorf("no vcs info: got %q", got)
	}
}

func TestArgsVerbosityLevels(t *testing.T) {
	for v, flag := range map[Verbosity]string{0: "", 1: "-v", 2: "-vv"} {
		f := testForm(t, func(c *Config) { c.Verbose = v })
		args := f.args()
		if got := slices.Contains(args, "-v") || slices.Contains(args, "-vv"); got != (flag != "") ||
			(flag != "" && !slices.Contains(args, flag)) {
			t.Errorf("level %d: args %q, want flag %q", v, args, flag)
		}
	}
}
