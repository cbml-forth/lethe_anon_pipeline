package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Every screen must fit the terminal, or the terminal wraps lines and the
// layout falls apart.
func TestViewsFitTerminal(t *testing.T) {
	long := strings.Repeat("/very-long-folder-name", 8)
	for _, sz := range [][2]int{{120, 40}, {80, 24}, {60, 20}} {
		cfg := defaultConfig()
		cfg.InputDir = t.TempDir() + long
		cfg.OutputDir = "/out" + long
		var m tea.Model = newModel(cfg, nil, "/state", nil)
		m, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		check := func(name string) {
			t.Helper()
			lines := strings.Split(m.View(), "\n")
			if len(lines) > sz[1] {
				t.Errorf("%v %s: %d lines > %d", sz, name, len(lines), sz[1])
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("%v %s: line %d is %d wide: %q", sz, name, i, w, ansi.Strip(l))
				}
			}
		}
		check("form")
		if strings.Contains(m.View(), "docker run") {
			t.Error("docker command should be hidden by default")
		}
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
		if !strings.Contains(ansi.Strip(m.View()), "docker run") {
			t.Error("ctrl+e should show the docker command")
		}
		check("form+cmd")
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlE})

		mm := m.(model)
		mm.focus = fInput
		m, _ = mm.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if m.(model).screen != screenBrowse {
			t.Fatal("enter on a path field should open the browser")
		}
		check("browser")
		m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m, _ = m.Update(cmd()) // dirCancelMsg
		if m.(model).screen != screenForm {
			t.Fatal("esc should close the browser")
		}

		mm = m.(model)
		mm.run = newRunState(mm.params(), sz[0], sz[1])
		mm.run.handle(logMsg{lines: []logLine{{text: strings.Repeat("x", 500)}}})
		mm.run.refresh()
		mm.screen = screenRun
		m = mm
		check("run")
	}
}
