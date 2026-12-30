// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package store

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestLoadSaveAndStarter(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := Load()
	if err != nil || s.Exists() || len(s.Aliases) != 1 || s.Aliases[0].Name != "als" || s.Aliases[0].Command != "aliastash" {
		t.Fatalf("new store %+v %v", s, err)
	}
	if err := s.Put("", Alias{Name: "gs", Command: "git status", Folder: "git"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("", Alias{Name: "gs", Command: "other"}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(Path()); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	s, _ = Load()
	if len(s.Aliases) != 2 || s.Get("gs").Folder != "git" {
		t.Fatalf("reloaded %+v", s.Aliases)
	}
	// rename through Put, then delete
	if err := s.Put("gs", Alias{Name: "gst", Command: "git status"}); err != nil || s.Get("gs") != nil || s.Get("gst") == nil {
		t.Fatalf("rename: %v %+v", err, s.Aliases)
	}
	if !s.Delete("gst") || s.Delete("gst") {
		t.Fatal("delete")
	}
}

func TestExportImport(t *testing.T) {
	s := &Store{Aliases: []Alias{{Name: "gs", Command: "git status", Folder: "git"}, {Name: "ll", Command: "ls -l"}}, Folders: []string{"empty"}}
	data, err := s.Export()
	if err != nil || !strings.Contains(string(data), `"format": "aliastash-export"`) {
		t.Fatalf("export %s %v", data, err)
	}
	aliases, folders, err := ParseExport(data)
	if err != nil || len(aliases) != 2 || !reflect.DeepEqual(folders, []string{"empty"}) {
		t.Fatalf("parse %v %v %v", aliases, folders, err)
	}
	if _, _, err := ParseExport([]byte(`{"aliases": []}`)); err == nil {
		t.Fatal("not an export, accepted")
	}

	other := &Store{Aliases: []Alias{{Name: "ll", Command: "ls -la"}, {Name: "gs", Command: "git status"}}}
	m := other.Merge(aliases, folders, false)
	if !reflect.DeepEqual(m.Same, []string{"gs"}) || !reflect.DeepEqual(m.Differs, []string{"ll"}) || len(m.Added) != 0 {
		t.Fatalf("merge %+v", m)
	}
	if other.Get("ll").Command != "ls -la" || !other.FolderExists("empty") {
		t.Fatal("merge changed an existing alias or lost a folder")
	}
	m = other.Merge(aliases, folders, true)
	if len(m.Added) != 2 || other.Get("ll").Command != "ls -l" || len(other.Aliases) != 2 {
		t.Fatalf("replace %+v %+v", m, other.Aliases)
	}
}

func TestFolders(t *testing.T) {
	s := &Store{}
	for _, f := range [][2]string{{"", "git"}, {"git", "remote"}, {"", "k8s"}} {
		if _, err := s.AddFolder(f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	s.Aliases = []Alias{{Name: "gp", Command: "git push", Folder: "git/remote"}, {Name: "gs", Command: "git status", Folder: "git"}}
	if got := s.FolderNames(); !reflect.DeepEqual(got, []string{"git", "git/remote", "k8s"}) {
		t.Fatalf("names %q", got)
	}
	if p, err := s.MoveFolder("git/remote", "k8s", "r"); err != nil || p != "k8s/r" || s.Get("gp").Folder != "k8s/r" {
		t.Fatalf("move %q %v %+v", p, err, s.Get("gp"))
	}
	if _, err := s.MoveFolder("k8s", "k8s/r", "x"); err == nil {
		t.Fatal("moved into itself")
	}
	s.DeleteFolder("k8s")
	if s.Get("gp").Folder != "" || s.FolderExists("k8s/r") {
		t.Fatalf("delete: %+v %q", s.Get("gp"), s.FolderNames())
	}
	if a, f := s.FolderContents("git"); a != 1 || f != 0 {
		t.Fatalf("contents %d %d", a, f)
	}
}
