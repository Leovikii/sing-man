package configuration

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"runtime"
)

func profileRoot(dir string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		if err := root.Mkdir("profiles", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	stat, err := root.Lstat("profiles")
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() || !privateArchive(stat) {
		return nil, errors.New("unsafe profiles directory")
	}
	return root.OpenRoot("profiles")
}

func Digest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// A missing file and an empty file must have distinct editor revisions.
func ProfileRevision(data []byte) string {
	if data == nil {
		return ""
	}
	return Digest(data)
}

func ReadProfile(dir, id string) ([]byte, error) {
	if !ProfileID.MatchString(id) {
		return nil, errors.New("invalid profile ID")
	}
	return readArchive(dir, id+".json")
}

func readArchive(dir, name string) ([]byte, error) {
	root, err := profileRoot(dir, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	stat, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || !privateArchive(stat) || stat.Size() > MaxSize {
		return nil, errors.New("invalid configuration file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !os.SameFile(current, stat) {
		return nil, errors.New("configuration changed while opening")
	}
	if current.Size() != stat.Size() || current.Size() < 0 || !privateArchive(current) {
		return nil, errors.New("configuration changed while opening")
	}
	// One extra byte detects growth without allocating beyond the archive limit.
	data := make([]byte, int(current.Size())+1)
	n, err := io.ReadFull(file, data)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	if n != len(data)-1 {
		return nil, errors.New("configuration changed while reading")
	}
	return data[:n], nil
}

func WriteProfile(dir, id string, data []byte) error {
	if !ProfileID.MatchString(id) {
		return errors.New("invalid profile ID")
	}
	return writeArchive(dir, id+".json", data)
}

func writeArchive(dir, name string, data []byte) error {
	if len(data) > MaxSize {
		return errors.New("configuration file too large")
	}
	root, err := profileRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if stat, err := root.Lstat(name); err == nil {
		if !stat.Mode().IsRegular() || !privateArchive(stat) {
			return errors.New("unsafe configuration file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if data == nil {
		err := root.Remove(name)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return syncArchive(root)
	}
	temp := ".write-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = root.Rename(temp, name); err != nil {
		return err
	}
	return syncArchive(root)
}

func syncArchive(root *os.Root) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func IndexBytes(dir string) ([]byte, error) {
	data, err := readArchive(dir, "index.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func ReadIndex(dir string) (ProfileIndex, error) {
	data, err := IndexBytes(dir)
	if err != nil {
		return ProfileIndex{}, err
	}
	return DecodeIndex(data)
}

func DecodeIndex(data []byte) (ProfileIndex, error) {
	var idx ProfileIndex
	if data == nil {
		return idx, nil
	}
	if err := json.Unmarshal(data, &idx); err != nil {
		return idx, err
	}
	seen := map[string]bool{}
	for _, p := range idx.Profiles {
		if !ProfileID.MatchString(p.ID) || seen[p.ID] {
			return idx, errors.New("invalid or duplicate profile ID")
		}
		seen[p.ID] = true
	}
	if idx.Active != "" && !seen[idx.Active] {
		return idx, errors.New("invalid active profile")
	}
	return idx, nil
}
func (idx ProfileIndex) Save(dir string) error {
	_, err := idx.Write(dir)
	return err
}
func (idx ProfileIndex) Write(dir string) ([]byte, error) {
	data, err := json.Marshal(idx)
	if err != nil {
		return nil, err
	}
	return data, writeArchive(dir, "index.json", data)
}

// ProfileView keeps edit revisions tied to the original bytes.
func ProfileView(raw []byte, preview bool) map[string]string {
	if !preview {
		return map[string]string{"content": string(raw), "revision": Digest(raw)}
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, bytes.TrimSpace(raw), "", "  ") != nil {
		return nil
	}
	return map[string]string{"content": pretty.String()}
}
