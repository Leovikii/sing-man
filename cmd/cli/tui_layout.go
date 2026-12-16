package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	shared "github.com/Leovikii/sing-man/ui"
	"github.com/rivo/uniseg"
)

type tuiTone int

const (
	tuiNeutral tuiTone = iota
	tuiAccent
	tuiPositive
	tuiDanger
	tuiMuted
)

const tuiReset = "\x1b[0m"

var tuiColors = func() map[string]string {
	var colors map[string]string
	if err := json.Unmarshal(shared.AppearanceColors, &colors); err != nil {
		panic(err)
	}
	return colors
}()

func supportsTrueColor(value string) bool {
	return strings.EqualFold(value, "truecolor") || strings.EqualFold(value, "24bit")
}

func (s *tui) color(tone tuiTone) string {
	hex, ansi := "", ""
	switch tone {
	case tuiAccent:
		switch s.state.preferences.Color {
		case "pink":
			hex, ansi = tuiColors["pink"], "\x1b[95m"
		case "mauve":
			hex, ansi = tuiColors["mauve"], "\x1b[35m"
		default:
			hex, ansi = tuiColors["blue"], "\x1b[94m"
		}
	case tuiPositive:
		hex, ansi = tuiColors["positive"], "\x1b[92m"
	case tuiDanger:
		hex, ansi = tuiColors["danger"], "\x1b[91m"
	case tuiMuted:
		return "\x1b[2m"
	}
	if s.trueColor && hex != "" {
		rgb, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
		if err == nil {
			return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", rgb>>16, rgb>>8&255, rgb&255)
		}
	}
	return ansi
}

func tuiPad(text string, width int) string {
	text = clipTerminal(text, width)
	return text + strings.Repeat(" ", max(0, width-uniseg.StringWidth(text)))
}

func (s *tui) drawHeader(frame *strings.Builder, width int) {
	brand := "Sing Man " + version
	core, coreTone := "○ "+s.text("Stopped"), tuiMuted
	if !s.hasState || !s.state.coreKnown {
		core = "○ " + s.text("Unavailable")
	} else if s.state.core.Version == "" {
		core = "○ " + s.text("Not installed")
	} else if s.state.core.Running {
		core, coreTone = "● "+s.text("Running"), tuiPositive
	}
	web, webTone := "○ "+s.text("Off"), tuiMuted
	if s.state.web {
		web = "○ " + s.text("Unavailable")
		if s.state.panel.WebUI == "running" {
			web, webTone = "● "+s.text("On"), tuiPositive
		}
	}
	available := width - uniseg.StringWidth(brand)
	right := "sing-box " + core + "  WebUI " + web
	if uniseg.StringWidth(right)+2 > available {
		core, _, _ = strings.Cut(core, " ")
		web, _, _ = strings.Cut(web, " ")
		right = "sing-box " + core + "  WebUI " + web
	}
	fmt.Fprintf(frame, "\x1b[1m%s%s", clipTerminal(brand, width), tuiReset)
	if gap := width - uniseg.StringWidth(brand) - uniseg.StringWidth(right); gap >= 2 {
		fmt.Fprintf(frame, "%ssing-box %s%s%s  WebUI %s%s%s", strings.Repeat(" ", gap),
			s.color(coreTone), core, tuiReset, s.color(webTone), web, tuiReset)
	}
}

func (s *tui) drawTabs(frame *strings.Builder, left, width int) {
	var labels [len(tuiTabs)]string
	total := 2 * (len(labels) - 1)
	for i, tab := range tuiTabs {
		labels[i] = fmt.Sprintf("%d %s", i+1, s.text(tab))
		total += uniseg.StringWidth(labels[i])
	}
	x := left
	fmt.Fprintf(frame, "\x1b[2;%dH", x)
	var underlineAt, underlineWidth int
	for i, label := range labels {
		if total > width {
			label = clipTerminal(label, (width-2*(len(labels)-1))/len(labels))
		}
		size := uniseg.StringWidth(label)
		if i > 0 {
			frame.WriteString("  ")
		}
		if i == s.tab {
			frame.WriteString(s.color(tuiAccent) + "\x1b[1m")
			underlineAt, underlineWidth = x, size
		}
		frame.WriteString(label + tuiReset)
		s.hit(2, x, x+size-1, func() { s.selectTab(i) })
		x += size + 2
	}
	fmt.Fprintf(frame, "\x1b[3;%dH%s%s%s", underlineAt, s.color(tuiAccent), strings.Repeat("━", underlineWidth), tuiReset)
}

type tuiCardLine struct {
	row, first, end, buttonWidth int
	title                        string
	bottom                       bool
}

func tuiButtonWidth(cells []tuiCell, width int) int {
	buttonWidth := 1
	for _, cell := range cells {
		buttonWidth = max(buttonWidth, uniseg.StringWidth(terminalText(cell.label)))
	}
	return min(width, buttonWidth)
}

func tuiCardLines(rows []tuiRow, width int) []tuiCardLine {
	var lines []tuiCardLine
	for index, row := range rows {
		if row.section != "" {
			if len(lines) != 0 {
				lines = append(lines, tuiCardLine{bottom: true})
			}
			lines = append(lines, tuiCardLine{title: row.section})
			continue
		}
		if len(lines) == 0 {
			lines = append(lines, tuiCardLine{title: " "})
		}
		if len(row.cells) == 0 || row.cells[0].value != "" || row.cells[0].profile != "" {
			lines = append(lines, tuiCardLine{row: index})
			continue
		}
		buttonWidth := tuiButtonWidth(row.cells, width)
		perLine := max(1, (width+2)/(buttonWidth+2))
		for first := 0; first < len(row.cells); first += perLine {
			lines = append(lines, tuiCardLine{
				row: index, first: first, end: min(first+perLine, len(row.cells)), buttonWidth: buttonWidth,
			})
		}
	}
	return append(lines, tuiCardLine{bottom: true})
}

func (s *tui) cardEdge(frame *strings.Builder, title string, width int, bottom bool) {
	frame.WriteString(s.color(tuiMuted))
	if bottom {
		frame.WriteString("╰" + strings.Repeat("─", width-2) + "╯")
	} else if strings.TrimSpace(title) == "" {
		frame.WriteString("╭" + strings.Repeat("─", width-2) + "╮")
	} else {
		title = clipTerminal(title, width-7)
		frame.WriteString("╭─ " + tuiReset + "\x1b[1m" + title + tuiReset + s.color(tuiMuted))
		frame.WriteString(" " + strings.Repeat("─", width-5-uniseg.StringWidth(title)) + "╮")
	}
	frame.WriteString(tuiReset)
}

func (s *tui) cardBody(frame *strings.Builder, left, y, width int, focused bool) {
	frame.WriteString(s.color(tuiMuted) + "│" + tuiReset)
	if focused {
		frame.WriteString(s.color(tuiAccent) + "┃" + tuiReset + " ")
	} else {
		frame.WriteString("  ")
	}
	fmt.Fprintf(frame, "\x1b[%d;%dH%s│%s\x1b[%d;%dH", y, left+width-1, s.color(tuiMuted), tuiReset, y, left+3)
}

func (s *tui) layoutCells(frame *strings.Builder, x, y, width, first, selected int, cells []tuiCell, activate func(int)) {
	if len(cells) == 0 {
		return
	}
	for index, cell := range cells {
		label := clipTerminal(cell.label, width)
		padding := width - uniseg.StringWidth(label)
		tone := cell.tone
		if s.busy || cell.action == nil && cell.turn == nil {
			tone = tuiMuted
		}
		frame.WriteString(s.color(tone))
		if first+index == selected {
			if s.trueColor {
				frame.WriteString(strings.Replace(s.color(tuiAccent), "[38;", "[48;", 1) + "\x1b[38;2;30;30;46m")
			} else {
				frame.WriteString("\x1b[7m")
			}
		}
		frame.WriteString(strings.Repeat(" ", padding/2) + label + strings.Repeat(" ", padding-padding/2) + tuiReset)
		s.hit(y, x, x+width-1, func() { activate(first + index) })
		x += width + 2
		if index+1 < len(cells) {
			frame.WriteString("  ")
		}
	}
}

func tuiCardViewport(rows []tuiRow, lines []tuiCardLine, row, col, scroll, height int) (int, int) {
	focus, first, last, title, focusTitle := 0, -1, -1, 0, 0
	for i, line := range lines {
		if line.title != "" {
			title = i
			continue
		}
		if line.bottom || len(rows[line.row].cells) == 0 {
			continue
		}
		if first == -1 {
			first = i
		}
		last = i
		if line.row == row && (line.end == 0 || col >= line.first && col < line.end) {
			focus, focusTitle = i, title
		}
	}
	bottom := max(0, len(lines)-height)
	switch {
	case focus == first:
		scroll = max(0, focus-height+1)
	case focus == last:
		scroll = min(bottom, focus)
	default:
		scroll = min(scroll, focus)
		if focusTitle < scroll && focus-focusTitle < height {
			scroll = focusTitle
		}
		scroll = max(scroll, focus-height+1)
	}
	return min(bottom, max(0, scroll)), focus
}

func (s *tui) drawCards(frame *strings.Builder, left, width, top int) {
	rows := s.activeRows()
	s.clampFocus(rows)
	if width >= 107 && s.tab == 1 && len(s.state.profiles) > 0 && s.hasState {
		split := len(s.state.profiles) + 2
		w := width * 2 / 5
		focus := s.row
		if focus >= split {
			focus = split - 1
			for i, row := range rows[:split] {
				if len(row.cells) > 0 && row.cells[0].profile == s.profile {
					focus = i
					break
				}
			}
		}
		s.drawColumn(frame, left, w, top, rows[:split], 0, focus)
		s.drawColumn(frame, left+w+1, width-w-1, top, rows[split:], split, max(0, s.row-split))
		return
	}
	s.drawColumn(frame, left, width, top, rows, 0, s.row)
}

func (s *tui) drawColumn(frame *strings.Builder, left, width, top int, rows []tuiRow, offset, focusRow int) {
	innerWidth := width - 5
	lines := tuiCardLines(rows, innerWidth)
	active := s.row == offset+focusRow
	previous := 0
	if active {
		previous = s.scroll
	}
	scroll, focus := tuiCardViewport(rows, lines, focusRow, s.col, previous, s.height)
	if active {
		s.scroll = scroll
	}
	for i, line := range lines[scroll:min(scroll+s.height, len(lines))] {
		y := top + i
		fmt.Fprintf(frame, "\x1b[%d;%dH", y, left)
		if line.title != "" || line.bottom {
			s.cardEdge(frame, line.title, width, line.bottom)
			continue
		}
		row := rows[line.row]
		selected := -1
		focused := active && focus == scroll+i && len(row.cells) != 0
		if focused {
			selected = s.col
		}
		s.cardBody(frame, left, y, width, focused)
		x := left + 3
		activate := func(col int) {
			s.row, s.col = offset+line.row, col
			s.activate(row.cells[col])
		}
		if line.end != 0 {
			s.layoutCells(frame, x, y, line.buttonWidth, line.first, selected, row.cells[line.first:line.end], activate)
		} else if len(row.cells) == 0 {
			frame.WriteString(clipTerminal(row.text, innerWidth))
		} else {
			cell := row.cells[0]
			value := clipTerminal(cell.value, innerWidth/2)
			labelWidth := innerWidth
			if value != "" {
				labelWidth -= uniseg.StringWidth(value) + 2
			}
			frame.WriteString(tuiPad(cell.label, labelWidth))
			if value != "" {
				tone := cell.tone
				if s.busy {
					tone = tuiMuted
				}
				frame.WriteString("  " + s.color(tone) + value + tuiReset)
			}
			s.hit(y, x, x+innerWidth-1, func() { activate(0) })
		}
	}
}

const tuiSpinner = "|/-\\"

func (s *tui) writeActivity(frame *strings.Builder, x, y, width int) {
	s.spinnerX, s.spinnerY = x, y
	fmt.Fprintf(frame, "%s%c %s%s", s.color(tuiAccent), tuiSpinner[s.spinnerFrame],
		clipTerminal(s.text(s.activity), width-2), tuiReset)
}

func (s *tui) writeFrame(out io.Writer, frame string) error {
	if frame == s.lastFrame {
		return nil
	}
	_, err := io.WriteString(out, frame)
	if err == nil {
		s.lastFrame = frame
	}
	return err
}

func (s *tui) draw(out io.Writer, width, height int) error {
	s.hits = s.hits[:0]
	s.cursorX, s.cursorY = 0, 0
	s.spinnerX, s.spinnerY = 0, 0
	width = max(1, width-1) // Reserve the terminal's last column to prevent delayed wrap.
	var frame strings.Builder
	preview := s.modal != nil && s.modal.pager && s.modal.title == ""
	if preview {
		frame.WriteString("\x1b[?1000l\x1b[?1006l")
	} else {
		frame.WriteString("\x1b[?1000h\x1b[?1006h")
	}
	frame.WriteString("\x1b[?25l\x1b[H\x1b[2J")
	if height < 10 || width < 27 {
		frame.WriteString(clipTerminal(s.text("Enlarge the terminal or press Ctrl+C to exit"), width))
		return s.writeFrame(out, frame.String())
	}
	s.width, s.height = min(width, 84), height-6
	if width >= 107 && s.tab == 1 && s.modal == nil {
		s.width = min(width, 132)
	}
	left := 1 + (width-s.width)/2
	fmt.Fprintf(&frame, "\x1b[1;%dH", left)
	s.drawHeader(&frame, s.width)
	s.drawTabs(&frame, left, s.width)
	hints := []string{"Enter Apply", "q Exit", "↑↓ Move", "←→ Change", "1–5/Tab Tabs", "s Start/stop", "r Restart"}
	if s.modal == nil && s.tab == 4 {
		s.logPage.title, s.logPage.pager = "Logs", true
		s.drawModal(&frame, left, 5, s.width, s.height, &s.logPage)
		hints = []string{"↑↓ Scroll", "←→ Pan", "PgUp/PgDn Page", "1–5/Tab Tabs", "q Exit"}
	} else if s.modal == nil {
		s.drawCards(&frame, left, s.width, 5)
	} else {
		s.hits = s.hits[:0]
		s.drawModal(&frame, left, 5, s.width, s.height, s.modal)
		hints = []string{"Enter Select", "Esc Close", "Tab Move"}
		if s.modal.pager {
			hints = []string{"Esc/q Close", "↑↓ Scroll", "←→ Pan", "PgUp/PgDn Page"}
			if preview {
				return s.writeFrame(out, frame.String())
			}
		}
	}
	hint := ""
	for _, item := range hints {
		next := strings.TrimSpace(hint + "  " + s.text(item))
		if uniseg.StringWidth(next) > s.width {
			break
		}
		hint = next
	}
	status, tone := s.statusLine(), tuiAccent
	if s.modal != nil && s.modal.warn && s.height < 5 {
		status = s.text("Unsaved. Esc again to discard")
	} else if s.modal != nil && s.modal.err != nil && s.height < 5 {
		status = "✗ " + s.text(s.modal.err.Error())
	}
	switch {
	case strings.HasPrefix(status, "✓"):
		tone = tuiPositive
	case strings.HasPrefix(status, "✗"):
		tone = tuiDanger
	}
	fmt.Fprintf(&frame, "\x1b[%d;%dH", height-1, left)
	if s.showActivity() && s.spinnerX == 0 {
		s.writeActivity(&frame, left, height-1, s.width)
	} else if !s.showActivity() {
		frame.WriteString(s.color(tone) + clipTerminal(status, s.width) + tuiReset)
	}
	fmt.Fprintf(&frame, "\x1b[%d;%dH%s%s%s", height, left, s.color(tuiMuted), hint, tuiReset)
	if s.cursorX > 0 {
		fmt.Fprintf(&frame, "\x1b[%d;%dH\x1b[?25h", s.cursorY, s.cursorX)
	}
	return s.writeFrame(out, frame.String())
}
