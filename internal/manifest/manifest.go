// Package manifest reads and writes the installed manifest,
// <home>/manifest.json (format 1), which says what is installed.
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/locusipse/installer/internal/atomicfile"
)

// Format is the only manifest.json format this program reads and writes.
const Format = 1

// Name is the manifest's file name in the home directory.
const Name = "manifest.json"

// Component is one installed component.
type Component struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Repo    string   `json:"repo"`
	Tag     string   `json:"tag"`
	File    string   `json:"file"`
	SHA256  string   `json:"sha256"`
	Bin     []string `json:"bin"`
	// Share lists the entries of the component's share/ directory, each
	// copied into <home>/share as a directory the installer owns, so that
	// its path stays valid after the release it came from is removed. It was
	// added to format 1: a manifest without it reads as no entries.
	Share []string `json:"share"`
}

// Manifest is manifest.json. Field order is the order the shell installer
// wrote, so installations made by either read the same.
type Manifest struct {
	EntrySHA        string      `json:"ctrn_sha256,omitempty"`
	FormaExplorer   string      `json:"forma_explorer,omitempty"`
	Format          int         `json:"format"`
	Home            string      `json:"home"`
	Release         string      `json:"release"`
	PreviousRelease string      `json:"previous_release"`
	Platform        string      `json:"platform"`
	Source          string      `json:"source"`
	InstalledAt     string      `json:"installed_at"`
	Components      []Component `json:"components"`
}

// ErrNotInstalled means the home directory has no manifest.json.
var ErrNotInstalled = errors.New("nothing is installed")

// Read reads home/manifest.json. It returns ErrNotInstalled, wrapped, when
// the file does not exist, and refuses any format but Format.
func Read(home string) (Manifest, error) {
	path := filepath.Join(home, Name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, fmt.Errorf("%w in %s", ErrNotInstalled, home)
	}
	if err != nil {
		return Manifest{}, fmt.Errorf("read %s: %w", path, err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if m.Format != Format {
		return Manifest{}, fmt.Errorf("%s is format %d; this program reads format %d", path, m.Format, Format)
	}
	return m, nil
}

// Write replaces home/manifest.json in one rename.
func Write(home string, m Manifest) error {
	m.Format = Format
	if m.Components == nil {
		m.Components = []Component{}
	}
	for i := range m.Components {
		if m.Components[i].Bin == nil {
			m.Components[i].Bin = []string{}
		}
		if m.Components[i].Share == nil {
			m.Components[i].Share = []string{}
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	return atomicfile.Write(filepath.Join(home, Name), append(data, '\n'), 0o644)
}
