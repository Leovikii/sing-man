package configuration

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const firstID = "00000000-0000-4000-8000-000000000001"
const otherID = "00000000-0000-4000-8000-000000000002"

func TestRenameOnly(t *testing.T) {
	p := Profile{ID: "id", Source: "nodes", Address: "https://example.org/"}
	r := ProfileRequest{Kind: "saveProfile", ID: p.ID, Address: " " + p.Address, Name: "New"}
	if r.RenameOnly(p) {
		t.Fatal("accepted missing source")
	}
	r.Source = p.Source
	if !r.RenameOnly(p) {
		t.Fatal("unchanged source should allow offline rename")
	}
	r.Source = "subscription"
	if r.RenameOnly(p) {
		t.Fatal("changing source requires validation")
	}
}

func TestProfileDecisions(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		idx := ProfileIndex{}
		req := ProfileRequest{Kind: "saveProfile", RequestID: firstID, Source: "local", Name: "Same", Content: []byte(" { \"log\":{} }\n")}
		if _, err := idx.Change(t.Context(), req, desktop, false, false); err == nil {
			t.Fatal("created without a kernel")
		}
		first, err := idx.Change(t.Context(), req, desktop, true, false)
		if err != nil || !first.Validate || first.Active != firstID || !bytes.Equal(first.Target.Raw, req.Content) {
			t.Fatal("first import", err)
		}
		idx = first.ProfileIndex
		replay, err := idx.Change(t.Context(), req, desktop, true, true)
		if err != nil || replay.Validate || len(replay.Profiles) != 1 {
			t.Fatal("duplicate request", err)
		}
		req.RequestID = otherID
		other, err := idx.Change(t.Context(), req, desktop, true, true)
		if err != nil || !other.Validate || other.Active != firstID || len(idx.Profiles) != 1 {
			t.Fatal("inactive import", err)
		}
		idx = other.ProfileIndex
		edit := ProfileRequest{Kind: "saveProfile", ID: otherID, Name: "Renamed", Source: "local"}
		renamed, err := idx.Change(t.Context(), edit, desktop, false, true)
		if err != nil || renamed.Validate || renamed.Target.UpdatedAt != other.Target.UpdatedAt || idx.Profiles[1].Name != "Same" {
			t.Fatal("offline rename", err)
		}
		for _, running := range []bool{false, true} {
			selected, err := idx.Change(t.Context(), ProfileRequest{Kind: "selectProfile", ID: otherID}, desktop, true, running)
			if err != nil || !selected.Validate || selected.Active != otherID || idx.Active != firstID {
				t.Fatal("switch", err)
			}
		}
		if _, err := idx.Change(t.Context(), ProfileRequest{Kind: "update", ID: otherID}, desktop, true, true); err == nil {
			t.Fatal("updated local")
		}
		for _, id := range []string{firstID, otherID, "missing"} {
			for _, running := range []bool{false, true} {
				removed, err := idx.Change(t.Context(), ProfileRequest{Kind: "removeProfile", ID: id}, desktop, false, running)
				if (err != nil) != (id == "missing" || running && id == firstID) {
					t.Fatal("incorrect removal decision", id, running, err)
				}
				if err == nil && (!removed.Remove || len(removed.Profiles) != 1 || (removed.Active == "") != (id == firstID)) {
					t.Fatal("implicit selection after delete")
				}
			}
		}
	}
}

func TestTransferNodeProfile(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		raw, count, _, err := composeNodes([]byte(testLinks), desktop)
		if err != nil {
			t.Fatal(err)
		}
		p := Profile{Source: "nodes", Template: templateName(desktop), Raw: raw, SubscriptionInfo: SubscriptionInfo{NodeCount: count}}
		if err := p.PreparePlatform(desktop); err != nil || !bytes.Equal(raw, p.Raw) {
			t.Fatal("same-platform backup changed")
		}
		if err := p.PreparePlatform(!desktop); err != nil || bytes.Equal(raw, p.Raw) || p.Template != templateName(!desktop) || bytes.Contains(p.Raw, []byte(`"type": "bridge"`)) == desktop {
			t.Fatal("wrong target template", err)
		}
		p.NodeCount++
		if p.PreparePlatform(desktop) == nil {
			t.Fatal("accepted incomplete backup")
		}
	}
}

func TestProfileArchive(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(" { \"key\":\"fixture\" }\n")
	idx := ProfileIndex{Active: firstID, Profiles: []Profile{{ID: firstID, Name: "../name", Source: "local", Raw: raw}}}
	if err := WriteProfile(dir, firstID, raw); err != nil {
		t.Fatal(err)
	}
	if err := idx.Save(dir); err != nil {
		t.Fatal(err)
	}
	copy, err := ReadIndex(dir)
	if err != nil || copy.Active != firstID || len(copy.Profiles) != 1 || copy.Profiles[0].Raw != nil {
		t.Fatal("index", err)
	}
	if runtime.GOOS == "linux" {
		for name, mode := range map[string]os.FileMode{"": 0700, "index.json": 0600, firstID + ".json": 0600} {
			info, err := os.Stat(filepath.Join(dir, "profiles", name))
			if err != nil || info.Mode().Perm() != mode {
				t.Fatal(name, err)
			}
		}
	}
	for _, bad := range []string{"../settings", "index", "", firstID + ".json"} {
		if err := WriteProfile(dir, bad, raw); err == nil {
			t.Fatal("unsafe path", bad)
		}
		if _, err := ReadProfile(dir, bad); err == nil {
			t.Fatal("read unsafe path", bad)
		}
	}
	if err := WriteProfile(dir, firstID, make([]byte, MaxSize+1)); err == nil {
		t.Fatal("oversized replacement")
	}
	if got, err := ReadProfile(dir, firstID); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("raw changed", err)
	}
	if err := os.Symlink(firstID+".json", filepath.Join(dir, "profiles", otherID+".json")); err == nil {
		if _, err := ReadProfile(dir, otherID); err == nil {
			t.Fatal("read link")
		}
		if err := WriteProfile(dir, otherID, raw); err == nil {
			t.Fatal("wrote link")
		}
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		path := filepath.Join(dir, "profiles", firstID+".json")
		link := filepath.Join(dir, "hardlink")
		if err := os.Link(path, link); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadProfile(dir, firstID); err == nil {
			t.Fatal("accepted hard link")
		}
		if err := WriteProfile(dir, firstID, nil); err == nil {
			t.Fatal("removed hard link")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteProfile(dir, firstID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfile(dir, firstID); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := ReadIndex(dir); err != nil {
		t.Fatal("missing document broke index", err)
	}
}

func TestProfileViewAndLargeIndex(t *testing.T) {
	raw := []byte(`{"z":9007199254740993,"a":"\u003c"}`)
	view := ProfileView(raw, true)
	if len(view) != 1 || view["content"] != `{
  "z": 9007199254740993,
  "a": "\u003c"
}` || ProfileView([]byte("{"), true) != nil {
		t.Fatal(view)
	}
	if edit := ProfileView(raw, false); edit["content"] != string(raw) || edit["revision"] != Digest(raw) {
		t.Fatal(edit)
	}
	dir := t.TempDir()
	var idx ProfileIndex
	for range 35 {
		change, err := idx.Change(t.Context(), ProfileRequest{Kind: "saveProfile", Source: "local", Name: "Same", Content: raw}, false, true, false)
		if err != nil {
			t.Fatal(err)
		}
		idx = change.ProfileIndex
	}
	if err := idx.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := ReadIndex(dir)
	if err != nil || len(got.Profiles) != 35 || got.Active != idx.Active {
		t.Fatal(err, len(got.Profiles))
	}
}

func TestDirectoryCleanup(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	for _, name := range []string{"settings.json", "host.json", ".hidden", "cache.db", "rules/test.srs", "profiles/index.json", "runtime/proxy.json", managedDashboardPath + "/index.html"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	keep := filepath.Join(outside, "program")
	if err := os.WriteFile(keep, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if os.Symlink(outside, link) == nil && EmptyDirectory(link) == nil {
		t.Fatal("accepted linked root")
	}
	for _, path := range []string{"", ".", filepath.Dir(filepath.VolumeName(dir) + string(os.PathSeparator)), dir + string(os.PathSeparator) + ".."} {
		if EmptyDirectory(path) == nil {
			t.Fatal("accepted", path)
		}
	}
	for range 2 {
		if err := EmptyDirectory(dir); err != nil {
			t.Fatal(err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal(entries, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveReadSize(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []int{0, MaxSize} {
		raw := bytes.Repeat([]byte("x"), n)
		if err := WriteProfile(dir, firstID, raw); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadProfile(dir, firstID); err != nil || !bytes.Equal(got, raw) {
			t.Fatal(n, err)
		}
	}
}

func TestReleaseURL(t *testing.T) {
	const url = "https://api.github.com/repos/Leovikii/sing-man/releases"
	relay := ReleaseURL(url, true)
	if relay == url || ReleaseURL(url, false) != url || ReleaseURL(relay, true) != relay {
		t.Fatal(relay)
	}
}

func TestStaleMetadataAndDamagedSource(t *testing.T) {
	p := Profile{ID: firstID, Name: "now", Source: "local"}
	bad := Profile{ID: otherID, Name: "broken", Source: "invalid"}
	idx := ProfileIndex{Profiles: []Profile{p, bad}}
	for _, kind := range []string{"saveProfile", "removeProfile", "update"} {
		stale := p.Metadata()
		stale.Name = "before"
		if _, err := idx.Change(t.Context(), ProfileRequest{ID: p.ID, Kind: kind, Name: "new", Source: "local", ExpectedProfile: stale}, false, true, false); err == nil || err.Error() != "configuration changed outside Sing Man" {
			t.Fatal(kind, err)
		}
	}
	if _, err := idx.Change(t.Context(), ProfileRequest{ID: bad.ID, Kind: "selectProfile"}, false, true, false); err == nil {
		t.Fatal("selected unknown source")
	}
	fixed, err := idx.Change(t.Context(), ProfileRequest{ID: bad.ID, Kind: "saveProfile", Name: "fixed", Source: "local", Content: []byte("{}"), ExpectedProfile: bad.Metadata()}, false, true, false)
	if err != nil || !fixed.Validate || fixed.Target.Source != "local" {
		t.Fatal(err)
	}
}

func TestPreferenceValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"appearance":{"language":"xx","themeMode":"dark","colorScheme":""}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ReadSettings(path)
	want := DefaultSettings().Appearance
	want.Theme = "dark"
	if err != nil || cfg.Appearance != want || !want.Valid() {
		t.Fatal(cfg, err)
	}
	want.Language = "xx"
	if want.Valid() {
		t.Fatal("accepted unknown language")
	}
}
