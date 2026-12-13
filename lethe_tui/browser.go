package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// dirBrowser is a minimal directory picker (a stand-in for the native folder
// dialog of the desktop app).
type dirBrowser struct {
	title      string
	cwd        string
	entries    []string // sub-directory names
	cursor     int
	offset     int
	showHidden bool
	err        error
	height     int
}

type dirChosenMsg struct{ path string }
type dirCancelMsg struct{}

func newDirBrowser(title, start string) dirBrowser {
	b := dirBrowser{title: title}
	b.cwd = startDir(start)
	b.load()
	return b
}

// startDir picks the deepest existing directory along the given path, or home.
func startDir(p string) string {
	p = expandPath(p)
	for p != "" {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	wd, _ := os.Getwd()
	return wd
}

func (b *dirBrowser) load() {
	b.entries = b.entries[:0]
	b.cursor, b.offset = 0, 0
	des, err := os.ReadDir(b.cwd)
	b.err = err
	for _, de := range des {
		name := de.Name()
		if !b.showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		isDir := de.IsDir()
		if de.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(b.cwd, name)); err == nil {
				isDir = st.IsDir()
			}
		}
		if isDir {
			b.entries = append(b.entries, name)
		}
	}
	sort.Slice(b.entries, func(i, j int) bool {
		return strings.ToLower(b.entries[i]) < strings.ToLower(b.entries[j])
	})
}

func (b *dirBrowser) goTo(dir, focusName string) {
	b.cwd = dir
	b.load()
	for i, e := range b.entries {
		if e == focusName {
			b.cursor = i
		}
	}
}

// listHeight is the number of folder rows: the content area minus title,
// path, two rules and two help lines.
func (b dirBrowser) listHeight() int { return max(b.height-6, 3) }

func (b dirBrowser) Update(msg tea.Msg) (dirBrowser, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return b, nil
	}
	switch k.String() {
	case "esc", "q":
		return b, func() tea.Msg { return dirCancelMsg{} }
	case "up", "k":
		b.cursor--
	case "down", "j":
		b.cursor++
	case "pgup":
		b.cursor -= b.listHeight()
	case "pgdown":
		b.cursor += b.listHeight()
	case "home", "g":
		b.cursor = 0
	case "end", "G":
		b.cursor = len(b.entries) - 1
	case "enter", "right", "l":
		if len(b.entries) > 0 {
			b.goTo(filepath.Join(b.cwd, b.entries[b.cursor]), "")
		}
	case "backspace", "left", "h":
		parent := filepath.Dir(b.cwd)
		if parent != b.cwd {
			b.goTo(parent, filepath.Base(b.cwd))
		}
	case "~":
		if home, err := os.UserHomeDir(); err == nil {
			b.goTo(home, "")
		}
	case ".":
		b.showHidden = !b.showHidden
		cur := ""
		if len(b.entries) > 0 {
			cur = b.entries[b.cursor]
		}
		b.goTo(b.cwd, cur)
	case " ":
		if len(b.entries) > 0 {
			p := filepath.Join(b.cwd, b.entries[b.cursor])
			return b, func() tea.Msg { return dirChosenMsg{path: p} }
		}
	case "s", "ctrl+s":
		p := b.cwd
		return b, func() tea.Msg { return dirChosenMsg{path: p} }
	}
	b.cursor = max(0, min(b.cursor, len(b.entries)-1))
	h := b.listHeight()
	if b.cursor < b.offset {
		b.offset = b.cursor
	} else if b.cursor >= b.offset+h {
		b.offset = b.cursor - h + 1
	}
	return b, nil
}

// View renders the browser as a floating window of the given outer width;
// b.height is the height of its content area.
func (b dirBrowser) View(width int) string {
	inner := max(width-4, 10) // border + horizontal padding
	fit := func(s string) string { return ansi.Truncate(s, inner, "…") }
	// Long paths keep their end (the part that matters) visible.
	cwd := b.cwd
	if w := ansi.StringWidth(cwd); w > inner {
		cwd = "…" + ansi.TruncateLeft(cwd, w-inner+1, "")
	}
	lines := []string{
		fit(titleStyle.Render(b.title)),
		mutedStyle.Render(cwd),
		faintStyle.Render(strings.Repeat("─", inner)),
	}

	h := b.listHeight()
	switch {
	case b.err != nil:
		lines = append(lines, fit(errStyle.Render(b.err.Error())))
		h--
	case len(b.entries) == 0:
		lines = append(lines, fit(mutedStyle.Render("(no sub-folders: press s to pick this folder)")))
		h--
	}
	end := min(b.offset+h, len(b.entries))
	for i := b.offset; i < end; i++ {
		name := b.entries[i] + string(filepath.Separator)
		if i == b.cursor {
			lines = append(lines, fit(cursorBar+choiceOn.Render(name)))
		} else {
			lines = append(lines, fit(noCursorBar+" "+name))
		}
	}
	for i := end - b.offset; i < h; i++ {
		lines = append(lines, "")
	}
	count := ""
	if len(b.entries) > h {
		count = itoa(b.offset+1) + "–" + itoa(end) + " of " + itoa(len(b.entries))
	}
	lines = append(lines,
		faintStyle.Render(strings.Repeat("─", max(inner-ansi.StringWidth(count)-1, 0))+" "+count),
		fit(helpLine("↑↓", "move", "⏎/→", "open", "←", "parent", "~", "home", ".", "hidden")),
		fit(helpLine("space", "pick highlighted", "s", "pick this folder", "esc", "cancel")),
	)
	return modalStyle.Width(width - 2).Render(strings.Join(lines, "\n"))
}
