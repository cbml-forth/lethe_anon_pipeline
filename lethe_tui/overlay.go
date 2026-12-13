package main

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// placeOverlay draws fg on top of bg with its top-left corner at (x, y).
// Both may contain ANSI styling. If dim is true the background is re-rendered
// in a faint colour so the floating window stands out.
func placeOverlay(x, y int, fg, bg string, dim bool) string {
	bgLines := strings.Split(bg, "\n")
	fgLines := strings.Split(fg, "\n")

	if dim {
		for i, l := range bgLines {
			bgLines[i] = faintStyle.Render(ansi.Strip(l))
		}
	}
	// Make sure the background is tall enough.
	for len(bgLines) < y+len(fgLines) {
		bgLines = append(bgLines, "")
	}

	for i, fl := range fgLines {
		row := y + i
		bl := bgLines[row]
		fw := ansi.StringWidth(fl)

		left := ansi.Truncate(bl, x, "")
		if w := ansi.StringWidth(left); w < x {
			left += strings.Repeat(" ", x-w)
		}
		right := ""
		if ansi.StringWidth(bl) > x+fw {
			right = ansi.TruncateLeft(bl, x+fw, "")
		}
		// Reset styles at the seams so the overlay doesn't bleed into the
		// background or vice versa.
		bgLines[row] = left + "\x1b[0m" + fl + "\x1b[0m" + right
	}
	return strings.Join(bgLines, "\n")
}

// clipWidth truncates every line to w cells, so that the terminal never wraps
// a line and breaks the layout (e.g. long help lines in narrow windows).
func clipWidth(s string, w int) string {
	if w <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if ansi.StringWidth(l) > w {
			lines[i] = ansi.Truncate(l, w-1, "…")
		}
	}
	return strings.Join(lines, "\n")
}
