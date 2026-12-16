package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const windowPlacementFile = "runtime/window.json"

type windowPlacement struct {
	Screen    string           `json:"screen"`
	Bounds    application.Rect `json:"bounds"`
	Maximised bool             `json:"maximised"`
}

func fitWindowBounds(placement windowPlacement, screen *application.Screen) application.Rect {
	area := screen.WorkArea
	width := min(max(placement.Bounds.Width, 320), area.Width)
	height := min(max(placement.Bounds.Height, 350), area.Height)
	x, y := placement.Bounds.X, placement.Bounds.Y
	if placement.Screen != screen.ID {
		x, y = (area.Width-width)/2, (area.Height-height)/2
	}
	return application.Rect{
		X: area.X + min(max(x, 0), area.Width-width), Y: area.Y + min(max(y, 0), area.Height-height),
		Width: width, Height: height,
	}
}

func (b *Backend) restoreWindowPlacement(window *application.WebviewWindow) {
	data, err := os.ReadFile(filepath.Join(b.dir, windowPlacementFile))
	if err != nil {
		return
	}
	var placement windowPlacement
	if json.Unmarshal(data, &placement) != nil || placement.Bounds.Width <= 0 || placement.Bounds.Height <= 0 {
		return
	}
	screen := b.app.Screen.GetPrimary()
	for _, candidate := range b.app.Screen.GetAll() {
		if candidate.ID == placement.Screen {
			screen = candidate
			break
		}
	}
	if screen == nil || screen.WorkArea.Width <= 0 || screen.WorkArea.Height <= 0 {
		return
	}
	b.normalWindow.Store(&placement)
	window.SetBounds(fitWindowBounds(placement, screen))
	if placement.Maximised {
		window.Maximise()
	}
}

func (b *Backend) rememberWindowBounds(window *application.WebviewWindow) {
	if window.IsMinimised() || window.IsMaximised() {
		return
	}
	screen, err := window.GetScreen()
	if err != nil || screen == nil {
		return
	}
	bounds := window.Bounds()
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return
	}
	bounds.X -= screen.WorkArea.X
	bounds.Y -= screen.WorkArea.Y
	b.normalWindow.Store(&windowPlacement{Screen: screen.ID, Bounds: bounds})
}

func (b *Backend) saveWindowPlacement() {
	window := b.window.Load()
	if window == nil {
		return
	}
	b.rememberWindowBounds(window)
	if normal := b.normalWindow.Load(); normal != nil {
		placement := *normal
		if !window.IsMinimised() {
			placement.Maximised = window.IsMaximised()
		}
		if err := b.save(windowPlacementFile, placement); err != nil {
			b.app.Logger.Warn("could not save window placement", "error", err)
		}
	}
}
