// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

// Package update replaces the running binary with a newer one: by default the
// latest release binary (checked against the release's SHA256SUMS), or, in
// source mode, a fresh build of the latest git source.
package update

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Update methods.
const (
	MethodRelease = "release" // download the latest release binary (default)
	MethodSource  = "source"  // git pull and build with Go
)

// DefaultRepoURL is where aliastash comes from.
const DefaultRepoURL = "https://github.com/Loved-Ubuntu/aliastash.git"

// help is where to read how to install what an update needs.
const help = "https://github.com/Loved-Ubuntu/aliastash#install"

// DefaultSourceDir is where source updates keep their git checkout.
func DefaultSourceDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "aliastash", "src")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "aliastash", "src")
}

// ManPath is where `aliastash man --install` puts the manual.
func ManPath() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "man", "man1", "aliastash.1")
}

// RefreshManual brings an installed manual up to date after an update: the
// new binary at self carries the new page, so it writes it.
func RefreshManual(self string) error {
	if _, err := os.Stat(ManPath()); err != nil {
		return nil // not installed: nothing to keep up to date
	}
	return exec.Command(self, "man", "--install").Run()
}

// Options configures an update run.
type Options struct {
	Method    string // MethodRelease (default) or MethodSource
	RepoURL   string
	Branch    string // source mode only
	SourceDir string // source mode only
	// ReleaseURL is where SHA256SUMS and the binaries are; derived from RepoURL when empty.
	ReleaseURL string
	// Exe is the binary to replace; the running executable when empty.
	Exe string
	Out io.Writer
}

// Result describes what the update produced.
type Result struct {
	Version   string
	Binary    string
	Installed bool
	UpToDate  bool
}

// Run updates the binary with the chosen method.
func Run(o Options) (Result, error) {
	if o.Out == nil {
		o.Out = io.Discard
	}
	if o.RepoURL == "" {
		o.RepoURL = DefaultRepoURL
	}
	if o.SourceDir == "" {
		o.SourceDir = DefaultSourceDir()
	}
	exe := o.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return Result{}, err
		}
	}
	// replace the program itself, not a link to it such as als
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if o.Method == MethodSource {
		return runSource(o, exe)
	}
	return runRelease(o, exe)
}

// runSource clones or pulls the repository, builds it and replaces exe.
func runSource(o Options, exe string) (Result, error) {
	var res Result
	out := o.Out
	if _, err := exec.LookPath("git"); err != nil {
		return res, errors.New("git is not installed (needed to update from source); see " + help)
	}
	goBin, err := findGo()
	if err != nil {
		return res, err
	}
	src := o.SourceDir
	if strings.HasPrefix(o.Branch, "-") || strings.HasPrefix(o.RepoURL, "-") {
		return res, errors.New("repository URL and branch may not start with '-'")
	}

	if _, err := os.Stat(filepath.Join(src, ".git")); err != nil {
		if entries, _ := os.ReadDir(src); len(entries) > 0 {
			return res, fmt.Errorf("%s exists but is not a git checkout", src)
		}
		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			return res, err
		}
		args := []string{"clone"}
		if o.Branch != "" {
			args = append(args, "--branch", o.Branch)
		}
		args = append(args, "--", o.RepoURL, src)
		if err := run(out, "", "git", args...); err != nil {
			return res, err
		}
	} else {
		if o.Branch != "" {
			if err := run(out, "", "git", "-C", src, "fetch", "origin"); err != nil {
				return res, err
			}
			if err := run(out, "", "git", "-C", src, "checkout", o.Branch); err != nil {
				return res, err
			}
		}
		// CI force-moves the rolling "latest" tag on every push; without --force
		// git refuses to update the local copy of it and the pull fails.
		if err := run(out, "", "git", "-C", src, "fetch", "--force", "--tags", "origin"); err != nil {
			return res, err
		}
		if err := run(out, "", "git", "-C", src, "pull", "--ff-only"); err != nil {
			return res, err
		}
	}

	v, _ := exec.Command("git", "-C", src, "describe", "--tags", "--always", "--dirty", "--exclude", "latest").Output()
	res.Version = strings.TrimSpace(string(v))

	writable := dirWritable(filepath.Dir(exe))
	tmp := exe + ".new"
	if !writable {
		tmp = filepath.Join(src, "aliastash")
	}
	ldflags := "-s -w -X main.version=" + res.Version
	if err := run(out, src, goBin, "build", "-trimpath", "-ldflags", ldflags, "-o", tmp, "."); err != nil {
		return res, err
	}
	res.Binary = tmp
	if !writable {
		return res, fmt.Errorf("built %s, but %s is not writable. Install it with:\n  sudo install -m 755 %s %s",
			tmp, filepath.Dir(exe), tmp, exe)
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return res, err
	}
	if err := os.Rename(tmp, exe); err != nil {
		return res, err
	}
	res.Binary, res.Installed = exe, true
	fmt.Fprintf(out, "\nInstalled %s (%s)\n", exe, res.Version)
	return res, nil
}

func run(out io.Writer, dir, name string, args ...string) error {
	fmt.Fprintf(out, "$ %s %s\n", filepath.Base(name), strings.Join(args, " "))
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "CGO_ENABLED=0")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(name), args[0], err)
	}
	return nil
}

func findGo() (string, error) {
	if p, err := exec.LookPath("go"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "go", "bin", "go"),
		filepath.Join(home, "go", "bin", "go"),
		"/usr/local/go/bin/go",
		"/usr/lib/go/bin/go",
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Go is not installed (needed to update from source); see " + help)
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".aliastash-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}
