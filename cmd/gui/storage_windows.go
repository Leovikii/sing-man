package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"github.com/Leovikii/sing-man/internal/configuration"
)

func (s State) index() configuration.ProfileIndex {
	return configuration.ProfileIndex{Active: s.Active, Profiles: s.Profiles}
}

func (b *Backend) loadDesktop() error {
	cfg, err := configuration.ReadSettings(filepath.Join(b.dir, "settings.json"))
	if err != nil {
		return err
	}
	if cfg.Windows != nil {
		if cfg.Windows.CloseAction != "" {
			b.state.CloseAction = cfg.Windows.CloseAction
		}
		if cfg.Windows.AutoConnect != "" {
			b.state.AutoConnect = cfg.Windows.AutoConnect
		}
	}
	b.state.Accelerate, b.state.Preview, b.state.AppPreview = cfg.Updates.Accelerate, cfg.Updates.CorePreview, cfg.Updates.AppPreview
	b.state.Overrides, b.prefs = cfg.Overrides.Enabled, cfg.Appearance
	if err := os.MkdirAll(filepath.Join(b.dir, "runtime"), 0700); err != nil {
		return err
	}
	if err = b.recoverProfiles(); err != nil {
		return err
	}
	idx, err := configuration.ReadIndex(b.dir)
	if err != nil {
		return err
	}
	b.state.Active, b.state.Profiles = idx.Active, idx.Profiles
	for i := range b.state.Profiles {
		p := &b.state.Profiles[i]
		p.Raw, err = configuration.ReadProfile(b.dir, p.ID)
		if err != nil {
			continue
		}
		if p.ID == idx.Active {
			p.ReadCapabilities()
		} else {
			releaseArchive(p)
		}
	}
	return nil
}

// Preserve conflict detection without keeping every inactive document in memory.
func releaseArchive(p *Profile) {
	p.ArchiveRevision = configuration.ProfileRevision(p.Raw)
	p.Raw = nil
}

func (b *Backend) initializeStartup(set func(bool) error) error {
	if _, err := os.Stat(filepath.Join(b.dir, "settings.json")); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := set(true); err != nil {
		return err
	}
	b.autostart.Store(true)
	return b.saveDesktopSettings(b.state)
}

func (b *Backend) saveDesktopSettings(state State) error {
	b.prefsWrite.Lock()
	defer b.prefsWrite.Unlock()
	return b.writeDesktopSettings(&state, nil)
}

// The caller serializes both preference and operational writes with prefsWrite.
func (b *Backend) writeDesktopSettings(state *State, prefs *Preferences) error {
	cfg, err := configuration.ReadSettings(filepath.Join(b.dir, "settings.json"))
	if err != nil {
		return err
	}
	if state != nil || cfg.Windows == nil {
		if state == nil {
			b.mu.Lock()
			current := b.state
			b.mu.Unlock()
			state = &current
		}
		cfg.Windows = &configuration.WindowsSettings{AutoConnect: state.AutoConnect, CloseAction: state.CloseAction}
		cfg.Updates.AppPreview, cfg.Updates.CorePreview, cfg.Updates.Accelerate = state.AppPreview, state.Preview, state.Accelerate
		cfg.Overrides.Enabled = state.Overrides
	}
	if prefs != nil {
		cfg.Appearance = *prefs
	} else {
		b.mu.Lock()
		cfg.Appearance = b.prefs
		b.mu.Unlock()
	}
	return b.save("settings.json", cfg)
}

type profileUndo struct {
	Index configuration.ProfileIndex
	ID    string
	Raw   []byte
}

const profilePending = "runtime/profiles.pending"

func (b *Backend) recoverProfiles() error {
	path := filepath.Join(b.dir, profilePending)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var undo profileUndo
	if err = json.Unmarshal(data, &undo); err != nil {
		return err
	}
	if err = configuration.WriteProfile(b.dir, undo.ID, undo.Raw); err != nil {
		return err
	}
	if err = undo.Index.Save(b.dir); err != nil {
		return err
	}
	return os.Remove(path)
}

func (b *Backend) commitDesktop(before, next State, id string) error {
	if before.Overrides != next.Overrides {
		return b.saveDesktopSettings(next)
	}
	prev, idx := before.index(), next.index()
	if reflect.DeepEqual(prev, idx) {
		return nil
	}
	// A command can change the contents of only its target document.
	if id == "" {
		return idx.Save(b.dir)
	}
	old, beforeIndex := prev.Find(id)
	current, afterIndex := idx.Find(id)
	if beforeIndex >= 0 && afterIndex >= 0 && bytes.Equal(old.Raw, current.Raw) {
		return idx.Save(b.dir)
	}
	undo := profileUndo{Index: prev, ID: id, Raw: old.Raw}
	disk, err := configuration.ReadProfile(b.dir, undo.ID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !bytes.Equal(disk, undo.Raw) {
		return errors.New("configuration changed outside Sing Man")
	}
	if err = b.save(profilePending, undo); err != nil {
		return err
	}
	if err = configuration.WriteProfile(b.dir, undo.ID, current.Raw); err == nil {
		err = idx.Save(b.dir)
	}
	if err == nil {
		err = os.Remove(filepath.Join(b.dir, profilePending))
	}
	if err != nil {
		return errors.Join(err, b.recoverProfiles())
	}
	return nil
}
