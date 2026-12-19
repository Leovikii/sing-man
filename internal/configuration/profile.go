package configuration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var ProfileID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

type Profile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Source    string `json:"source"`
	Address   string `json:"address,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Template  string `json:"template,omitempty"`
	SubscriptionInfo
	AllPorts        bool   `json:"allPorts,omitempty"`
	LogLevel        string `json:"logLevel,omitempty"`
	Inbound         bool   `json:"inbound,omitempty"`
	NoIPv6          bool   `json:"noIPv6,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Raw             []byte `json:"-"`
	ArchiveRevision string `json:"-"`
	Capabilities    struct {
		Ports, Logs, IPv6 bool
		Modes             []string
	} `json:"-"`
}

func templateName(desktop bool) string {
	if desktop {
		return "windows"
	}
	return "linux"
}

func (p Profile) ValidSource() bool {
	return p.Source == "local" || p.Source == "subscription" || p.Source == "nodes"
}

// Retain the saved template on the same platform, even after an application update.
func (p *Profile) PreparePlatform(desktop bool) error {
	if !p.ValidSource() {
		return errors.New("invalid profile source")
	}
	if p.Source != "nodes" || p.Template == templateName(desktop) {
		return nil
	}
	raw, count, _, err := composeNodes(p.Raw, desktop)
	if err != nil {
		return err
	}
	if count != p.NodeCount {
		return errors.New("saved node list is incomplete")
	}
	p.Raw, p.Template = raw, templateName(desktop)
	p.Inbound, p.NoIPv6, p.Mode = desktop, false, ""
	if desktop {
		p.ReadCapabilities()
	}
	return nil
}

func (p *Profile) ReadCapabilities() {
	var config map[string]json.RawMessage
	if json.Unmarshal(p.Raw, &config) != nil {
		config = nil
	}
	p.Capabilities.Ports, p.Capabilities.Logs = overrideAvailability(config, true)
	original, proxy, tun, _ := desktopInboundTypes(config)
	p.Capabilities.Modes = desktopModes(proxy, tun)
	p.Capabilities.IPv6 = desktopIPv6Available(original, tun)
}

func LinuxOverrides(raw []byte) (ports, logs bool) {
	var config map[string]json.RawMessage
	if json.Unmarshal(raw, &config) != nil {
		return false, false
	}
	return overrideAvailability(config, false)
}

func overrideAvailability(config map[string]json.RawMessage, desktop bool) (ports, logs bool) {
	if config == nil {
		return false, false
	}
	_, err := logFields(config)
	return removePortLimits(config, desktop, true) == nil, err == nil
}

type ProfileIndex struct {
	Active   string    `json:"activeProfileId"`
	Profiles []Profile `json:"profiles"`
}

func (idx ProfileIndex) Find(id string) (Profile, int) {
	for i, p := range idx.Profiles {
		if p.ID == id {
			return p, i
		}
	}
	return Profile{}, -1
}

// A form can outlive changes made by another client.
type ProfileMetadata struct {
	Name      string `json:"name"`
	Source    string `json:"source"`
	Address   string `json:"address"`
	UpdatedAt string `json:"updatedAt"`
}

func (p Profile) Metadata() *ProfileMetadata {
	return &ProfileMetadata{p.Name, p.Source, p.Address, p.UpdatedAt}
}

type ProfileRequest struct {
	ExpectedProfile                            *ProfileMetadata
	Previews                                   *PreviewCache
	PreviewDigest                              string
	Kind, ID, RequestID, Name, Address, Source string
	Content                                    []byte
}

func (r ProfileRequest) RenameOnly(p Profile) bool {
	return r.Kind == "saveProfile" && r.ID != "" && r.ID == p.ID && len(r.Content) == 0 &&
		(r.Source == "" || r.Source == p.Source) && strings.TrimSpace(r.Address) == p.Address
}

type ProfileChange struct {
	ProfileIndex
	Target   Profile
	Validate bool
	Remove   bool
}

func (idx ProfileIndex) Change(ctx context.Context, r ProfileRequest, desktop, ready, running bool) (ProfileChange, error) {
	if r.Kind == "update" && r.ID == "" {
		r.ID = idx.Active
	}
	current, i := idx.Find(r.ID)
	var change ProfileChange
	if r.ID != "" && i < 0 || r.Kind != "saveProfile" && i < 0 {
		return change, errors.New("profile not found")
	}
	if r.ExpectedProfile != nil && (i < 0 || *r.ExpectedProfile != *current.Metadata()) {
		return change, errors.New("configuration changed outside Sing Man")
	}
	if i >= 0 && !current.ValidSource() && r.Kind != "removeProfile" && (r.Kind != "saveProfile" || r.Source == "") {
		return change, errors.New("invalid profile source")
	}
	p := current
	idx.Profiles = slices.Clone(idx.Profiles)
	switch r.Kind {
	case "selectProfile", "checkProfile":
		if !ready {
			return change, errors.New("sing-box is unavailable")
		}
		if r.Kind == "selectProfile" {
			idx.Active = p.ID
		}
		change.Validate = true
	case "removeProfile":
		if p.ID == idx.Active {
			if running {
				return change, errors.New("stop sing-box before deleting the selected profile")
			}
			idx.Active = ""
		}
		change.Remove = true
		idx.Profiles = slices.Delete(idx.Profiles, i, i+1)
	case "saveProfile", "update":
		if r.Kind == "saveProfile" {
			p.Name, p.Address, p.Source = strings.TrimSpace(r.Name), strings.TrimSpace(r.Address), r.Source
			if p.Name == "" || utf8.RuneCountInString(p.Name) > 128 {
				return change, errors.New("profile name must contain 1 to 128 characters")
			}
			if p.Source == "" {
				if p.Address == "" {
					p.Source = "local"
				} else if current.Source == "nodes" {
					p.Source = "nodes"
				} else {
					p.Source = "subscription"
				}
			}
			switch p.Source {
			case "local":
				if p.Address != "" {
					return change, errors.New("local configuration cannot have a subscription URL")
				}
			case "subscription", "nodes":
				if len(r.Content) != 0 {
					return change, errors.New("unexpected local content")
				}
				u, err := SubscriptionURL(p.Address)
				if err != nil {
					return change, err
				}
				p.Address = u.String()
			default:
				return change, errors.New("invalid profile source")
			}
			if i < 0 {
				p.ID = r.RequestID
				if p.ID == "" {
					var id [16]byte
					rand.Read(id[:])
					id[6], id[8] = id[6]&15|64, id[8]&63|128
					p.ID = fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
				}
				if !ProfileID.MatchString(p.ID) {
					return change, errors.New("invalid profile ID")
				}
				if existing, j := idx.Find(p.ID); j >= 0 {
					if p.Name == existing.Name && p.Source == existing.Source && p.Address == existing.Address && (p.Source != "local" || string(existing.Raw) == string(r.Content)) {
						return ProfileChange{ProfileIndex: idx, Target: existing}, nil
					}
					return change, errors.New("profile ID is already in use")
				}
			}
		}
		change.Validate = i < 0 || r.Kind == "update" || p.Address != current.Address || p.Source != current.Source || len(r.Content) > 0
		if change.Validate {
			if !ready {
				return change, errors.New("install sing-box before saving a configuration")
			}
			if p.Source == "local" {
				if r.Kind == "update" || !ValidProfileContent(r.Content) {
					return change, errors.New("choose a valid local JSON configuration")
				}
				p.Raw = r.Content
				p.SubscriptionInfo = SubscriptionInfo{}
			} else {
				data, info, err := r.download(ctx, p.Address, p.Source, desktop)
				if err != nil {
					return change, fmt.Errorf("could not download the configuration: %w", err)
				}
				p.Raw, p.SubscriptionInfo = data, info
			}
			p.Template = ""
			if p.Source == "nodes" {
				p.Template = templateName(desktop)
			}
			p.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			if desktop {
				p.ReadCapabilities()
				c := p.Capabilities
				p.Inbound = (i < 0 || p.Inbound) && len(c.Modes) > 0
				p.NoIPv6 = p.NoIPv6 && c.IPv6
				if !slices.Contains(c.Modes, p.Mode) {
					p.Mode = ""
				}
				p.AllPorts = p.AllPorts && c.Ports
				if !c.Logs {
					p.LogLevel = ""
				}
			} else {
				if p.AllPorts {
					if _, err := WithoutPortLimits(p.Raw, false); err != nil {
						p.AllPorts = false
					}
				}
				if p.LogLevel != "" {
					if _, err := ApplyLogLevel(p.Raw, p.LogLevel); err != nil {
						p.LogLevel = ""
					}
				}
			}
		}
		if i < 0 {
			if len(idx.Profiles) == 0 {
				idx.Active = p.ID
			}
			idx.Profiles = append(idx.Profiles, p)
		} else {
			idx.Profiles[i] = p
		}
	default:
		return change, errors.New("unsupported profile operation")
	}
	change.Target, change.ProfileIndex = p, idx
	return change, nil
}
