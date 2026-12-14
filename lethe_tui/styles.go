package main

import "github.com/charmbracelet/lipgloss"

var (
	colAccent = lipgloss.AdaptiveColor{Light: "#5B3CC4", Dark: "#A78BFA"}
	colMuted  = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#8B8FA3"}
	colFaint  = lipgloss.AdaptiveColor{Light: "#B8BCC8", Dark: "#4B5063"}
	colOK     = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	colErr    = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	colOnAcc  = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1E1B2E"}

	logoStyle  = lipgloss.NewStyle().Bold(true).Foreground(colOnAcc).Background(colAccent).Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Bold(true)
	mutedStyle = lipgloss.NewStyle().Foreground(colMuted)
	faintStyle = lipgloss.NewStyle().Foreground(colFaint)
	okStyle    = lipgloss.NewStyle().Foreground(colOK)
	warnStyle  = lipgloss.NewStyle().Foreground(colWarn)
	errStyle   = lipgloss.NewStyle().Foreground(colErr)
	accStyle   = lipgloss.NewStyle().Foreground(colAccent)

	labelStyle        = lipgloss.NewStyle().Width(24).Foreground(colMuted)
	focusedLabelStyle = lipgloss.NewStyle().Width(24).Foreground(colAccent).Bold(true)
	cursorBar         = accStyle.Render("▌ ")
	noCursorBar       = "  "

	sectionStyle = lipgloss.NewStyle().Foreground(colFaint)

	choiceOn  = lipgloss.NewStyle().Foreground(colOnAcc).Background(colAccent).Padding(0, 1)
	choiceOff = lipgloss.NewStyle().Foreground(colMuted).Padding(0, 1)

	buttonStyle = lipgloss.NewStyle().Foreground(colOnAcc).Background(colAccent).Bold(true).Padding(0, 3)
	buttonIdle  = lipgloss.NewStyle().Foreground(colAccent).Border(lipgloss.NormalBorder(), false, false, false, false).Padding(0, 3)
	buttonOff   = lipgloss.NewStyle().Foreground(colFaint).Padding(0, 3)

	modalStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(0, 1)

	boxStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colFaint).Padding(0, 1)

	helpKey  = lipgloss.NewStyle().Foreground(colAccent)
	helpDesc = lipgloss.NewStyle().Foreground(colMuted)
	helpSep  = faintStyle.Render(" · ")

	sysLineStyle = lipgloss.NewStyle().Foreground(colAccent)
)

// helpLine renders "key desc · key desc …" pairs.
func helpLine(pairs ...string) string {
	out := ""
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			out += helpSep
		}
		out += helpKey.Render(pairs[i]) + " " + helpDesc.Render(pairs[i+1])
	}
	return out
}
