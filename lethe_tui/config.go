package main

import (
	"fmt"
	"os"
	"path/filepath"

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

	Image        string `yaml:"image,omitempty"`
	InputDir     string `yaml:"input_dir,omitempty"`
	OutputDir    string `yaml:"output_dir,omitempty"`
	CTP          bool   `yaml:"ctp"`
	Pseudonymize bool   `yaml:"pseudonymize"`
	OCR          string `yaml:"ocr"` // "", "tesseract" or "paddle"
	Threads      int    `yaml:"threads,omitempty"`
	Hierarchical bool   `yaml:"hierarchical"`
	ExtractTags  bool   `yaml:"extract_tags"`
	Verbose      bool   `yaml:"verbose"`
	AlwaysPull   bool   `yaml:"always_pull"`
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
		Verbose:         true,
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
