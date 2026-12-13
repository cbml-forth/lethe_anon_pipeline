package main

import (
	"github.com/charmbracelet/bubbles/textinput"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/docker/docker/client"
	"github.com/muesli/termenv"
)

type screen int

const (
	screenForm screen = iota
	screenBrowse
	screenRun
)

type model struct {
	stateDir string
	cfgErr   error
	docker   *client.Client
	dockerV  string
	dockerOK bool
	dockerE  error
	// dockerRetry is true while a re-check of an unavailable Docker is
	// scheduled, so that at most one retry loop runs.
	dockerRetry bool
	// userTarget is the "uid:gid" to run as on this host ("" = not needed),
	// and nonRoot caches which local images support it, by reference.
	userTarget string
	nonRoot    map[string]bool

	width, height int
	screen        screen

	fields []*field
	focus  int

	browser      dirBrowser
	browseField  int
	flash        string
	flashExpires time.Time
	run          *runState
	showCmd      bool // docker command preview visible (hidden by default)
}

type clearFlashMsg struct{}

// dockerRetryMsg triggers another reachability check while Docker is down.
type dockerRetryMsg struct{}

const dockerRetryInterval = 3 * time.Second

func newModel(cfg Config, cfgErr error, stateDir string, cli *client.Client) model {
	m := model{
		stateDir: stateDir,
		cfgErr:   cfgErr,
		docker:   cli,
		fields:   buildFields(cfg),
		nonRoot:  map[string]bool{},
		width:    100,
		height:   30,
	}
	// Start on the first empty required field, or the Run button.
	m.focus = fRun
	for _, i := range []int{fSiteID, fInput, fOutput} {
		if m.val(i) == "" {
			m.focus = i
			break
		}
	}
	m.applyFocus()
	return m
}

func (m model) Init() tea.Cmd {
	// newModel has already focused the right field. Only text inputs have a
	// cursor to blink: the initial focus may be the Run button (when the saved
	// config is complete), whose zero-value textinput must not be touched.
	if k := m.fields[m.focus].kind; k == kindText || k == kindPath {
		return tea.Batch(checkDocker(m.docker), textinput.Blink)
	}
	return checkDocker(m.docker)
}

func (m *model) applyFocus() tea.Cmd {
	var cmd tea.Cmd
	for i, f := range m.fields {
		if f.kind != kindText && f.kind != kindPath {
			continue
		}
		if i == m.focus {
			cmd = f.input.Focus()
		} else {
			f.input.Blur()
		}
	}
	return cmd
}

func (m *model) moveFocus(delta int) tea.Cmd {
	for i := 1; i <= numFields; i++ {
		n := ((m.focus+delta*i)%numFields + numFields) % numFields
		if m.focusable(n) {
			m.focus = n
			break
		}
	}
	return m.applyFocus()
}

func (m *model) setFlash(s string) tea.Cmd {
	m.flash = s
	m.flashExpires = time.Now().Add(3 * time.Second)
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return clearFlashMsg{} })
}

func (m *model) resize() {
	w := max(m.width-4-24-2-1, 20) // margins, label column, cursor bar, text cursor cell
	for _, f := range m.fields {
		if f.kind == kindText || f.kind == kindPath {
			f.input.Width = min(w, 80)
			// Recompute the visible window of the value for the new width.
			f.input.SetCursor(f.input.Position())
		}
	}
	m.browser.height = m.browserHeight()
	if m.run != nil {
		m.run.resize(m.width, m.height)
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil
	case dockerStatusMsg:
		m.dockerOK = msg.err == nil
		m.dockerV, m.dockerE = msg.version, msg.err
		m.userTarget = msg.target
		// Keep checking until Docker shows up (e.g. Docker Desktop starting).
		if !m.dockerOK && m.docker != nil && !m.dockerRetry {
			m.dockerRetry = true
			return m, tea.Tick(dockerRetryInterval, func(time.Time) tea.Msg { return dockerRetryMsg{} })
		}
		if m.dockerOK {
			return m, inspectImage(m.docker, m.val(fImage))
		}
		return m, nil
	case imageInfoMsg:
		if msg.found {
			m.nonRoot[msg.image] = msg.nonRoot
		} else {
			delete(m.nonRoot, msg.image)
		}
		return m, nil
	case dockerRetryMsg:
		m.dockerRetry = false
		return m, checkDocker(m.docker)
	case clearFlashMsg:
		if time.Now().After(m.flashExpires) {
			m.flash = ""
		}
		return m, nil
	}

	switch m.screen {
	case screenBrowse:
		return m.updateBrowse(msg)
	case screenRun:
		return m.updateRun(msg)
	}
	return m.updateForm(msg)
}

func (m model) updateBrowse(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case dirChosenMsg:
		f := m.fields[m.browseField]
		f.input.SetValue(msg.path)
		f.input.CursorEnd()
		updatePathSuggestions(f)
		m.screen = screenForm
		return m, m.moveFocus(1)
	case dirCancelMsg:
		m.screen = screenForm
		return m, m.applyFocus()
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.browser, cmd = m.browser.Update(msg)
	return m, cmd
}

func (m model) openBrowser(i int) (tea.Model, tea.Cmd) {
	title := "Select " + strings.ToLower(m.fields[i].label)
	m.browser = newDirBrowser(title, m.fields[i].input.Value())
	m.browser.height = m.browserHeight()
	m.browseField = i
	m.screen = screenBrowse
	return m, nil
}

func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f := m.fields[m.focus]
	k, isKey := msg.(tea.KeyMsg)
	if !isKey {
		// cursor blink etc.
		if f.kind == kindText || f.kind == kindPath {
			var cmd tea.Cmd
			f.input, cmd = f.input.Update(msg)
			return m, cmd
		}
		return m, nil
	}

	isInput := f.kind == kindText || f.kind == kindPath
	switch k.String() {
	case "ctrl+c", "ctrl+q":
		return m, tea.Quit
	case "esc":
		if !isInput || f.input.Value() == "" {
			return m, tea.Quit
		}
	case "tab", "down", "ctrl+n":
		return m, m.moveFocus(1)
	case "shift+tab", "up", "ctrl+p":
		return m, m.moveFocus(-1)
	case "ctrl+r":
		return m.startRun()
	case "ctrl+y":
		return m, m.copyCommand()
	case "ctrl+e":
		m.showCmd = !m.showCmd
		return m, nil
	case "ctrl+o":
		if f.kind == kindPath {
			return m.openBrowser(m.focus)
		}
	case "enter":
		switch f.kind {
		case kindPath:
			return m.openBrowser(m.focus)
		case kindText:
			return m, m.moveFocus(1)
		case kindButton:
			return m.startRun()
		case kindToggle:
			f.on = !f.on
			return m, nil
		case kindChoice:
			f.sel = (f.sel + 1) % len(f.values)
			return m, nil
		}
	case " ", "x":
		switch f.kind {
		case kindToggle:
			f.on = !f.on
			return m, nil
		case kindChoice:
			f.sel = (f.sel + 1) % len(f.values)
			return m, nil
		}
	case "left", "h":
		switch f.kind {
		case kindToggle:
			f.on = !f.on
			return m, nil
		case kindChoice:
			f.sel = (f.sel - 1 + len(f.values)) % len(f.values)
			return m, nil
		}
	case "right", "l":
		switch f.kind {
		case kindToggle:
			f.on = !f.on
			return m, nil
		case kindChoice:
			f.sel = (f.sel + 1) % len(f.values)
			return m, nil
		}
	case "q":
		if !isInput {
			return m, tea.Quit
		}
	}

	if isInput {
		var cmd tea.Cmd
		before := f.input.Value()
		f.input, cmd = f.input.Update(msg)
		if f.kind == kindPath {
			updatePathSuggestions(f)
		}
		if m.focus == fImage && f.input.Value() != before && m.dockerOK {
			cmd = tea.Batch(cmd, inspectImage(m.docker, m.val(fImage)))
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) copyCommand() tea.Cmd {
	cmd := m.params().shellCommand()
	if err := clipboard.WriteAll(cmd); err != nil {
		// No native clipboard (e.g. over SSH): fall back to OSC 52.
		termenv.Copy(cmd)
	}
	return m.setFlash("Command copied to clipboard")
}

func (m model) startRun() (tea.Model, tea.Cmd) {
	errs := m.validate()
	if len(errs) > 0 {
		// Jump to the first invalid field.
		keys := make([]int, 0, len(errs))
		for k := range errs {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		m.focus = keys[0]
		return m, tea.Batch(m.applyFocus(), m.setFlash("Please fix the highlighted fields first"))
	}
	if !m.dockerOK {
		return m, tea.Batch(checkDocker(m.docker), m.setFlash("Docker is not available"))
	}
	p := m.params()
	if err := os.MkdirAll(p.OutputDir, 0o755); err != nil {
		return m, m.setFlash("Cannot create output folder: " + err.Error())
	}
	if err := saveConfig(m.stateDir, m.toConfig()); err != nil {
		m.cfgErr = err
	}
	m.run = newRunState(p, m.width, m.height)
	m.screen = screenRun
	for _, f := range m.fields {
		if f.kind == kindText || f.kind == kindPath {
			f.input.Blur()
		}
	}
	return m, m.run.start(m.docker)
}

// ---- view ----

func (m model) header() string {
	left := logoStyle.Render("LETHE") + " " + titleStyle.Render("Anonymization Pipeline")
	var right string
	switch {
	case m.dockerOK:
		right = okStyle.Render("●") + mutedStyle.Render(" docker "+m.dockerV)
	case m.dockerE != nil:
		status := " docker unavailable"
		if m.dockerRetry {
			status += " · retrying"
		}
		right = errStyle.Render("●") + mutedStyle.Render(status)
	default:
		right = faintStyle.Render("●") + mutedStyle.Render(" docker…")
	}
	gap := max(m.width-4-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return left + strings.Repeat(" ", gap) + right
}

// Size of the floating folder browser (outer width, content height).
func (m model) browserWidth() int  { return max(min(80, m.width-8), 30) }
func (m model) browserHeight() int { return max(min(22, m.height-6), 9) }

func (m model) View() string {
	pad := lipgloss.NewStyle().Padding(0, 2)
	switch m.screen {
	case screenRun:
		return clipWidth(pad.Render(m.run.View(m)), m.width)
	case screenBrowse:
		bg := clipWidth(pad.Render(m.formView()), m.width)
		fg := m.browser.View(m.browserWidth())
		x := max((m.width-lipgloss.Width(fg))/2, 0)
		y := max((m.height-lipgloss.Height(fg))/2, 0)
		return placeOverlay(x, y, fg, bg, true)
	}
	return clipWidth(pad.Render(m.formView()), m.width)
}

func (m model) formView() string {
	errs := m.validate()
	var lines []string
	focusLine := 0
	add := func(s string) { lines = append(lines, strings.Split(s, "\n")...) }

	add(m.header())
	add(mutedStyle.Render("FORTH-ICS · CBML — parameterize and run a new anonymization pipeline"))
	add("")

	for i, f := range m.fields {
		focused := i == m.focus
		if focused {
			focusLine = len(lines)
		}
		bar, lbl := noCursorBar, labelStyle
		if focused {
			bar, lbl = cursorBar, focusedLabelStyle
		}
		dim := i == fPrefix && !m.fields[fPseudo].on

		var row string
		switch f.kind {
		case kindSection:
			add("")
			row = sectionStyle.Render("── " + f.label + " " + strings.Repeat("─", max(m.width-12-len(f.label), 4)))
			add(row)
			continue
		case kindText, kindPath:
			v := f.input.View()
			if dim {
				v = faintStyle.Render(f.input.Value() + " (pseudonymize off)")
			}
			row = bar + lbl.Render(f.label) + v
		case kindToggle:
			box := mutedStyle.Render("[ ] off")
			if f.on {
				box = okStyle.Render("[✓]") + " on"
			}
			row = bar + lbl.Render(f.label) + box
		case kindChoice:
			var opts []string
			for j, n := range f.names {
				if j == f.sel {
					opts = append(opts, choiceOn.Render(n))
				} else {
					opts = append(opts, choiceOff.Render(n))
				}
			}
			row = bar + lbl.Render(f.label) + strings.Join(opts, " ")
		case kindButton:
			add("")
			if focused {
				focusLine = len(lines)
			}
			st := buttonIdle
			switch {
			case len(errs) > 0 || !m.dockerOK:
				st = buttonOff
			case focused:
				st = buttonStyle
			}
			label := "▶ " + f.label
			row = bar + st.Render(label) + "  " + faintStyle.Render("ctrl+r")
		}
		if e, ok := errs[i]; ok && (f.input.Value() != "" || focused || i == fThreads) {
			row += "  " + errStyle.Render("✗ "+e)
		}
		add(ansi.Truncate(row, m.width-4, "…"))
	}

	// Help for the focused field.
	add("")
	help := m.fields[m.focus].help
	if m.focus == fRun {
		switch {
		case !m.dockerOK && m.dockerE != nil:
			help = errStyle.Render("Docker is not reachable: ") + mutedStyle.Render(firstLine(m.dockerE.Error()))
		case len(errs) > 0:
			help = warnStyle.Render("Complete the form first: ") + mutedStyle.Render(m.errSummary(errs))
		default:
			help = "Start the pipeline container"
		}
	}
	add(lipgloss.NewStyle().Width(m.width - 4).Foreground(colMuted).Italic(true).Render(help))

	// Bottom section, always visible: command preview (hidden by default),
	// status line and key help. Only the form above it scrolls.
	var bottom []string
	if m.showCmd {
		boxW := m.width - 4
		wrapped := ansi.Wrap(m.params().shellCommand(), boxW-4, " ")
		// Room for the command: height minus 5 form rows, the label, the box
		// border, the status line and the key help.
		if room, wl := max(m.height-5-1-2-2, 2), strings.Split(wrapped, "\n"); len(wl) > room {
			wrapped = strings.Join(wl[:room-1], "\n") + "\n" + faintStyle.Render("… ctrl+y copies the full command")
		}
		bottom = append(bottom, faintStyle.Render("docker command")+"  "+helpLine("ctrl+y", "copy", "ctrl+e", "hide"))
		bottom = append(bottom, strings.Split(boxStyle.Width(boxW-2).Render(wrapped), "\n")...)
	} else {
		bottom = append(bottom, faintStyle.Render("docker command")+"  "+helpLine("ctrl+e", "show", "ctrl+y", "copy"))
	}
	switch {
	case m.flash != "":
		bottom = append(bottom, accStyle.Render(m.flash))
	case m.cfgErr != nil:
		bottom = append(bottom, errStyle.Render("config: "+m.cfgErr.Error()))
	default:
		bottom = append(bottom, faintStyle.Render("state & config: "+m.stateDir))
	}
	bottom = append(bottom, helpLine("tab/↑↓", "move", "space/←→", "change", "enter", "browse/run", "ctrl+r", "run", "ctrl+c", "quit"))

	formH := max(m.height-len(bottom), 1)
	return fitHeight(lines, focusLine, formH) + "\n" + strings.Join(bottom, "\n")
}

func (m model) errSummary(errs map[int]string) string {
	keys := make([]int, 0, len(errs))
	for k := range errs {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, m.fields[k].label+" "+errs[k])
	}
	return strings.Join(parts, "; ")
}

// fitHeight crops lines to at most h lines, keeping the focus line visible.
func fitHeight(lines []string, focus, h int) string {
	if h <= 0 || len(lines) <= h {
		return strings.Join(lines, "\n")
	}
	start := 0
	if focus >= h-3 {
		start = min(focus-h+4, len(lines)-h)
	}
	return strings.Join(lines[start:start+h], "\n")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
