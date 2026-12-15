package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testModel(t *testing.T, mut func(*Config)) model {
	t.Helper()
	cfg := defaultConfig()
	cfg.InputDir = t.TempDir()
	cfg.OutputDir = filepath.Join(t.TempDir(), "out")
	if mut != nil {
		mut(&cfg)
	}
	return newModel(cfg, nil, "/state", nil)
}

func TestParamsDefaults(t *testing.T) {
	m := testModel(t, nil)
	got := m.params().Args
	want := []string{"run", "--ctp", "--threads", "10",
		"--hierarchical", "--tags-extract", "-v", "TEST"}
	if !slices.Equal(got, want) {
		t.Fatalf("args\n got %q\nwant %q", got, want)
	}
}

func TestParamsAllOptions(t *testing.T) {
	m := testModel(t, func(c *Config) {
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
	got := m.params().Args
	want := []string{"run", "--no-ctp", "--pseudonymize", "--pseudonym-prefix", "X_{site_id}_",
		"--paddle-ocr", "--threads", "4",
		"--no-hierarchical", "--no-tags-extract", "MOZ"}
	if !slices.Equal(got, want) {
		t.Fatalf("args\n got %q\nwant %q", got, want)
	}
}

func TestBindsAndShellCommand(t *testing.T) {
	p := runParams{Image: "img", InputDir: "/data/my scans", OutputDir: "/out", StateDir: "/st",
		Args: []string{"run", "--pseudonym-prefix", "{site_id}_", "S1"}}
	if b := p.binds(); b[0] != "/data/my scans:/input:ro" || b[1] != "/out:/output" || b[2] != "/st:/app/db" {
		t.Fatalf("binds %q", b)
	}
	cmd := p.shellCommand()
	for _, s := range []string{"-v '/data/my scans:/input:ro'", "img run --pseudonym-prefix '{site_id}_' S1"} {
		if !strings.Contains(cmd, s) {
			t.Errorf("command %q lacks %q", cmd, s)
		}
	}
}

func TestValidate(t *testing.T) {
	m := testModel(t, func(c *Config) { c.SiteID = "bad id"; c.Threads = 0 })
	errs := m.validate()
	for _, f := range []int{fSiteID, fThreads} {
		if _, ok := errs[f]; !ok {
			t.Errorf("expected error for field %d, got %v", f, errs)
		}
	}
	if _, ok := errs[fInput]; ok {
		t.Errorf("unexpected input error: %v", errs)
	}

	m = testModel(t, func(c *Config) { c.InputDir = "/does/not/exist" })
	if _, ok := m.validate()[fInput]; !ok {
		t.Error("expected error for missing input folder")
	}
}

func TestConfigRoundTripKeepsDefaultsForMissingKeys(t *testing.T) {
	dir := t.TempDir()
	// What the Wails desktop app writes.
	os.WriteFile(filepath.Join(dir, configFileName), []byte("site_id: MOZ\npseudonym_prefix: '{site_id}_'\n"), 0o600)
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteID != "MOZ" || !cfg.CTP || cfg.Threads != 10 || cfg.Image != defaultImage {
		t.Fatalf("unexpected config %+v", cfg)
	}
}

func TestLineWriter(t *testing.T) {
	var got []string
	w := &lineWriter{emit: func(s string) { got = append(got, s) }}
	w.Write([]byte("a\nb"))
	w.Write([]byte("c\r\n10%\r50%\r100%\ntail"))
	w.flush()
	want := []string{"a", "bc", "100%", "tail"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestParamsVerbosityLevels(t *testing.T) {
	for v, flag := range map[Verbosity]string{0: "", 1: "-v", 2: "-vv"} {
		m := testModel(t, func(c *Config) { c.Verbose = v })
		args := m.params().Args
		if got := slices.Contains(args, "-v") || slices.Contains(args, "-vv"); got != (flag != "") ||
			(flag != "" && !slices.Contains(args, flag)) {
			t.Errorf("level %d: args %q, want flag %q", v, args, flag)
		}
		if m.toConfig().Verbose != v {
			t.Errorf("level %d: saved as %d", v, m.toConfig().Verbose)
		}
	}
}
