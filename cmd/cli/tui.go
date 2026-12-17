package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/rivo/uniseg"
)

var tuiTabs = [...]string{"Kernel", "Configuration", "WebUI", "App", "Logs"}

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
	title    string
	lines    []string
	snapshot *tuiSnapshot
	form     *tuiModal

	preferences bool
	update      string
	exit        bool
	err         error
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
	ctx          context.Context
	cancel       context.CancelFunc
	state        tuiSnapshot
	results      chan tuiResult
	logs         tuiLog
	snapshots    chan tuiSnapshot
	readSnapshot func(context.Context) tuiSnapshot
	readPending  bool
	events       <-chan string
	refreshAfter time.Time
	refreshAgain bool
	hasState     bool

	busy, quit     bool
	quitWhenReady  bool
	dirty          bool
	tab, row, col  int
	scroll, height int
	lastFrame      string
	logPage        tuiModal

	profile                                 string
	profileIndex, profileStart, profilePage int
	nextProfileTime                         time.Time
	profileTimes                            []profileStamp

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
	logs := s.tab == 4
	go func() {
		state := s.captureSnapshot(logs)
		select {
		case s.snapshots <- state:
		case <-s.ctx.Done():
		}
	}()
}

func (s *tui) captureSnapshot(logs bool) (snapshot tuiSnapshot) {
	defer func() {
		if recover() != nil {
			snapshot.err = errors.New("Could not read status")
		}
	}()
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	snapshot = s.readSnapshot(ctx)
	if logs {
		snapshot.lines = manager.Logs(ctx)
		if snapshot.lines == nil {
			snapshot.lines = []string{}
		}
	}
	return snapshot
}

func (s *tui) applySnapshot(snapshot tuiSnapshot) {
	previous, hadState := s.state, s.hasState
	if snapshot.preferences.Theme == "" {
		snapshot.preferences = previous.preferences
	}
	s.state, s.hasState = snapshot, true
	if snapshot.lines != nil {
		p := &s.logPage
		if p.scroll+max(1, s.height-2) >= len(p.lines) {
			p.scroll = len(snapshot.lines)
		}
		p.lines, p.title, p.pager, p.maxLineWidth = snapshot.lines, "Logs", true, 0
	}
	if hadState && !s.quitWhenReady {
		s.reportUpdate("core", "sing-box", previous.coreUpdate, snapshot.coreUpdate)
		s.reportUpdate("app", "Sing Man", previous.appUpdate, snapshot.appUpdate)
	}
	if s.selectedProfile().ID == "" {
		s.profile = snapshot.active
		if s.selectedProfile().ID == "" && len(snapshot.profiles) != 0 {
			s.profile = snapshot.profiles[0].ID
		}
	}
	if s.tab == 1 && (!hadState || s.profile != "" && len(previous.profiles) != len(snapshot.profiles)) {
		s.focusProfile()
	}
	wait := 5 * time.Second
	if s.events != nil && s.tab != 4 && snapshot.err == nil {
		wait = 60 * time.Second
	}
	if s.busy || snapshot.appUpdate.State == "updating" || snapshot.coreUpdate.State == "updating" {
		wait = time.Second
	}
	s.refreshAfter = time.Now().Add(wait)
}

func (s *tui) collect() bool {
	changed, preferences := false, false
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
		changed = s.modal == nil || !s.modal.pager
	default:
	}
	select {
	case result := <-s.results:
		s.busy = false
		s.feedback, s.feedbackErr = "", false
		if result.err != nil {
			if result.form == nil {
				s.feedback, s.feedbackErr = s.text(result.err.Error()), true
			} else {
				s.feedback = ""
			}
		} else if result.update != "" {
			s.feedback = "Update requested"
		} else if result.title != "" || result.lines != nil {
			s.modal = &tuiModal{title: result.title, lines: result.lines, pager: true}
		}
		s.quit = s.quitWhenReady || result.exit && result.err == nil
		s.refreshAgain = s.readPending
		preferences = result.preferences
		if !preferences || s.readPending {
			s.refreshAfter = time.Time{}
		}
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
		if result.form == nil && s.modal != nil && s.modal.pending {
			s.modal.pending = false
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
	// Leave invalidations queued until older command and snapshot results have been applied.
	if !s.busy && !s.readPending {
		state := false
		for range cap(s.events) {
			select {
			case kind, ok := <-s.events:
				if !ok {
					s.events = nil
				}
				if kind == change.Preferences {
					preferences = true
				} else {
					state = true
				}
			default:
			}
		}
		if state {
			s.refreshAfter = time.Time{}
		} else if preferences {
			if value, err := readPreferences(); err == nil {
				s.state.preferences = value
				changed = true
			} else {
				s.refreshAfter = time.Time{}
			}
		}
	}
	if !s.quit && !s.readPending && !time.Now().Before(s.refreshAfter) {
		s.refresh()
	}
	return changed || !s.nextProfileTime.IsZero() && !time.Now().Before(s.nextProfileTime)
}

func (s *tui) reportUpdate(target, name string, before, after manager.UpdateProgress) {
	if before.State != "updating" && (after.ID == "" || before.ID == after.ID) {
		return
	}
	switch after.State {
	case "installError":
		s.feedback, s.feedbackErr = name+": "+after.Error, true
	case "success", "latest":
		if target == "app" && s.tab != 3 || target == "core" && s.tab != 0 {
			s.feedback, s.feedbackErr = "✓ "+s.updateLine(target, name), false
		} else {
			s.feedback, s.feedbackErr = "", false
		}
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
	s.nextSpinner = time.Now().Add(tuiSpinnerInterval)
	if next := time.Now().Add(time.Second); s.refreshAfter.After(next) {
		s.refreshAfter = next
	}
	go func() {
		result := func() (r tuiResult) {
			defer func() {
				if recover() != nil {
					r.err = errors.New("Operation failed")
				}
			}()
			return run(s.ctx)
		}()
		if result.err == nil && !result.preferences && !result.exit && s.ctx.Err() == nil {
			snapshot := s.captureSnapshot(false)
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

	if index == 4 {
		s.refreshAfter = time.Time{}
		if s.readPending {
			s.refreshAgain = true
		}
	}
	if index == 1 {
		s.focusProfile()
	}
}

func (s *tui) focusProfile() {
	if s.selectedProfile().ID != "" {
		s.row, s.col = 1, 0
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
		s.moveRow(rows, 1)
		if len(rows[s.row].cells) == 0 {
			s.moveRow(rows, -1)
		}
	}
	s.col = min(s.col, max(0, len(rows[s.row].cells)-1))
}

func (s *tui) moveRow(rows []tuiRow, direction int) {
	for next := s.row + direction; next >= 0 && next < len(rows); next += direction {
		if len(rows[next].cells) != 0 {
			s.row = next
			s.col = min(s.col, len(rows[next].cells)-1)
			return
		}
	}
}

func (s *tui) activate(cell tuiCell) {
	if s.busy {
		return
	}
	if cell.action != nil {
		cell.action()
	} else if cell.turn != nil {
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
		case "s", "r":
			kind := "toggle"
			if event.text == "r" {
				kind = "restart"
			}
			s.activate(s.serviceButton(kind))
			return
		case "1", "2", "3", "4", "5":
			s.selectTab(int(event.text[0] - '1'))
			return
		case " ", "j", "k":
			event.key = map[string]string{" ": "enter", "j": "down", "k": "up"}[event.text]
		}
	}
	if s.tab == 4 {
		s.logPage.scrollPage(event, s.width, s.height)
		return
	}
	rows := s.activeRows()
	s.clampFocus(rows)
	cells := rows[s.row].cells
	if s.tab == 1 && len(s.state.profiles) > 0 {
		if s.row == 2 && (event.key == "escape" || event.key == "left" && s.col == 0 || event.key == "up") {
			s.focusProfile()
			return
		}
		if s.row == 1 {
			step := 0
			switch event.key {
			case "right":
				s.row, s.col = 2, 0
				return
			case "up", "wheelup":
				step = -1
			case "down", "wheeldown":
				step = 1
			case "pageup":
				step = -max(1, s.profilePage)
			case "pagedown":
				step = max(1, s.profilePage)
			}
			if step != 0 {
				i := max(0, min(len(s.state.profiles)-1, s.profileIndex+step))
				if i == s.profileIndex && event.key == "down" {
					s.row, s.col = 2, 0
					return
				}
				s.profileIndex, s.profile = i, s.state.profiles[i].ID
				return
			}
		}
	}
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
			s.activate(cells[s.col])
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
