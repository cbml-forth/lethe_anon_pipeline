package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultImage   = "ghcr.io/cbml-forth/eucaim_anon_pipeline"
	configFileName = "config.yaml"
	// appDirName is shared with the Wails desktop app (lethe_ui), so both
	// frontends use the same config and, more importantly, the same
	// pseudonym lookup tables.
	appDirName = "Lethe-UI"
)

// Config is persisted as YAML in the state directory. The first two keys are
// the ones written by the Wails desktop app; the others are TUI additions that
// the desktop app simply ignores.
type Config struct {
	SiteID          string `yaml:"site_id"`
	PseudonymPrefix string `yaml:"pseudonym_prefix"`

	Image        string    `yaml:"image,omitempty"`
	InputDir     string    `yaml:"input_dir,omitempty"`
	OutputDir    string    `yaml:"output_dir,omitempty"`
	CTP          bool      `yaml:"ctp"`
	Pseudonymize bool      `yaml:"pseudonymize"`
	OCR          string    `yaml:"ocr"` // "", "tesseract" or "paddle"
	Threads      int       `yaml:"threads,omitempty"`
	Hierarchical bool      `yaml:"hierarchical"`
	ExtractTags  bool      `yaml:"extract_tags"`
	Verbose      Verbosity `yaml:"verbose"`
	AlwaysPull   bool      `yaml:"always_pull"`
}

// Verbosity is how many -v flags the pipeline gets: 0 (none), 1 (-v) or
// 2 (-vv). Configs written before it was a level hold a bool, which reads
// as 0 (false) or 1 (true).
type Verbosity int

const maxVerbosity Verbosity = 2

func (v *Verbosity) UnmarshalYAML(n *yaml.Node) error {
	var b bool
	if err := n.Decode(&b); err == nil {
		*v = 0
		if b {
			*v = 1
		}
		return nil
	}
	var i int
	if err := n.Decode(&i); err != nil {
		return fmt.Errorf("verbose: want 0, 1 or 2, got %q", n.Value)
	}
	*v = Verbosity(min(max(i, 0), int(maxVerbosity)))
	return nil
}

// flag is the CLI flag for the level ("" for 0).
func (v Verbosity) flag() string {
	if v <= 0 {
		return ""
	}
	return "-" + strings.Repeat("v", int(min(v, maxVerbosity)))
}

func defaultConfig() Config {
	return Config{
		SiteID:          "TEST",
		PseudonymPrefix: "{site_id}_",
		Image:           defaultImage,
		CTP:             true,
		Threads:         10,
		Hierarchical:    true,
		ExtractTags:     true,
		Verbose:         1,
	}
}

func defaultStateDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, appDirName)
}

// loadConfig reads the config from stateDir, creating the directory and a
// default config file if needed. Keys missing from the file keep their
// defaults (e.g. a config written by the desktop app only has site_id).
func loadConfig(stateDir string) (Config, error) {
	cfg := defaultConfig()
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return cfg, fmt.Errorf("creating state dir: %w", err)
	}
	path := filepath.Join(stateDir, configFileName)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, saveConfig(stateDir, cfg)
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return defaultConfig(), fmt.Errorf("parsing %s: %w", path, err)
	}
	if cfg.Image == "" {
		cfg.Image = defaultImage
	}
	if cfg.Threads <= 0 {
		cfg.Threads = 10
	}
	return cfg, nil
}

func saveConfig(stateDir string, cfg Config) error {
	data, err := yaml.Marshal(&cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stateDir, configFileName), data, 0o600)
}
