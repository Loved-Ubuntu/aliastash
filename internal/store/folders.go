// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package store

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Folders group aliases in the list and can hold folders. A folder is known by
// its path, the names from the top down joined with "/" ("git/remote"); that
// is also what an alias's Folder field holds. A folder's parents exist as long
// as it does.

// FolderSep separates the names in a folder path.
const FolderSep = "/"

// MaxFolderDepth is how deep folders may be nested.
const MaxFolderDepth = 8

// CleanFolderName trims one folder name (not a path) and checks it.
func CleanFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("folder name is required")
	case len([]rune(name)) > 40:
		return "", errors.New("folder name is too long (40 characters at most)")
	case strings.Contains(name, FolderSep):
		return "", errors.New("a folder name cannot contain " + FolderSep + ": pick the folder to put it in instead")
	case strings.ContainsAny(name, "\x00\n\r\t"):
		return "", errors.New("folder name has invalid characters")
	}
	return name, nil
}

// FolderPath joins a parent path and a name ("" parent: a top folder).
func FolderPath(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + FolderSep + name
}

// FolderParent is the path of the folder that holds path ("" for a top folder).
func FolderParent(path string) string {
	if i := strings.LastIndex(path, FolderSep); i >= 0 {
		return path[:i]
	}
	return ""
}

// FolderBase is the folder's own name, the last part of its path.
func FolderBase(path string) string { return path[strings.LastIndex(path, FolderSep)+1:] }

// FolderDepth is 0 for a top folder, 1 for a folder in it, and so on.
func FolderDepth(path string) int { return strings.Count(path, FolderSep) }

// InFolder reports whether path is folder itself or lies somewhere inside it.
func InFolder(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, folder+FolderSep)
}

// lessPath orders folders as a tree: a folder comes right before what is in it.
func lessPath(a, b string) bool {
	as, bs := strings.Split(strings.ToLower(a), FolderSep), strings.Split(strings.ToLower(b), FolderSep)
	for i := 0; i < len(as) && i < len(bs); i++ {
		if as[i] != bs[i] {
			return as[i] < bs[i]
		}
	}
	return len(as) < len(bs)
}

// FolderNames returns the paths of all folders in tree order: those stored,
// those only aliases point at, and the parents of both.
func (s *Store) FolderNames() []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		for ; p != ""; p = FolderParent(p) {
			if seen[strings.ToLower(p)] {
				return
			}
			seen[strings.ToLower(p)] = true
			out = append(out, p)
		}
	}
	for _, f := range s.Folders {
		add(f)
	}
	for _, a := range s.Aliases {
		add(a.Folder)
	}
	sort.SliceStable(out, func(i, j int) bool { return lessPath(out[i], out[j]) })
	return out
}

// Subfolders lists the folders directly inside parent ("" for the top level).
func (s *Store) Subfolders(parent string) []string {
	var out []string
	for _, f := range s.FolderNames() {
		if FolderParent(f) == parent {
			out = append(out, f)
		}
	}
	return out
}

// FolderExists reports whether a folder with that path (case-insensitive) exists.
func (s *Store) FolderExists(path string) bool {
	for _, f := range s.FolderNames() {
		if strings.EqualFold(f, path) {
			return true
		}
	}
	return false
}

// AddFolder creates an empty folder inside parent and returns its path.
func (s *Store) AddFolder(parent, name string) (string, error) {
	name, err := CleanFolderName(name)
	if err != nil {
		return "", err
	}
	if parent != "" && !s.FolderExists(parent) {
		return "", fmt.Errorf("folder %q does not exist", parent)
	}
	path := FolderPath(parent, name)
	if FolderDepth(path) >= MaxFolderDepth {
		return "", fmt.Errorf("folders can be nested %d deep at most", MaxFolderDepth)
	}
	if s.FolderExists(path) {
		return "", fmt.Errorf("a folder named %q already exists there", name)
	}
	s.Folders = append(s.Folders, path)
	return path, nil
}

// MoveFolder renames a folder and/or moves it into another one (parent "" for
// the top level), with everything in it, and returns the new path.
func (s *Store) MoveFolder(old, parent, name string) (string, error) {
	name, err := CleanFolderName(name)
	if err != nil {
		return "", err
	}
	if InFolder(parent, old) {
		return "", errors.New("a folder cannot go inside itself")
	}
	if parent != "" && !s.FolderExists(parent) {
		return "", fmt.Errorf("folder %q does not exist", parent)
	}
	path := FolderPath(parent, name)
	deepest := 0
	for _, f := range s.FolderNames() {
		if InFolder(f, old) {
			deepest = max(deepest, FolderDepth(f)-FolderDepth(old))
		}
	}
	if FolderDepth(path)+deepest >= MaxFolderDepth {
		return "", fmt.Errorf("folders can be nested %d deep at most", MaxFolderDepth)
	}
	if !strings.EqualFold(old, path) && s.FolderExists(path) {
		return "", fmt.Errorf("a folder named %q already exists there", name)
	}
	moved := func(p string) string { return path + strings.TrimPrefix(p, old) }
	found := false
	for i := range s.Folders {
		if InFolder(s.Folders[i], old) {
			found = found || s.Folders[i] == old
			s.Folders[i] = moved(s.Folders[i])
		}
	}
	if !found {
		s.Folders = append(s.Folders, path)
	}
	for i := range s.Aliases {
		if InFolder(s.Aliases[i].Folder, old) {
			s.Aliases[i].Folder = moved(s.Aliases[i].Folder)
		}
	}
	return path, nil
}

// DeleteFolder removes a folder and the folders in it. Their aliases move up
// into the deleted folder's parent; no alias is deleted.
func (s *Store) DeleteFolder(path string) {
	parent := FolderParent(path)
	out := s.Folders[:0]
	for _, f := range s.Folders {
		if !InFolder(f, path) {
			out = append(out, f)
		}
	}
	s.Folders = out
	if parent != "" && !s.FolderExists(parent) {
		s.Folders = append(s.Folders, parent) // keep the parent, even when it is now empty
	}
	for i := range s.Aliases {
		if InFolder(s.Aliases[i].Folder, path) {
			s.Aliases[i].Folder = parent
		}
	}
}

// FolderContents counts what a folder holds at any depth: aliases and folders.
func (s *Store) FolderContents(path string) (aliases, folders int) {
	for _, a := range s.Aliases {
		if InFolder(a.Folder, path) {
			aliases++
		}
	}
	for _, f := range s.FolderNames() {
		if f != path && InFolder(f, path) {
			folders++
		}
	}
	return aliases, folders
}
