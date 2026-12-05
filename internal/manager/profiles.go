package manager

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/store"
)

func LocalState() (State, error) {
	return readState()
}

func ProfileContent(id string) ([]byte, error) {
	cache, err := loadProfileCache(id)
	return cache.Raw, err
}

var profileIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type profile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Address   string `json:"address,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	AllPorts  bool   `json:"allPorts,omitempty"`
	LogLevel  string `json:"logLevel,omitempty"`
}

func (state State) profile(id string) (profile, int) {
	for index, item := range state.Profiles {
		if item.ID == id {
			return item, index
		}
	}
	return profile{}, -1
}

func (state State) needsConfiguration() bool {
	return state.Hash == "" && (state.Managed || state.ProfileRequired)
}

func profileCachePath(id string) string {
	return filepath.Join(ConfigDir, "profiles", id+".json")
}

func loadProfileCache(id string) (profileCache, error) {
	if id == "" {
		return profileCache{}, nil
	}
	if !profileIDPattern.MatchString(id) {
		return profileCache{}, errors.New("invalid profile ID")
	}
	cache, err := store.Read[profileCache](profileCachePath(id))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return cache, err
}

func saveProfileCache(id string, cache profileCache) error {
	if !profileIDPattern.MatchString(id) {
		return errors.New("invalid profile ID")
	}
	path := profileCachePath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return store.WriteJSON(path, cache)
}

func (m Manager) manageProfile(ctx context.Context, state State, core platform.Core, input command) error {
	current, index := state.profile(input.ID)
	ready := state.Adopted && core.Package && core.Version != ""
	switch input.Kind {
	case "importProfile":
		if !ready || !json.Valid(input.Raw) {
			return errors.New("install and manage sing-box before importing a configuration")
		}
		name := strings.TrimSpace(input.Name)
		if name == "" || utf8.RuneCountInString(name) > 128 {
			return errors.New("profile name must contain 1 to 128 characters")
		}
		created := profile{ID: newProfileID(), Name: name}
		return m.applyConfiguration(ctx, state, core, input, created.ID, &created)
	case "saveProfile":
		name := strings.TrimSpace(input.Name)
		if name == "" || utf8.RuneCountInString(name) > 128 {
			return errors.New("profile name must contain 1 to 128 characters")
		}
		address, err := configuration.SubscriptionURL(strings.TrimSpace(input.Address))
		if err != nil {
			return err
		}
		if input.ID != "" {
			if index < 0 {
				return errors.New("profile not found")
			}
			state.Profiles[index].Name, state.Profiles[index].Address = name, address.String()
			return saveState(state)
		}
		id := input.RequestID
		if id == "" {
			id = newProfileID()
		}
		if !profileIDPattern.MatchString(id) {
			return errors.New("invalid profile ID")
		}
		if existing, index := state.profile(id); index >= 0 {
			if existing.Name == name && existing.Address == address.String() {
				return nil
			}
			return errors.New("profile ID is already in use")
		}
		created := profile{ID: id, Name: name, Address: address.String()}
		if ready && state.ActiveProfileID == "" {
			return m.applyConfiguration(ctx, state, core, input, id, &created)
		}
		if ready {
			if err := safeConfig(core.Config); err != nil {
				return err
			}
			raw, err := downloadConfiguration(ctx, created.Address)
			if err != nil {
				return err
			}
			if _, err := prepareConfiguration(ctx, core, raw, false, ""); err != nil {
				return err
			}
			if err := saveProfileCache(id, profileCache{Raw: raw}); err != nil {
				return err
			}
			created.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		} else {
			if err := restoreFile(profileCachePath(id), nil); err != nil {
				return err
			}
			if state.ActiveProfileID == "" {
				state.ActiveProfileID = id
			}
		}
		state.Profiles = append(state.Profiles, created)
		return saveState(state)
	case "selectProfile":
		if index < 0 {
			return errors.New("profile not found")
		}
		if input.ID == state.ActiveProfileID {
			return nil
		}
		if !ready {
			if state.Adopted {
				return errors.New("install sing-box before switching profiles")
			}
			state.ActiveProfileID = input.ID
			return saveState(state)
		}
		return m.applyConfiguration(ctx, state, core, input, input.ID, nil)
	case "removeProfile":
		if index < 0 {
			return nil
		}
		before := state
		state.Profiles = slices.Delete(slices.Clone(state.Profiles), index, index+1)
		if input.ID == state.ActiveProfileID {
			if core.Running {
				return errors.New("stop sing-box before deleting the selected profile")
			}
			state.ActiveProfileID = ""
			cache, err := loadProfileCache(current.ID)
			if err != nil {
				return err
			}
			if before.Adopted && (cache.Raw != nil || state.needsConfiguration()) {
				state.Hash, state.ProfileRequired = "", true
				if err := removeActiveConfiguration(ctx, core, before, state); err != nil {
					return err
				}
			} else if err := saveState(state); err != nil {
				return err
			}
		} else if err := saveState(state); err != nil {
			return err
		}
		// An unreferenced cache cannot be previewed or selected.
		os.Remove(profileCachePath(current.ID))
	}
	return nil
}

func newProfileID() string {
	var bytes [16]byte
	rand.Read(bytes[:])
	bytes[6], bytes[8] = bytes[6]&0x0f|0x40, bytes[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
}
