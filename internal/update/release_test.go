// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRelease serves SHA256SUMS and a "binary" (a shell script printing a version).
func fakeRelease(t *testing.T, version string, corrupt bool) (url string, binary []byte) {
	t.Helper()
	binary = []byte("#!/bin/sh\necho 'aliastash " + version + "'\n")
	sum := sha256.Sum256(binary)
	asset := "aliastash-linux-" + runtime.GOARCH
	sums := fmt.Sprintf("%s  %s\n%s  aliastash-linux-other\n", hex.EncodeToString(sum[:]), asset, strings.Repeat("0", 64))
	served := binary
	if corrupt {
		served = append([]byte(nil), binary...)
		served[len(served)-2] = 'X'
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/SHA256SUMS":
			fmt.Fprint(w, sums)
		case "/latest/" + asset:
			w.Write(served)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/latest", binary
}

func linuxRelease(t *testing.T) {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("release binaries are linux amd64/arm64 only")
	}
}

// installed is an old binary, reached through the link als like in a real install.
func installed(t *testing.T) (exe, link string) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, "aliastash")
	if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	link = filepath.Join(dir, "als")
	if err := os.Symlink("aliastash", link); err != nil {
		t.Fatal(err)
	}
	return exe, link
}

func TestReleaseUpdate(t *testing.T) {
	linuxRelease(t)
	url, binary := fakeRelease(t, "v9.9.9", false)
	exe, link := installed(t)

	res, err := Run(Options{ReleaseURL: url, Exe: link}) // started as als
	if err != nil {
		t.Fatal(err)
	}
	if !res.Installed || res.Version != "v9.9.9" || res.Binary != exe {
		t.Fatalf("result %+v", res)
	}
	if got, _ := os.ReadFile(exe); string(got) != string(binary) {
		t.Fatal("binary not replaced")
	}
	if target, err := os.Readlink(link); err != nil || target != "aliastash" {
		t.Fatalf("the als link was replaced: %q %v", target, err)
	}
	if st, _ := os.Stat(exe); st.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", st.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".aliastash-update-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
	res, err = Run(Options{ReleaseURL: url, Exe: exe})
	if err != nil || !res.UpToDate || res.Installed {
		t.Fatalf("second run: %+v %v", res, err)
	}
}

func TestReleaseChecksumMismatch(t *testing.T) {
	linuxRelease(t)
	url, _ := fakeRelease(t, "v6.6.6", true)
	exe, _ := installed(t)
	_, err := Run(Options{ReleaseURL: url, Exe: exe})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want checksum error, got %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old binary" {
		t.Fatal("binary was replaced despite a bad checksum")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".aliastash-update-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

// TestNoReleaseYet: before CI has published a release, the error says so plainly.
func TestNoReleaseYet(t *testing.T) {
	linuxRelease(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	exe, _ := installed(t)
	_, err := Run(Options{ReleaseURL: srv.URL + "/latest", Exe: exe})
	if err == nil || !strings.Contains(err.Error(), "no release has been published") {
		t.Fatalf("error %v", err)
	}
}

func TestReleaseURL(t *testing.T) {
	good := map[string]string{
		"https://github.com/Loved-Ubuntu/aliastash.git": "https://github.com/Loved-Ubuntu/aliastash/releases/download/latest",
		"https://github.com/someone/fork/":              "https://github.com/someone/fork/releases/download/latest",
	}
	for in, want := range good {
		if got, err := ReleaseURL(in); err != nil || got != want {
			t.Errorf("ReleaseURL(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "git@github.com:a/b.git", "https://gitlab.com/a/b", "http://github.com/a/b", "https://github.com/a", "https://github.com/a/b/c"} {
		if _, err := ReleaseURL(bad); err == nil {
			t.Errorf("ReleaseURL(%q) accepted", bad)
		}
	}
}
