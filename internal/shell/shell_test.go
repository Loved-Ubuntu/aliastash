// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package shell

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Loved-Ubuntu/aliastash/internal/store"
)

// tricky are commands that are easy to get wrong when quoting.
var tricky = []store.Alias{
	{Name: "gs", Command: "git status"},
	{Name: "say", Command: `echo "it's $HOME" \ done`},
	{Name: "q1", Command: `printf '%s\n' 'single' "double"`},
	{Name: "ll", Command: "ls -alF --color=auto"},
	{Name: "up.2", Command: "cd ../.. && pwd"},
}

func need(t *testing.T, shell string) {
	t.Helper()
	if _, err := exec.LookPath(shell); err != nil {
		t.Skipf("%s is not installed", shell)
	}
}

// run runs a script in a shell with aliastash's files in a temporary place.
func run(t *testing.T, shell, script string) string {
	t.Helper()
	cmd := exec.Command(shell, "-c", script)
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+os.Getenv("XDG_CONFIG_HOME"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", shell, err, out)
	}
	return string(out)
}

func TestCheckName(t *testing.T) {
	for _, ok := range []string{"gs", "ll", "up.2", "git-st", "a_b", "k8s:ctx"} {
		if err := CheckName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-x", "a b", "a=b", "a/b", "a'b", "$x", "a;b", "a`b", strings.Repeat("x", 65)} {
		if CheckName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if CheckCommand("echo a\necho b") == nil || CheckCommand("  ") == nil {
		t.Error("bad command accepted")
	}
}

// TestRoundTrip: what aliastash writes, bash defines exactly, and reading it
// back from bash gives the same aliases.
func TestRoundTrip(t *testing.T) {
	for _, sh := range []string{"bash", "zsh"} {
		t.Run(sh, func(t *testing.T) {
			need(t, sh)
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			if err := Write(tricky); err != nil {
				t.Fatal(err)
			}
			list := "alias -p"
			if sh == "zsh" {
				list = "alias -L"
			}
			out := run(t, sh, ". "+Quote(AliasesFile())+"; "+list)
			got, bad := ParseLines(out)
			if len(bad) > 0 {
				t.Fatalf("unreadable: %q", bad)
			}
			// a shell may have aliases of its own (zsh: run-help, which-command)
			builtin, _ := ParseLines(run(t, sh, list))
			own := map[string]bool{}
			for _, a := range builtin {
				own[a.Name+"\x00"+a.Command] = true
			}
			want := map[string]string{}
			for _, a := range tricky {
				want[a.Name] = a.Command
			}
			have := map[string]string{}
			for _, a := range got {
				if !own[a.Name+"\x00"+a.Command] {
					have[a.Name] = a.Command
				}
			}
			if !reflect.DeepEqual(have, want) {
				t.Fatalf("%s has\n%q\nwant\n%q\n(raw: %s)", sh, have, want, out)
			}
			// and the alias runs as typed (eval: zsh reads a whole -c script
			// before running it, so an alias is only seen in code read later)
			if out := run(t, sh, "shopt -s expand_aliases 2>/dev/null; . "+Quote(AliasesFile())+"\neval q1"); out != "single\ndouble\n" {
				t.Fatalf("q1 printed %q", out)
			}
		})
	}
}

// TestReload: init.sh picks up a change before the next prompt, and an alias
// deleted in aliastash disappears from the open shell.
func TestReload(t *testing.T) {
	// what the shell runs before a prompt: bash's PROMPT_COMMAND, zsh's precmd hooks
	prompt := map[string]string{
		"bash": `eval "$PROMPT_COMMAND"`,
		"zsh":  `for f in $precmd_functions; do $f; done`,
	}
	for _, sh := range []string{"bash", "zsh"} {
		t.Run(sh, func(t *testing.T) {
			need(t, sh)
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			if err := Write([]store.Alias{{Name: "old", Command: "echo old"}, {Name: "keep", Command: "echo keep"}}); err != nil {
				t.Fatal(err)
			}
			// a stand-in for "the user saved in aliastash" between two prompts
			exe, _ := os.Executable()
			script := `. ` + Quote(InitFile()) + `
alias old >/dev/null && echo "start: old"
ALIASTASH_TEST_WRITE=1 ` + Quote(exe) + ` -test.run=TestHelperWrite >/dev/null
` + prompt[sh] + `
alias old >/dev/null 2>&1 || echo "after: old gone"
alias new
alias keep
`
			out := run(t, sh, script)
			// bash prints "alias new='echo new'", zsh "new='echo new'"
			for _, want := range []string{"start: old", "after: old gone", "new='echo new'", "keep='echo keep'"} {
				if !strings.Contains(out, want) {
					t.Fatalf("missing %q in:\n%s", want, out)
				}
			}
		})
	}
}

// TestHelperWrite is run by TestReload as a separate process.
func TestHelperWrite(t *testing.T) {
	if os.Getenv("ALIASTASH_TEST_WRITE") != "1" {
		t.Skip("helper for TestReload")
	}
	if err := Write([]store.Alias{{Name: "new", Command: "echo new"}, {Name: "keep", Command: "echo keep"}}); err != nil {
		t.Fatal(err)
	}
}

func TestSetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	bashrc := filepath.Join(home, ".bashrc")
	os.WriteFile(bashrc, []byte("# my bashrc\nalias ll='ls -l'"), 0o640) // no final newline

	r, err := Setup()
	if err != nil || len(r.Added) != 1 || r.Added[0] != bashrc || len(r.Skipped) != 1 {
		t.Fatalf("setup %+v %v", r, err)
	}
	data, _ := os.ReadFile(bashrc)
	if string(data) != "# my bashrc\nalias ll='ls -l'\n"+SetupLine()+"\n" {
		t.Fatalf("bashrc:\n%s", data)
	}
	if st, _ := os.Stat(bashrc); st.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %v", st.Mode().Perm())
	}
	if r, _ := Setup(); len(r.Already) != 1 || len(r.Added) != 0 {
		t.Fatalf("second setup %+v", r)
	}
	changed, err := Unsetup()
	if err != nil || len(changed) != 1 {
		t.Fatalf("unsetup %v %v", changed, err)
	}
	if data, _ := os.ReadFile(bashrc); string(data) != "# my bashrc\nalias ll='ls -l'\n" {
		t.Fatalf("after unsetup:\n%q", data)
	}
}

func TestParseLines(t *testing.T) {
	text := `alias gs='git status'
alias -- -='cd -'
alias say=$'echo it\'s'
alias dq="echo \"hi\" \$HOME"
alias -g G='| grep'
alias plain=ls
alias broken='oops
something else
alias c='clear' # a comment`
	got, bad := ParseLines(text)
	want := []store.Alias{{Name: "gs", Command: "git status"}, {Name: "say", Command: "echo it's"},
		{Name: "dq", Command: `echo "hi" $HOME`}, {Name: "plain", Command: "ls"}, {Name: "c", Command: "clear"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// "-" is not a name aliastash accepts, -g is a zsh global alias, and the broken one is broken
	if len(bad) != 3 {
		t.Fatalf("bad %q", bad)
	}
}

// TestFromShellsSkipsShellDefaults: aliases a shell has of itself, such as
// zsh's run-help, are not imported; one the user changed is.
func TestFromShellsSkipsShellDefaults(t *testing.T) {
	old := fromShell
	t.Cleanup(func() { fromShell = old })
	fromShell = func(shell string, bare bool) (string, error) {
		switch {
		case shell == "bash":
			return "", errors.New("not installed: skipped")
		case bare:
			return "alias run-help=man\nalias which-command=whence\n", nil
		}
		return "alias gs='git status'\nalias run-help=man\nalias which-command='type -a'\n", nil
	}
	found := FromShells()
	var zsh Found
	for _, f := range found {
		if f.Shell == "zsh" {
			zsh = f
		}
	}
	want := []store.Alias{{Name: "gs", Command: "git status"}, {Name: "which-command", Command: "type -a"}}
	if !reflect.DeepEqual(zsh.Aliases, want) {
		t.Fatalf("imported %q, want %q", zsh.Aliases, want)
	}
}

func TestFromShellsSkipsOwnAliases(t *testing.T) {
	need(t, "bash")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	os.WriteFile(filepath.Join(home, ".bashrc"), []byte("alias mine='echo mine'\n"), 0o644)
	Write([]store.Alias{{Name: "ours", Command: "echo ours"}})
	Setup()
	var bash Found
	for _, f := range FromShells() {
		if f.Shell == "bash" {
			bash = f
		}
	}
	if bash.Err != nil {
		t.Fatal(bash.Err)
	}
	names := map[string]bool{}
	for _, a := range bash.Aliases {
		names[a.Name] = true
	}
	if !names["mine"] || names["ours"] {
		t.Fatalf("aliases read from bash: %+v", bash.Aliases)
	}
}
