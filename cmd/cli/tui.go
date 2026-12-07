package main

import (
	"context"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/rivo/uniseg"
)

var tuiTabs = [...]string{"Kernel", "Configuration", "WebUI", "System"}

type tuiCell struct {
	label   string
	value   string
	tone    tuiTone
	action  func()
	turn    func(int)
	profile string
}

type tuiRow struct {
	text    string
	section string
	cells   []tuiCell
}

type tuiHit struct {
	y, left, right int
	action         func()
}

type tuiResult struct {
	title     string
	lines     []string
	snapshot  *tuiSnapshot
	form      *tuiModal
	draftBind string
	update    string
	exit      bool
	err       error
}

type tuiLog chan string

func (l tuiLog) Write(p []byte) (int, error) {
	select {
	case l <- strings.TrimSpace(string(p[:min(len(p), 1024)])):
	default:
	}
	return len(p), nil
}

type tui struct {
	ctx                context.Context
	cancel             context.CancelFunc
	state              tuiSnapshot
	results            chan tuiResult
	logs               tuiLog
	snapshots          chan tuiSnapshot
	readSnapshot       func(context.Context) tuiSnapshot
	readPending        bool
	refreshAfter       time.Time
	refreshAgain       bool
	hasState           bool
	tabTouched         bool
	busy, quit         bool
	quitWhenReady      bool
	dirty              bool
	tab, row, col      int
	scroll, height     int
	profile            string
	draftBind          string
	feedback           string
	feedbackErr        bool
	activity           string
	nextSpinner        time.Time
	spinnerFrame       int
	spinnerX, spinnerY int
	width              int
	trueColor          bool
	modal              *tuiModal
	hits               []tuiHit
	cursorX, cursorY   int
}

func newTUI(ctx context.Context) *tui {
	ctx, cancel := context.WithCancel(ctx)
	return &tui{
		ctx: ctx, cancel: cancel, dirty: true, results: make(chan tuiResult, 1), logs: make(tuiLog, 1),
		snapshots: make(chan tuiSnapshot, 1), readSnapshot: readTUISnapshot,
		trueColor: supportsTrueColor(os.Getenv("COLORTERM")),
	}
}

func (s *tui) isChinese() bool {
	return menuLocale(s.state.preferences.Language, os.Getenv) == "zh-Hans"
}

func (s *tui) text(message string) string {
	return managementText(s.isChinese(), message)
}

func (s *tui) refresh() {
	if s.readPending {
		return
	}
	s.readPending = true
	go func() {
		state := s.captureSnapshot()
		select {
		case s.snapshots <- state:
		case <-s.ctx.Done():
		}
	}()
}

func (s *tui) captureSnapshot() tuiSnapshot {
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	return s.readSnapshot(ctx)
}

func (s *tui) applySnapshot(snapshot tuiSnapshot) {
	previous, hadState := s.state, s.hasState
	if snapshot.preferences.Theme == "" {
		snapshot.preferences = previous.preferences
	}
	if !hadState && !snapshot.initialized && !s.tabTouched {
		s.selectTab(2)
	}
	s.state, s.hasState = snapshot, true
	if hadState && !s.quitWhenReady {
		s.reportUpdate("core", "sing-box", previous.coreUpdate, snapshot.coreUpdate)
		s.reportUpdate("app", "Sing Man", previous.appUpdate, snapshot.appUpdate)
	}
	if snapshot.initialized {
		s.draftBind = ""
	}
	if s.selectedProfile().id == "" {
		s.profile = snapshot.active
		if s.selectedProfile().id == "" && len(snapshot.profiles) != 0 {
			s.profile = snapshot.profiles[0].id
		}
	}
	if s.tab == 1 && (!hadState || s.profile != "" && len(previous.profiles) != len(snapshot.profiles)) {
		s.focusProfile()
	}
	wait := 5 * time.Second
	if s.busy || snapshot.appUpdate.State == "updating" || snapshot.coreUpdate.State == "updating" {
		wait = time.Second
	}
	s.refreshAfter = time.Now().Add(wait)
}

func (s *tui) collect() bool {
	changed := false
	select {
	case detail := <-s.logs:
		if detail != "" && !s.busy && !s.feedbackErr {
			s.feedback = detail
			changed = true
		}
	default:
	}
	select {
	case snapshot := <-s.snapshots:
		s.readPending = false
		if s.refreshAgain {
			s.refreshAgain = false
			break
		}
		s.applySnapshot(snapshot)
		changed = true
	default:
	}
	select {
	case result := <-s.results:
		s.busy = false
		s.feedback, s.feedbackErr = "Operation completed", false
		if result.err != nil {
			if result.form == nil {
				s.feedback, s.feedbackErr = result.err.Error(), true
			} else {
				s.feedback = ""
			}
		} else if result.update != "" {
			s.feedback = "Update requested"
		} else if result.title != "" {
			s.modal = &tuiModal{title: result.title, lines: result.lines, pager: true}
		}
		s.quit = s.quitWhenReady || result.exit && result.err == nil
		s.refreshAgain = s.readPending
		s.refreshAfter = time.Time{}
		if result.snapshot != nil {
			s.applySnapshot(*result.snapshot)
			// A short job may have completed in a periodic snapshot before the launcher returned.
			switch result.update {
			case "core":
				s.reportUpdate("core", "sing-box", manager.UpdateProgress{}, s.state.coreUpdate)
			case "app":
				s.reportUpdate("app", "Sing Man", manager.UpdateProgress{}, s.state.appUpdate)
			}
		}
		if result.draftBind != "" && !s.state.initialized {
			s.draftBind = result.draftBind
		}
		if result.form != nil && s.modal == result.form {
			if result.err == nil {
				s.modal = nil
			} else {
				s.modal.pending, s.modal.err = false, result.err
			}
		}
		changed = true
	default:
	}
	if !s.quit && !s.readPending && !time.Now().Before(s.refreshAfter) {
		s.refresh()
	}
	return changed
}

func (s *tui) reportUpdate(target, name string, before, after manager.UpdateProgress) {
	if before.State != "updating" && (after.ID == "" || before.ID == after.ID) {
		return
	}
	switch after.State {
	case "installError":
		s.feedback, s.feedbackErr = name+": "+after.Error, true
	case "success", "latest":
		s.feedback, s.feedbackErr = "✓ "+s.updateLine(target, name), false
	}
}

const tuiSpinnerInterval = 120 * time.Millisecond

func (s *tui) task(activity string, run func(context.Context) tuiResult) {
	if s.busy {
		s.feedback, s.feedbackErr = "Another operation is in progress", true
		return
	}
	s.busy = true
	s.activity = activity
	s.feedback, s.feedbackErr = "", false
	s.spinnerFrame = 0
	s.refreshAfter = time.Now()
	s.nextSpinner = s.refreshAfter.Add(tuiSpinnerInterval)
	go func() {
		result := run(s.ctx)
		if result.err == nil && !result.exit && s.ctx.Err() == nil {
			snapshot := s.captureSnapshot()
			result.snapshot = &snapshot
		}
		select {
		case s.results <- result:
		case <-s.ctx.Done():
		}
	}()
}

func (s *tui) execute(activity string, action func(context.Context) error) {
	s.task(activity, func(ctx context.Context) tuiResult { return tuiResult{err: action(ctx)} })
}

func (s *tui) selectTab(index int) {
	s.tab, s.row, s.col, s.scroll = index, 0, 0, 0
	s.tabTouched = true
	if index == 1 {
		s.focusProfile()
	}
}

func (s *tui) focusProfile() {
	if s.profile == "" {
		return
	}
	for i, row := range s.configurationRows() {
		if len(row.cells) == 1 && row.cells[0].profile == s.profile {
			s.row, s.col = i, 0
			return
		}
	}
}

func (s *tui) activeRows() []tuiRow {
	if !s.hasState {
		return []tuiRow{{text: s.text("Loading…")}}
	}
	if s.tab == 0 {
		return s.kernelRows()
	}
	if s.tab == 1 {
		return s.configurationRows()
	}
	if s.tab == 2 {
		return s.webRows()
	}
	return s.systemRows()
}

func (s *tui) clampFocus(rows []tuiRow) {
	s.row = min(s.row, len(rows)-1)
	if len(rows[s.row].cells) == 0 {
		profile := s.profile
		s.moveRow(rows, 1)
		if len(rows[s.row].cells) == 0 {
			s.moveRow(rows, -1)
		}
		s.profile = profile
	}
	s.col = min(s.col, max(0, len(rows[s.row].cells)-1))
}

func (s *tui) moveRow(rows []tuiRow, direction int) {
	for next := s.row + direction; next >= 0 && next < len(rows); next += direction {
		if len(rows[next].cells) != 0 {
			s.row = next
			s.col = min(s.col, len(rows[next].cells)-1)
			if id := rows[next].cells[s.col].profile; id != "" {
				s.profile = id
			}
			return
		}
	}
}

func (s *tui) activate(cell tuiCell, click bool) {
	if s.busy && cell.profile == "" {
		return
	}
	if cell.action != nil {
		cell.action()
	} else if click && cell.turn != nil {
		cell.turn(1)
	}
}

func (s *tui) handle(event tuiInput) {
	s.dirty = true
	if event.key == "pasteCancelled" {
		s.feedback, s.feedbackErr = "Paste cancelled", true
		return
	}
	if event.key == "interrupt" || event.key == "eof" {
		s.quit = true
		return
	}
	if event.key == "mouse" {
		defer func() { s.hits = nil }()
		for _, target := range s.hits {
			if target.y == event.y && event.x >= target.left && event.x <= target.right {
				target.action()
				break
			}
		}
		return
	}
	s.hits = nil
	if s.modal != nil {
		s.handleModal(event)
		return
	}
	switch event.key {
	case "tab":
		s.selectTab((s.tab + 1) % len(tuiTabs))
		return
	case "backtab":
		s.selectTab((s.tab + len(tuiTabs) - 1) % len(tuiTabs))
		return
	case "text":
		switch event.text {
		case "q":
			if s.busy {
				s.quitWhenReady = true
				s.feedback, s.feedbackErr = "Closing after the current operation", false
				return
			}
			s.quit = true
			return
		case "1", "2", "3", "4":
			s.selectTab(int(event.text[0] - '1'))
			return
		case " ", "j", "k":
			event.key = map[string]string{" ": "enter", "j": "down", "k": "up"}[event.text]
		}
	}
	rows := s.activeRows()
	s.clampFocus(rows)
	cells := rows[s.row].cells
	switch event.key {
	case "up", "wheelup":
		s.moveRow(rows, -1)
	case "down", "wheeldown":
		s.moveRow(rows, 1)
	case "pageup", "pagedown":
		direction := 1
		if event.key == "pageup" {
			direction = -1
		}
		for range s.height {
			s.moveRow(rows, direction)
		}
	case "left", "right":
		if len(cells) == 0 {
			return
		}
		direction := 1
		if event.key == "left" {
			direction = -1
		}
		if cell := cells[s.col]; cell.turn != nil {
			if !s.busy {
				cell.turn(direction)
			}
		} else {
			s.col = max(0, min(len(cells)-1, s.col+direction))
		}
	case "enter":
		if len(cells) != 0 {
			s.activate(cells[s.col], false)
		}
	}
}

func terminalText(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, value)
}

func clipTerminal(value string, width int) string {
	value = terminalText(value)
	if width <= 0 {
		return ""
	}
	if uniseg.StringWidth(value) <= width {
		return value
	}
	g := uniseg.NewGraphemes(value)
	end, used := 0, 0
	for g.Next() {
		used += g.Width()
		if used > width-1 {
			break
		}
		_, end = g.Positions()
	}
	return value[:end] + "…"
}

func (s *tui) hit(y, left, right int, action func()) {
	s.hits = append(s.hits, tuiHit{y: y, left: left, right: right, action: action})
}
