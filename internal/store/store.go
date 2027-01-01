// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

// Package store keeps the aliases: their names, commands, folders and notes,
// saved as JSON. Saving also writes the shell file that defines them (see
// package shell), so a change reaches every open shell.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Alias is one shell alias.
type Alias struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	// Folder groups the alias in the list: a path such as "git/remote" ("" for none).
	Folder string `json:"folder,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Store is everything aliastash saves.
type Store struct {
	Aliases []Alias  `json:"aliases"`
	Folders []string `json:"folders,omitempty"` // folders that exist even while empty
	// Theme is the colour scheme of the interface ("" for the default).
	Theme    string   `json:"theme,omitempty"`
	Settings Settings `json:"settings,omitzero"`

	path string
}

// Settings holds how aliastash updates itself ("" means the default).
type Settings struct {
	UpdateMethod string `json:"update_method,omitempty"` // "release" (default) or "source"
	RepoURL      string `json:"repo_url,omitempty"`
	Branch       string `json:"branch,omitempty"`
	SourceDir    string `json:"source_dir,omitempty"`
	// NoSetupPrompt: the user said no to setting up the shells when aliastash opened.
	NoSetupPrompt bool `json:"no_setup_prompt,omitempty"`
}

// Dir is where aliastash keeps its files: $XDG_CONFIG_HOME/aliastash.
func Dir() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "aliastash")
}

// Path is the JSON file with the aliases.
func Path() string { return filepath.Join(Dir(), "aliases.json") }

// Starter is what a new store holds: the short name for aliastash itself.
func Starter() []Alias {
	return []Alias{{Name: "als", Command: "aliastash", Note: "short for aliastash"}}
}

// Load reads the store. The first time, when there is no file yet, it holds
// the starter alias.
func Load() (*Store, error) {
	s := &Store{path: Path()}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.Aliases = Starter()
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	return s, nil
}

// FilePath is the file the store is saved to.
func (s *Store) FilePath() string { return s.path }

// Exists reports whether the store has been saved before.
func (s *Store) Exists() bool {
	_, err := os.Stat(s.path)
	return err == nil
}

// Save writes the store atomically (owner-only, like the shell files).
func (s *Store) Save() error {
	s.sort()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(s.path, append(data, '\n'), 0o600)
}

// WriteFile writes a file atomically, making its directory if needed.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) sort() {
	sort.SliceStable(s.Aliases, func(i, j int) bool {
		return strings.ToLower(s.Aliases[i].Name) < strings.ToLower(s.Aliases[j].Name)
	})
}

// Get returns the alias with that name (exact: aliases are case-sensitive), or nil.
func (s *Store) Get(name string) *Alias {
	for i := range s.Aliases {
		if s.Aliases[i].Name == name {
			return &s.Aliases[i]
		}
	}
	return nil
}

// Put adds a or, when old names an existing alias, replaces that one (which
// may rename it). A name that another alias has is refused.
func (s *Store) Put(old string, a Alias) error {
	if other := s.Get(a.Name); other != nil && a.Name != old {
		return fmt.Errorf("an alias named %q already exists", a.Name)
	}
	if old != "" {
		if cur := s.Get(old); cur != nil {
			*cur = a
			s.sort()
			return nil
		}
	}
	s.Aliases = append(s.Aliases, a)
	s.sort()
	return nil
}

// Delete removes an alias; it reports whether there was one.
func (s *Store) Delete(name string) bool {
	for i := range s.Aliases {
		if s.Aliases[i].Name == name {
			s.Aliases = append(s.Aliases[:i], s.Aliases[i+1:]...)
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- export

// exportFormat marks an export file, so import knows it is one.
const exportFormat = "aliastash-export"

type exportFile struct {
	Format  string   `json:"format"`
	Version int      `json:"version"`
	Aliases []Alias  `json:"aliases"`
	Folders []string `json:"folders,omitempty"`
}

// Export returns all aliases and folders as an export file. It is plain,
// readable JSON: aliases are not secret.
func (s *Store) Export() ([]byte, error) {
	data, err := json.MarshalIndent(exportFile{Format: exportFormat, Version: 1, Aliases: s.Aliases, Folders: s.Folders}, "", "  ")
	return append(data, '\n'), err
}

// ParseExport reads an export file.
func ParseExport(data []byte) ([]Alias, []string, error) {
	var e exportFile
	if err := json.Unmarshal(data, &e); err != nil || e.Format != exportFormat {
		return nil, nil, errors.New("not an aliastash export")
	}
	if e.Version > 1 {
		return nil, nil, fmt.Errorf("this export is from a newer aliastash (format %d): update aliastash first", e.Version)
	}
	return e.Aliases, e.Folders, nil
}

// Merged counts what Merge did.
type Merged struct {
	Added   []string
	Same    []string // already there with the same command
	Differs []string // already there with another command: kept as it was
}

// Merge adds the aliases that are missing. An alias that exists is kept as
// it is; replace makes the store hold exactly the given aliases instead.
func (s *Store) Merge(in []Alias, folders []string, replace bool) Merged {
	var m Merged
	if replace {
		s.Aliases, s.Folders = nil, nil
	}
	for _, a := range in {
		switch cur := s.Get(a.Name); {
		case cur == nil:
			s.Aliases = append(s.Aliases, a)
			m.Added = append(m.Added, a.Name)
		case cur.Command == a.Command:
			m.Same = append(m.Same, a.Name)
		default:
			m.Differs = append(m.Differs, a.Name)
		}
	}
	for _, f := range folders {
		if !s.FolderExists(f) {
			s.Folders = append(s.Folders, f)
		}
	}
	s.sort()
	return m
}
