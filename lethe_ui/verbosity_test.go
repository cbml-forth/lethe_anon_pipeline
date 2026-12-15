package main

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestVerbosityYAML(t *testing.T) {
	for in, want := range map[string]Verbosity{
		"verbose: true": 1, "verbose: false": 0, // configs from before the level
		"verbose: 0": 0, "verbose: 1": 1, "verbose: 2": 2,
		"verbose: 7": 2, "verbose: -1": 0, // clamped
	} {
		var c Config
		if err := yaml.Unmarshal([]byte(in), &c); err != nil {
			t.Errorf("%q: %v", in, err)
		} else if c.Verbose != want {
			t.Errorf("%q: got %d, want %d", in, c.Verbose, want)
		}
	}
	var c Config
	if err := yaml.Unmarshal([]byte("verbose: lots"), &c); err == nil {
		t.Error("expected an error for a non-numeric level")
	}
	out, _ := yaml.Marshal(Config{Verbose: 2})
	var back Config
	if err := yaml.Unmarshal(out, &back); err != nil || back.Verbose != 2 {
		t.Errorf("round trip: %v, got %d", err, back.Verbose)
	}
}

func TestVerbosityFlag(t *testing.T) {
	for v, want := range map[Verbosity]string{0: "", 1: "-v", 2: "-vv", 3: "-vv", -1: ""} {
		if got := v.flag(); got != want {
			t.Errorf("%d: got %q, want %q", v, got, want)
		}
	}
}
