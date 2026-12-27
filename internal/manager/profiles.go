package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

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

type profile = configuration.Profile

func (state State) profileIndex() configuration.ProfileIndex {
	return configuration.ProfileIndex{Active: state.ActiveProfileID, Profiles: state.Profiles}
}
func (state State) profile(id string) (profile, int) { return state.profileIndex().Find(id) }
func (input Command) profileRequest() configuration.ProfileRequest {
	raw := input.Raw
	if input.Content != "" {
		raw = []byte(input.Content)
	}
	return configuration.ProfileRequest{ExpectedProfile: input.ExpectedProfile, Previews: input.previews, PreviewDigest: input.PreviewDigest, Kind: input.Kind, ID: input.ID, RequestID: input.RequestID, Name: input.Name, Source: input.Source, Address: input.Address, Content: raw}
}

func (state State) needsConfiguration() bool {
	return state.Hash == "" && state.ProfileRequired
}

// Only trust an external configuration captured before taking over sing-box.
func externalConfig(path string, raw []byte) bool {
	var doc struct{ Inbounds []json.RawMessage }
	if json.Unmarshal(raw, &doc) != nil || len(doc.Inbounds) == 0 {
		return false
	}
	origin, err := store.Read[coreOrigin](coreOriginPath)
	return err == nil && origin.Path == path && bytes.Equal(origin.Content, raw)
}

func (state State) CanStart(path string) bool {
	if state.needsConfiguration() || !fileExists(path) {
		return false
	}
	if state.ActiveProfileID != "" {
		return fileExists(filepath.Join(ConfigDir, "profiles", state.ActiveProfileID+".json"))
	}
	if !state.Managed || state.Hash != "" {
		return false
	}
	raw, err := readConfig(path)
	return err == nil && externalConfig(path, raw)
}

func loadProfileCache(id string) (profileCache, error) {
	if id == "" {
		return profileCache{}, nil
	}
	if !configuration.ProfileID.MatchString(id) {
		return profileCache{}, errors.New("invalid profile ID")
	}
	raw, err := configuration.ReadProfile(ConfigDir, id)
	cache := profileCache{Raw: raw}
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return cache, err
}

func (input Command) targetCache(id string) (profileCache, error) {
	cache, err := loadProfileCache(id)
	if err == nil && input.prepared != nil {
		if configuration.ProfileRevision(cache.Raw) != input.baseDigest {
			return profileCache{}, configuration.Problem{Code: "changed", Detail: "profile changed while preparing the update"}
		}
	}
	return cache, err
}

func saveProfileCache(id string, cache profileCache) error {
	if !configuration.ProfileID.MatchString(id) {
		return errors.New("invalid profile ID")
	}
	return configuration.WriteProfile(ConfigDir, id, cache.Raw)
}

func commitProfileCache(id string, cache profileCache, state State) error {
	if err := saveProfileCache(id, cache); err != nil {
		return err
	}
	return saveState(state)
}

func (m Manager) manageProfile(ctx context.Context, state State, core platform.Core, input command) error {
	change := input.prepared
	if change == nil {
		planned, err := state.profileIndex().Change(ctx, input.profileRequest(), false, core.Version != "", core.Running)
		if err != nil {
			return err
		}
		change = &planned
	}
	target := change.Target
	id := target.ID
	before := state
	if change.Remove {
		cache, err := loadProfileCache(id)
		if err != nil {
			return err
		}
		state.Profiles, state.ActiveProfileID = change.Profiles, change.Active
		if before.ActiveProfileID == id {
			state.Hash, state.ProfileHash, state.ProfileRequired = "", "", true
			if before.Hash != "" && core.Version != "" {
				return removeActiveConfiguration(ctx, core, before, state, cache)
			}
		}
		return replaceProfileCache(ctx, before, state, id, cache, nil)
	}
	if core.Version == "" {
		return errors.New("sing-box is unavailable")
	}
	if change.Active == id && input.Kind != "checkProfile" {
		return m.applyConfiguration(ctx, state, core, input, id, &target)
	}
	cache, err := input.targetCache(id)
	if err != nil {
		return err
	}
	raw := target.Raw
	if input.Kind == "checkProfile" {
		target.Raw = cache.Raw
		if err := target.PreparePlatform(false); err != nil {
			return err
		}
		raw = target.Raw
	}
	if raw == nil {
		return configuration.Problem{Code: "unreadable", Detail: "configuration file is missing"}
	}
	if err := safeConfig(core.Config); err != nil {
		return err
	}
	web := WebUIEnabled()
	overrides := state.Overrides && web
	level := ""
	if overrides {
		level = target.LogLevel
	}
	if _, err := prepareConfiguration(ctx, core, raw, overrides && target.AllPorts, level, web); err != nil {
		return err
	}
	if input.Kind == "checkProfile" {
		return nil
	}
	state.Profiles = change.Profiles
	_, i := state.profile(id)
	state.Profiles[i].Raw = nil
	return replaceProfileCache(ctx, before, state, id, cache, raw)
}

func replaceProfileCache(ctx context.Context, before, state State, id string, cache profileCache, raw []byte) error {
	current, err := ProfileContent(id)
	if err != nil || !bytes.Equal(current, cache.Raw) {
		return configuration.Problem{Code: "changed", Detail: "profile changed while preparing the update"}
	}
	undo := configurationUndo{Old: cache, State: before, ProfileID: id}
	if err := os.MkdirAll(StateDir, 0o750); err != nil {
		return err
	}
	if err := store.WriteJSON(configTransaction, undo); err != nil {
		return err
	}
	if err := commitProfileCache(id, profileCache{Raw: raw}, state); err != nil {
		return errors.Join(err, recoverConfiguration(context.WithoutCancel(ctx)))
	}
	if err := os.Remove(configTransaction); err != nil {
		return errors.Join(err, recoverConfiguration(context.WithoutCancel(ctx)))
	}
	return nil
}
