package manager

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/server/internal/platform/openwrt"
	"github.com/Leovikii/sing-man/server/internal/store"
)

const maxConfiguration = 4 << 20
const legacyProfileCache = StateDir + "/configuration.json"
const configTransaction = StateDir + "/configuration.pending"

type profileCache struct {
	Raw []byte `json:"raw,omitempty"`
}

type configurationUndo struct {
	Config    string
	Content   []byte
	Old       profileCache
	State     State
	Running   bool
	ProfileID string             `json:",omitempty"`
	Boot      *configurationBoot `json:",omitempty"`
}

type configurationBoot struct {
	Enabled bool
	Delayed bool
}

func (m Manager) configuration(w http.ResponseWriter, r *http.Request) {
	state, err := readState()
	if err != nil {
		http.Error(w, "configuration preview unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.URL.Query().Get("profileId")
	if id == "" {
		id = state.ActiveProfileID
	}
	if _, index := state.profile(id); index < 0 {
		reply(w, nil)
		return
	}
	cache, err := loadProfileCache(id)
	if err != nil {
		http.Error(w, "configuration preview unavailable", http.StatusServiceUnavailable)
		return
	}
	if cache.Raw == nil {
		reply(w, nil)
		return
	}
	reply(w, map[string]string{"filename": "sing-box.json", "content": string(cache.Raw)})
}

func subscriptionURL(raw string) (*url.URL, error) {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil ||
		address.Fragment != "" || len(raw) > 4096 {
		return nil, errors.New("provide an HTTPS subscription URL without credentials")
	}
	return address, nil
}

func publicAddress(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsGlobalUnicast() && !address.IsPrivate() &&
		!netip.MustParsePrefix("100.64.0.0/10").Contains(address) &&
		!netip.MustParsePrefix("198.18.0.0/15").Contains(address)
}

func downloadConfiguration(ctx context.Context, source string) ([]byte, error) {
	address, err := subscriptionURL(source)
	if err != nil {
		return nil, err
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if data, err := os.ReadFile(filepath.Join(ConfigDir, "subscription-ca.crt")); err == nil {
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid private subscription CA")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	allowed, err := os.ReadFile(filepath.Join(ConfigDir, "subscription-hosts"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	allowedHosts := strings.Fields(string(allowed))
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, destination string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(destination)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			dialer := net.Dialer{Timeout: 8 * time.Second}
			for _, address := range addresses {
				if !publicAddress(address) && !oneOf(host, allowedHosts...) {
					continue
				}
				if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port)); err == nil {
					return conn, nil
				}
			}
			return nil, errors.New("subscription host unavailable or outside the allowed address scope")
		},
	}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := subscriptionURL(req.URL.String())
			return err
		},
	}
	request, err := http.NewRequestWithContext(ctx, "GET", address.String(), nil)
	if err != nil {
		return nil, errors.New("invalid subscription request")
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("could not download the subscription")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("subscription server did not return a configuration")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxConfiguration+1))
	if err != nil || len(data) > maxConfiguration || !json.Valid(data) {
		return nil, errors.New("subscription response is not a supported JSON configuration")
	}
	return data, nil
}

func configDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func safeConfig(path string) error {
	parent := filepath.Dir(path)
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil || resolved != parent {
		return errors.New("configuration directory is unavailable or symlinked")
	}
	for dir := parent; dir != "/"; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return errors.New("configuration directory must be controlled by root")
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfiguration || info.Mode().Perm()&0o022 != 0 ||
		info.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("unsafe active configuration file")
	}
	return nil
}

func readConfig(path string) ([]byte, error) {
	if err := safeConfig(path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return data, err
}

func (m Manager) applyConfiguration(ctx context.Context, state State, core openwrt.Core, input command, id string, created *profile) error {
	target, index := state.profile(id)
	if created != nil {
		target = *created
	} else if index < 0 {
		return errors.New("select a profile first")
	}
	old, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	if state.Hash != "" && state.Hash != configDigest(old) {
		return errors.New("active configuration was modified outside Sing Man")
	}
	cached, err := loadProfileCache(id)
	if err != nil {
		return err
	}
	next := cached
	refresh := input.Kind == "update" || input.Kind == "saveProfile" || input.Kind == "selectProfile" && cached.Raw == nil
	if input.Kind == "mode" {
		if !oneOf(input.Value, "all", "config") || cached.Raw == nil {
			return errors.New("configuration does not support changing the port scope")
		}
		target.AllPorts = input.Value == "all"
	}
	if refresh {
		next.Raw, err = downloadConfiguration(ctx, target.Address)
		if err != nil {
			return err
		}
		target.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	candidate, err := prepareConfiguration(ctx, core, next.Raw, target.AllPorts)
	if err != nil {
		return err
	}
	current, err := readConfig(core.Config)
	if err != nil || configDigest(current) != configDigest(old) {
		return errors.New("active configuration changed while preparing the update")
	}
	undo := configurationUndo{Config: core.Config, Content: old, Old: cached, State: state, Running: core.Running, ProfileID: id}
	var boot *configurationBoot
	if state.needsConfiguration() && (state.Boot != nil && *state.Boot || state.Boot == nil && state.Delayed) {
		boot = &configurationBoot{Enabled: true, Delayed: state.Delayed}
		state.Boot = &boot.Enabled
	}
	state.Profiles = slices.Clone(state.Profiles)
	if created != nil {
		state.Profiles = append(state.Profiles, target)
	} else {
		state.Profiles[index] = target
	}
	state.ActiveProfileID = id
	state.Hash = configDigest(candidate)
	state.ProfileRequired = false
	return replaceConfiguration(ctx, core, undo, candidate, &next, state, boot)
}

func prepareConfiguration(ctx context.Context, core openwrt.Core, raw []byte, allPorts bool) ([]byte, error) {
	candidate := raw
	var err error
	if allPorts {
		candidate, err = portsConfiguration(candidate)
		if err != nil {
			return nil, errors.New("the configuration no longer supports all ports. Turn off the override first")
		}
	}
	candidate, err = withDashboard(candidate, core.Version)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(core.Config), ".sing-man-candidate-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(candidate)
	closeErr := file.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return nil, err
	}
	if err := openwrt.Check(ctx, openwrt.Binary, file.Name(), core.WorkDir); err != nil {
		return nil, err
	}
	return candidate, nil
}

func removeActiveConfiguration(ctx context.Context, core openwrt.Core, before, after State) error {
	old, err := readConfig(core.Config)
	if err != nil {
		return err
	}
	if before.Hash != "" && before.Hash != configDigest(old) {
		return errors.New("active configuration was modified outside Sing Man")
	}
	undo := configurationUndo{Config: core.Config, Content: old, State: before}
	var boot *configurationBoot
	if core.Package {
		boot = &configurationBoot{}
	}
	return replaceConfiguration(ctx, core, undo, nil, nil, after, boot)
}

func replaceConfiguration(ctx context.Context, core openwrt.Core, undo configurationUndo, data []byte, cache *profileCache, state State, boot *configurationBoot) (result error) {
	if boot != nil {
		delayed, err := openwrt.Enabled(ctx, openwrt.BootInit)
		if err != nil {
			return err
		}
		undo.Boot = &configurationBoot{Enabled: core.Boot || delayed, Delayed: delayed}
	}
	if err := store.WriteJSON(configTransaction, undo); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, recoverConfiguration(context.WithoutCancel(ctx)))
		}
	}()
	if boot != nil && !boot.Enabled {
		if err := openwrt.SetBoot(ctx, false, false); err != nil {
			return err
		}
	}
	if err := commitConfiguration(ctx, core.Config, data, core.Running, undo.ProfileID, cache, state); err != nil {
		return err
	}
	if boot != nil && boot.Enabled {
		if err := openwrt.SetBoot(ctx, true, boot.Delayed); err != nil {
			return err
		}
	}
	return os.Remove(configTransaction)
}

func commitConfiguration(ctx context.Context, path string, data []byte, running bool, id string, cache *profileCache, state State) error {
	if data == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if err := store.Replace(path, data); err != nil {
		return err
	}
	if running {
		if err := openwrt.Action(ctx, "restart"); err != nil {
			return err
		}
		if err := openwrt.Wait(ctx, true); err != nil {
			return err
		}
	}
	if cache != nil {
		if err := saveProfileCache(id, *cache); err != nil {
			return err
		}
	}
	return saveState(state)
}

func recoverConfiguration(ctx context.Context) error {
	undo, err := store.Read[configurationUndo](configTransaction)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	current, _, err := openwrt.ConfigPaths(ctx)
	if err != nil || current != undo.Config {
		return errors.New("configuration path changed. SSH recovery required")
	}
	if err := safeConfig(undo.Config); err != nil {
		return err
	}
	var cache *profileCache
	if undo.ProfileID != "" {
		cache = &undo.Old
	}
	if err := commitConfiguration(ctx, undo.Config, undo.Content, undo.Running, undo.ProfileID, cache, undo.State); err != nil {
		return err
	}
	if undo.ProfileID == "" && undo.State.Source != "" {
		if err := store.WriteJSON(legacyProfileCache, undo.Old); err != nil {
			return err
		}
	}
	boot := undo.Boot
	if boot == nil && undo.State.Source != "" && undo.State.Managed && undo.State.Hash == "" && undo.State.Delayed {
		boot = &configurationBoot{}
	}
	if boot != nil {
		if err := openwrt.SetBoot(ctx, boot.Enabled, boot.Delayed); err != nil {
			return err
		}
	}
	return os.Remove(configTransaction)
}

func Recover(ctx context.Context) error {
	lock, err := Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	coreErr := recoverCore(ctx)
	for _, target := range []string{"core", "app"} {
		if target == "app" && fileExists(appPending) {
			continue
		}
		job := readUpdate(target)
		if job.State == "updating" {
			job.State = "installError"
			job.Error = "interrupted update. Check the installed version"
			if target == "core" && coreErr != nil {
				job.Error = "interrupted core update requires SSH recovery"
			}
			if err := setUpdate(target, job); err != nil {
				return errors.Join(coreErr, err)
			}
		}
	}
	return errors.Join(coreErr, recoverConfiguration(ctx))
}
