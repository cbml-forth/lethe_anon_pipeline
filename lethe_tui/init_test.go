package main

import "testing"

// Regression: with a complete saved config the initial focus is the Run
// button, and Init used to call Focus() on its zero-value textinput (panic).
func TestInitDoesNotPanic(t *testing.T) {
	cases := map[string]func(*Config){
		"complete config (focus on Run)":      func(c *Config) { c.InputDir, c.OutputDir = t.TempDir(), t.TempDir() },
		"empty input (focus on a text field)": func(c *Config) {},
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := defaultConfig()
			mut(&cfg)
			m := newModel(cfg, nil, "/state", nil)
			if m.Init() == nil {
				t.Fatal("Init should at least check Docker")
			}
			_ = m.View()
		})
	}
}
