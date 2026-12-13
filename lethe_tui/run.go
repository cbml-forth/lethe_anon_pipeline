package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/docker/docker/client"
)

const maxLogLines = 20000

type runState struct {
	params runParams
	name   string
	id     string
	ch     chan tea.Msg

	phase         runPhase
	stopRequested bool
	exitCode      int64
	err           error
	started       time.Time
	ended         time.Time

	lines     []logLine
	vp        viewport.Model
	spin      spinner.Model
	follow    bool
	quitArmed bool
}

func newRunState(p runParams, w, h int) *runState {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = accStyle
	r := &runState{
		params:  p,
		name:    "lethe-" + time.Now().Format("20060102-150405"),
		ch:      make(chan tea.Msg, 512),
		phase:   phaseStarting,
		started: time.Now(),
		spin:    sp,
		follow:  true,
	}
	r.vp = viewport.New(0, 0)
	r.resize(w, h)
	return r
}

func (r *runState) resize(w, h int) {
	r.vp.Width = max(w-4-4, 10)     // page padding + box border/padding
	r.vp.Height = max(h-2-2-2-2, 3) // header, status, footer, box border
	r.refresh()
}

func (r *runState) start(cli *client.Client) tea.Cmd {
	r.lines = append(r.lines, logLine{text: "$ " + r.params.shellCommand(), system: true})
	r.refresh()
	go runPipeline(cli, r.params, r.name, r.vp.Width, r.ch)
	return tea.Batch(listen(r.ch), r.spin.Tick)
}

func (r *runState) done() bool { return r.phase == phaseDone }

func (r *runState) refresh() {
	w := r.vp.Width
	var sb strings.Builder
	for i, l := range r.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		t := l.text
		if l.system {
			t = sysLineStyle.Render("▸ " + t)
		}
		sb.WriteString(ansi.Wrap(t, w, " "))
	}
	r.vp.SetContent(sb.String())
	if r.follow {
		r.vp.GotoBottom()
	}
}

func (r *runState) handle(msg tea.Msg) {
	switch msg := msg.(type) {
	case logMsg:
		r.lines = append(r.lines, msg.lines...)
		if n := len(r.lines); n > maxLogLines {
			r.lines = append([]logLine{{text: "… earlier output truncated", system: true}}, r.lines[n-maxLogLines:]...)
		}
	case phaseMsg:
		if !(r.phase == phaseStopping && msg.phase == phaseRunning) {
			r.phase = msg.phase
		}
		if msg.id != "" {
			r.id = msg.id
		}
	case doneMsg:
		r.phase = phaseDone
		r.exitCode, r.err = msg.exitCode, msg.err
		r.ended = time.Now()
		switch {
		case msg.err != nil:
			r.lines = append(r.lines, logLine{text: "Error: " + msg.err.Error(), system: true})
		case r.stopRequested:
			r.lines = append(r.lines, logLine{text: fmt.Sprintf("Stopped (exit code %d)", msg.exitCode), system: true})
		default:
			r.lines = append(r.lines, logLine{text: fmt.Sprintf("Container exited with code %d", msg.exitCode), system: true})
		}
	}
}

func (m model) updateRun(msg tea.Msg) (tea.Model, tea.Cmd) {
	r := m.run
	switch msg := msg.(type) {
	case batchMsg:
		for _, x := range msg.msgs {
			r.handle(x)
		}
		r.refresh()
		if msg.closed {
			if !r.done() { // channel closed without a result: should not happen
				r.handle(doneMsg{exitCode: -1, err: fmt.Errorf("run ended unexpectedly")})
				r.refresh()
			}
			return m, nil
		}
		return m, listen(r.ch)

	case spinner.TickMsg:
		if r.done() {
			return m, nil
		}
		var cmd tea.Cmd
		r.spin, cmd = r.spin.Update(msg)
		return m, cmd

	case stopResultMsg:
		if msg.err != nil {
			r.lines = append(r.lines, logLine{text: "Stop failed: " + msg.err.Error(), system: true})
			r.refresh()
		}
		return m, nil

	case tea.KeyMsg:
		s := msg.String()
		if s != "ctrl+c" && s != "q" {
			r.quitArmed = false
		}
		switch s {
		case "ctrl+c", "q":
			if r.done() || r.quitArmed || r.id == "" && r.phase != phasePulling {
				return m, tea.Quit
			}
			r.quitArmed = true
			return m, nil
		case "esc", "backspace", "n":
			if r.done() {
				m.screen = screenForm
				return m, tea.Batch(m.applyFocus(), inspectImage(m.docker, m.val(fImage)))
			}
			return m, nil
		case "s":
			if !r.done() && r.id != "" && !r.stopRequested {
				r.stopRequested = true
				r.phase = phaseStopping
				r.lines = append(r.lines, logLine{text: "Stopping container " + r.name + "…", system: true})
				r.refresh()
				return m, stopContainer(m.docker, r.id)
			}
			return m, nil
		case "f":
			r.follow = !r.follow
			if r.follow {
				r.vp.GotoBottom()
			}
			return m, nil
		case "o":
			if r.done() {
				_ = openFolder(r.params.OutputDir)
			}
			return m, nil
		case "y":
			return m, m.copyCommand()
		case "G", "end":
			r.follow = true
			r.vp.GotoBottom()
			return m, nil
		case "g", "home":
			r.follow = false
			r.vp.GotoTop()
			return m, nil
		}
		var cmd tea.Cmd
		r.vp, cmd = r.vp.Update(msg)
		r.follow = r.vp.AtBottom()
		return m, cmd
	}
	return m, nil
}

func (r *runState) View(m model) string {
	// Header: name + status.
	title := logoStyle.Render("LETHE") + " " + titleStyle.Render(r.name)
	if r.id != "" {
		title += mutedStyle.Render(" (" + shortID(r.id) + ")")
	}
	end := time.Now()
	if r.done() {
		end = r.ended
	}
	elapsed := mutedStyle.Render(fmtDuration(end.Sub(r.started)))

	var status string
	switch r.phase {
	case phasePulling:
		status = r.spin.View() + " " + accStyle.Render("Pulling image")
	case phaseStarting:
		status = r.spin.View() + " " + accStyle.Render("Starting")
	case phaseRunning:
		status = r.spin.View() + " " + accStyle.Render("Running")
	case phaseStopping:
		status = r.spin.View() + " " + warnStyle.Render("Stopping")
	case phaseDone:
		switch {
		case r.err != nil:
			status = errStyle.Render("✗ Failed")
		case r.stopRequested:
			status = warnStyle.Render("■ Stopped")
		case r.exitCode != 0:
			status = errStyle.Render(fmt.Sprintf("✗ Failed (exit code %d)", r.exitCode))
		default:
			status = okStyle.Render("✔ Finished")
		}
	}
	right := status + "  " + elapsed
	gap := max(m.width-4-lipgloss.Width(title)-lipgloss.Width(right), 1)
	header := title + strings.Repeat(" ", gap) + right

	box := boxStyle.Render(r.vp.View())

	// Info line under the logs.
	var info string
	switch {
	case r.quitArmed:
		info = warnStyle.Render("The container is still running. Press ctrl+c again to quit and leave it running, or s to stop it.")
	case r.done() && r.err == nil && r.exitCode == 0 && !r.stopRequested:
		info = okStyle.Render("Output written to ") + r.params.OutputDir
	case r.done():
		info = mutedStyle.Render("Inspect later with: ") + "docker logs " + r.name
	default:
		pct := ""
		if !r.follow {
			pct = fmt.Sprintf("  %3.0f%%", r.vp.ScrollPercent()*100)
		}
		info = mutedStyle.Render(fmt.Sprintf("%s of output", plural(len(r.lines), "line"))) + faintStyle.Render(pct)
	}
	followTag := faintStyle.Render("follow: off")
	if r.follow {
		followTag = accStyle.Render("follow: on")
	}
	gap = max(m.width-4-lipgloss.Width(info)-lipgloss.Width(followTag), 1)
	info = info + strings.Repeat(" ", gap) + followTag

	var footer string
	if r.done() {
		footer = helpLine("↑↓/pgup/pgdn", "scroll", "g/G", "top/bottom", "o", "open output", "y", "copy cmd", "esc", "back to form", "q", "quit")
	} else {
		footer = helpLine("↑↓/pgup/pgdn", "scroll", "f", "follow", "s", "stop container", "ctrl+c", "quit")
	}
	return header + "\n\n" + box + "\n" + info + "\n" + footer
}

func fmtDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h, mi, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, mi, s)
	}
	return fmt.Sprintf("%02d:%02d", mi, s)
}

func openFolder(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("explorer", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}
