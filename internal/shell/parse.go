// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package shell

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Loved-Ubuntu/aliastash/internal/store"
)

// ParseLines reads alias definitions ("alias name='command'", as bash's
// `alias -p` and zsh's `alias -L` print them, and as startup files have
// them). Other lines are ignored; definitions it cannot read are returned
// in bad.
func ParseLines(text string) (aliases []store.Alias, bad []string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "alias ")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		for strings.HasPrefix(rest, "-") { // options such as zsh's "--" or "-g"
			opt, after, _ := strings.Cut(rest, " ")
			if opt != "--" {
				bad = append(bad, line) // global or suffix aliases (zsh -g, -s) are not plain aliases
				rest = ""
				break
			}
			rest = strings.TrimSpace(after)
		}
		if rest == "" {
			continue
		}
		name, value, found := strings.Cut(rest, "=")
		if !found {
			continue // "alias name" only prints an alias
		}
		cmd, n, err := unquote(value)
		if err != nil || strings.TrimSpace(value[n:]) != "" && !strings.HasPrefix(strings.TrimSpace(value[n:]), "#") {
			bad = append(bad, line)
			continue
		}
		if CheckName(name) != nil || CheckCommand(cmd) != nil {
			bad = append(bad, line)
			continue
		}
		aliases = append(aliases, store.Alias{Name: name, Command: cmd})
	}
	return aliases, bad
}

// unquote reads one shell word from the start of s: bare, '…', "…" or $'…'
// parts, joined. It returns the word and how many bytes it used.
func unquote(s string) (string, int, error) {
	var b strings.Builder
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			return b.String(), i, nil
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return "", 0, errors.New("unterminated '")
			}
			b.WriteString(s[i+1 : i+1+end])
			i += end + 2
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			i += 2
			for {
				if i >= len(s) {
					return "", 0, errors.New("unterminated $'")
				}
				if s[i] == '\'' {
					i++
					break
				}
				if s[i] == '\\' && i+1 < len(s) {
					esc := map[byte]string{'n': "\n", 't': "\t", '\\': "\\", '\'': "'", '"': "\"", 'a': "\a", 'e': "\x1b", 'E': "\x1b"}
					if r, ok := esc[s[i+1]]; ok {
						b.WriteString(r)
						i += 2
						continue
					}
				}
				b.WriteByte(s[i])
				i++
			}
		case c == '"':
			i++
			for {
				if i >= len(s) {
					return "", 0, errors.New("unterminated \"")
				}
				if s[i] == '"' {
					i++
					break
				}
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\", s[i+1]) >= 0 {
					b.WriteByte(s[i+1])
					i += 2
					continue
				}
				b.WriteByte(s[i])
				i++
			}
		case c == '\\' && i+1 < len(s):
			b.WriteByte(s[i+1])
			i += 2
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), i, nil
}

// fromShell asks a shell for its aliases, as an interactive shell has them
// (so its startup files are read), or, with bare, the aliases the shell has
// of itself without any startup file. aliastash's own aliases are left out.
var fromShell = func(shell string, bare bool) (string, error) {
	path, err := exec.LookPath(shell)
	if err != nil {
		return "", errors.New("not installed: skipped")
	}
	args := []string{"-i", "-c", "alias -p"}
	switch {
	case shell == "zsh" && bare:
		args = []string{"-f", "-c", "alias -L"} // zsh defines run-help and which-command itself
	case shell == "zsh":
		args = []string{"-i", "-c", "alias -L"}
	case bare:
		args = []string{"--norc", "--noprofile", "-c", "alias -p"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "ALIASTASH_NO_LOAD=1")
	cmd.Stdin = nil
	var out bytes.Buffer
	cmd.Stdout = &out
	err = cmd.Run() // a startup file may print or fail; what was listed still counts
	if out.Len() == 0 && err != nil {
		return "", err
	}
	return out.String(), nil
}

// Found is what FromShells read from one shell.
type Found struct {
	Shell   string
	Aliases []store.Alias
	Bad     []string
	Err     error // the shell is missing or would not run
}

// FromShells reads the aliases bash and zsh have now, leaving out those a
// shell has of itself (such as zsh's run-help): only what the user set up counts.
func FromShells() []Found {
	var out []Found
	for _, sh := range []string{"bash", "zsh"} {
		text, err := fromShell(sh, false)
		f := Found{Shell: sh, Err: err}
		if err == nil {
			builtin := map[string]bool{}
			if bare, err := fromShell(sh, true); err == nil {
				defaults, _ := ParseLines(bare)
				for _, a := range defaults {
					builtin[a.Name+"\x00"+a.Command] = true
				}
			}
			all, bad := ParseLines(text)
			for _, a := range all {
				if !builtin[a.Name+"\x00"+a.Command] {
					f.Aliases = append(f.Aliases, a)
				}
			}
			f.Bad = bad
		}
		out = append(out, f)
	}
	return out
}

// Combine joins what the shells had into one list: an alias both shells have
// with the same command counts once.
func Combine(found []Found) []store.Alias {
	seen := map[string]bool{}
	var out []store.Alias
	for _, f := range found {
		for _, a := range f.Aliases {
			if !seen[a.Name+"\x00"+a.Command] {
				seen[a.Name+"\x00"+a.Command] = true
				out = append(out, a)
			}
		}
	}
	return out
}
