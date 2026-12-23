package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/rivo/uniseg"
)

type tuiField struct {
	label, value, initial string
	choices               []string
	cursor                int
	password, optional    bool
}

type tuiModal struct {
	title, message, accept string
	activity               string
	fields                 []tuiField
	focus                  int
	submit                 func(context.Context, []string) tuiResult
	confirm                func()
	pending                bool
	inputs                 [3]tuiField
	err                    error
	pager                  bool
	danger                 bool
	lines                  []string
	scroll, horizontal     int
	maxLineWidth           int
}

func (s *tui) form(title, activity string, fields []tuiField, submit func(context.Context, []string) tuiResult) {
	for i := range fields {
		fields[i].initial = fields[i].value
		fields[i].cursor = len(fields[i].value)
	}
	s.modal = &tuiModal{title: title, accept: "Save", activity: activity, fields: fields, submit: submit}
}

func (s *tui) confirm(title, target string, action func()) {
	verb, _, _ := strings.Cut(title, " ")
	s.modal = &tuiModal{
		title: title, message: target, accept: verb, confirm: action,
	}
}

func (s *tui) modalButton(index int) {
	modal := s.modal
	if modal.pending {
		return
	}
	if index == 0 {
		s.modal = nil
		return
	}
	if s.busy {
		return
	}
	if !modal.canSubmit() {
		return
	}
	if modal.confirm != nil {
		s.modal = nil
		modal.confirm()
		return
	}
	values := make([]string, len(modal.fields))
	for i, field := range modal.fields {
		values[i] = field.value
	}
	modal.pending, modal.err = true, nil
	s.task(modal.activity, func(ctx context.Context) tuiResult {
		result := modal.submit(ctx, values)
		result.form = modal
		return result
	})
}

func (m *tuiModal) canSubmit() bool {
	if m.pending {
		return false
	}
	if m.confirm != nil {
		return true
	}
	for _, field := range m.fields {
		if !field.optional && (field.value == "" || !field.password && strings.TrimSpace(field.value) == "") {
			return false
		}
	}
	return m.dirty()
}

func (m *tuiModal) dirty() bool {
	for _, f := range m.fields {
		if len(f.choices) == 0 && f.value != f.initial {
			return true
		}
	}
	for _, f := range m.inputs {
		if f.value != "" {
			return true
		}
	}
	return false
}

func (m *tuiModal) turnSource(step int) {
	f := &m.fields[0]
	old := slices.Index(f.choices, f.value)
	next := (old + step + len(f.choices)) % len(f.choices)
	m.inputs[old] = m.fields[2]
	f.value = f.choices[next]
	m.fields[1].optional = f.value == "local"
	input := m.inputs[next]
	input.label = "Configuration file"
	if f.value != "local" {
		input.label = "Subscription URL"
	}
	m.inputs[next] = tuiField{}
	m.fields[2] = input
	m.err = nil
}

func (s *tui) handleModal(event tuiInput) {
	modal := s.modal
	if modal.pending {
		return
	}
	if event.key == "escape" && modal.dirty() {
		modal.focus = len(modal.fields)
		return
	}
	if event.key == "escape" || modal.pager && event.key == "text" && event.text == "q" {
		s.modal = nil
		return
	}
	if modal.pager {
		modal.scrollPage(event, s.width, s.height)
		return
	}
	if modal.focus == 0 && len(modal.fields) > 0 && len(modal.fields[0].choices) > 0 {
		switch event.key {
		case "left":
			modal.turnSource(-1)
			return
		case "right", "enter":
			modal.turnSource(1)
			return
		case "text":
			if event.text == " " {
				modal.turnSource(1)
			}
			return
		case "up", "down", "tab", "backtab":
		default:
			return
		}
	}
	fields := len(modal.fields)
	switch event.key {
	case "up", "backtab":
		modal.focus = (modal.focus + fields + 1) % (fields + 2)
		return
	case "down", "tab":
		modal.focus = (modal.focus + 1) % (fields + 2)
		return
	case "enter":
		if modal.focus >= fields {
			s.modalButton(modal.focus - fields)
		} else if modal.focus+1 == fields {
			modal.focus = fields + 1
		} else {
			modal.focus++
		}
		return
	}
	if modal.focus >= fields {
		if event.key == "left" {
			modal.focus = fields
		} else if event.key == "right" {
			modal.focus = fields + 1
		}
		return
	}
	modal.fields[modal.focus].edit(event)
}

func (field *tuiField) edit(event tuiInput) {
	previous, next := 0, len(field.value)
	g := uniseg.NewGraphemes(field.value)
	for g.Next() {
		from, end := g.Positions()
		if end <= field.cursor {
			previous = from
		} else {
			next = end
			break
		}
	}
	switch event.key {
	case "left":
		field.cursor = previous
	case "right":
		field.cursor = next
	case "home":
		field.cursor = 0
	case "end":
		field.cursor = len(field.value)
	case "backspace":
		field.value = field.value[:previous] + field.value[field.cursor:]
		field.cursor = previous
	case "delete":
		field.value = field.value[:field.cursor] + field.value[next:]
	case "text", "paste":
		text := terminalText(event.text)
		if len(field.value)+len(text) > maxTUIInput {
			return
		}
		field.value = field.value[:field.cursor] + text + field.value[field.cursor:]
		field.cursor += len(text)
	}
	// Editing can join adjacent graphemes across the cursor.
	g = uniseg.NewGraphemes(field.value)
	for g.Next() {
		from, end := g.Positions()
		if from < field.cursor && field.cursor < end {
			field.cursor = end
			break
		}
	}
}

func (field tuiField) window(width int) (text string, caret int) {
	left, right := terminalText(field.value[:field.cursor]), terminalText(field.value[field.cursor:])
	if field.password {
		left = strings.Repeat("•", uniseg.GraphemeClusterCount(left))
		right = strings.Repeat("•", uniseg.GraphemeClusterCount(right))
	}
	caret, text = uniseg.StringWidth(left), left
	rightWidth := uniseg.StringWidth(right)
	firstRight := 0
	rightGraphemes := uniseg.NewGraphemes(right)
	if rightGraphemes.Next() {
		firstRight = rightGraphemes.Width()
	}
	g := uniseg.NewGraphemes(left)
	for (caret >= width || caret+rightWidth > width && caret+firstRight >= width) && g.Next() {
		caret -= g.Width()
		_, end := g.Positions()
		text = left[end:]
	}
	return clipTerminal(text+right, width), caret
}

func skipTerminal(value string, offset int) string {
	value = terminalText(value)
	if offset == 0 {
		return value
	}
	used := 0
	g := uniseg.NewGraphemes(value)
	for g.Next() {
		from, _ := g.Positions()
		if used >= offset {
			return value[from:]
		}
		used += g.Width()
	}
	return ""
}

func (s *tui) drawModal(frame *strings.Builder, left, top, cardWidth, height int, modal *tuiModal) {
	width, x, y := cardWidth-5, left+3, top
	fmt.Fprintf(frame, "\x1b[%d;%dH", y, left)
	title, cancel := s.text(modal.title), "Cancel"
	if modal.dirty() {
		cancel = "Discard"
		title += "  " + s.text("Unsaved changes")
	}
	closable := modal.pager && modal == s.modal
	if closable {
		title = clipTerminal(title, cardWidth-10)
	}
	s.cardEdge(frame, title, cardWidth, false)
	if closable {
		closeX := left + cardWidth - 7
		fmt.Fprintf(frame, "\x1b[%d;%dH%s[ × ]%s", y, closeX, s.color(tuiAccent), tuiReset)
		s.hit(y, closeX, closeX+4, func() { s.modalButton(0) })
	}
	line := func(focused bool) {
		y++
		fmt.Fprintf(frame, "\x1b[%d;%dH", y, left)
		s.cardBody(frame, left, y, cardWidth, focused)
	}
	defer func() {
		fmt.Fprintf(frame, "\x1b[%d;%dH", y+1, left)
		s.cardEdge(frame, "", cardWidth, true)
	}()
	if modal.pager {
		rows := max(1, height-2)
		modal.scroll = min(modal.scroll, max(0, len(modal.lines)-rows))
		if modal.maxLineWidth == 0 {
			for _, text := range modal.lines {
				modal.maxLineWidth = max(modal.maxLineWidth, uniseg.StringWidth(terminalText(text)))
			}
		}
		modal.horizontal = min(modal.horizontal, max(0, modal.maxLineWidth-width))
		for _, text := range modal.lines[modal.scroll:min(modal.scroll+rows, len(modal.lines))] {
			line(false)
			frame.WriteString(clipTerminal(skipTerminal(text, modal.horizontal), width))
		}
		return
	}
	if len(modal.fields) == 0 {
		line(false)
		frame.WriteString(clipTerminal(modal.message, width))
	}
	status := modal.pending || modal.err != nil
	fieldRows := max(1, height-3)
	if status && height >= 5 {
		fieldRows--
	}
	first := max(0, min(len(modal.fields)-fieldRows, modal.focus-fieldRows+1))
	shown := modal.fields[first:min(first+fieldRows, len(modal.fields))]
	for index, field := range shown {
		position := index + first
		line(modal.focus == position)
		prefix := min(24, width/3) + 1
		label := tuiPad(s.text(field.label), prefix-1)
		if len(field.choices) > 0 {
			value := "‹ " + s.text(sourceLabels[slices.Index(field.choices, field.value)]) + " ›"
			if uniseg.StringWidth(value)+prefix > width {
				prefix = 0
			} else {
				frame.WriteString(label + " ")
			}
			frame.WriteString(s.color(tuiAccent) + clipTerminal(value, width-prefix) + tuiReset)
			if !modal.pending {
				s.hit(y, x, x+width-1, func() { modal.focus = position; modal.turnSource(1) })
			}
			continue
		}
		value, caret := field.window(width - prefix)
		fmt.Fprintf(frame, "%s %s", label, value)
		if !modal.pending && modal.focus == position {
			s.cursorX, s.cursorY = x+prefix+caret, y
		}
		if !modal.pending {
			s.hit(y, x, x+width-1, func() { modal.focus = position })
		}
	}
	if status && height >= 5 {
		line(false)
		if modal.pending {
			s.writeActivity(frame, x, y, width)
		} else {
			frame.WriteString(s.color(tuiDanger) + clipTerminal("✗ "+s.text(modal.err.Error()), width) + tuiReset)
		}
	}
	line(modal.focus >= len(modal.fields))
	cells := []tuiCell{s.button(cancel, func() { s.modal = nil }), s.button(modal.accept, func() { s.modalButton(1) })}
	cells[1].tone = tuiAccent
	if !modal.canSubmit() {
		cells[1].action = nil
	}
	if modal.danger {
		cells[1].tone = tuiDanger
	}
	s.layoutCells(frame, x, y, tuiButtonWidth(cells, (width-2)/2), 0, modal.focus-len(modal.fields), cells, s.modalButton)
}

func (modal *tuiModal) scrollPage(event tuiInput, width, height int) {
	switch event.key {
	case "up", "wheelup":
		modal.scroll--
	case "down", "wheeldown":
		modal.scroll++
	case "pageup":
		modal.scroll -= max(1, height-2)
	case "pagedown":
		modal.scroll += max(1, height-2)
	case "home":
		modal.scroll, modal.horizontal = 0, 0
	case "end":
		modal.scroll = len(modal.lines)
	case "left":
		modal.horizontal = max(0, modal.horizontal-8)
	case "right":
		modal.horizontal = min(modal.horizontal+8, max(0, modal.maxLineWidth-(width-5)))
	}
	modal.scroll = max(0, min(modal.scroll, max(0, len(modal.lines)-max(1, height-2))))
	return
}
