// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package main

import (
	"bytes"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/Loved-Ubuntu/aliastash/internal/store"
)

func TestComplete(t *testing.T) {
	st := &store.Store{Aliases: []store.Alias{{Name: "gs"}, {Name: "gp"}, {Name: "ll"}}, Folders: []string{"git"}}
	for _, tc := range []struct {
		words []string
		want  []string
	}{
		{[]string{"aliastash", "r"}, []string{"rm"}},
		{[]string{"aliastash", "rm", "g"}, []string{"gs", "gp"}},
		{[]string{"aliastash", "add", "x", "y", "--folder", ""}, []string{"git"}},
		{[]string{"aliastash", "import", "--"}, []string{"--shells", "--replace"}},
		{[]string{"aliastash", "export", "out"}, nil},
	} {
		if got := complete(st, tc.words); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %q, want %q", tc.words, got, tc.want)
		}
	}
}

// TestManPage: groff reads the page without warnings, it stays short, and
// every command is in it.
func TestManPage(t *testing.T) {
	if _, err := exec.LookPath("groff"); err != nil {
		t.Skip("groff is not installed")
	}
	cmd := exec.Command("groff", "-man", "-Tutf8", "-ww", "-rLL=80n", "-P", "-cbou")
	cmd.Stdin = bytes.NewReader(manPage)
	var out, warn bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &warn
	if err := cmd.Run(); err != nil || warn.Len() > 0 {
		t.Fatalf("groff: %v\n%s", err, warn.String())
	}
	text := out.String()
	if n := strings.Count(text, "\n"); n > 100 {
		t.Errorf("the manual is %d lines: keep it short", n)
	}
	for _, c := range commands {
		if c != "help" && !strings.Contains(text, "\n       "+c) {
			t.Errorf("command %q is not described", c)
		}
	}
}
