// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

// aliastash lists, adds and removes shell aliases for bash and zsh.
package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/term"

	"github.com/Loved-Ubuntu/aliastash/internal/shell"
	"github.com/Loved-Ubuntu/aliastash/internal/store"
	"github.com/Loved-Ubuntu/aliastash/internal/ui"
	"github.com/Loved-Ubuntu/aliastash/internal/update"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

//go:embed aliastash.1
var manPage []byte

const usage = `aliastash - your shell aliases in one place (also: als)

Usage:
  aliastash                      open the interactive list
  aliastash list                 print all aliases
  aliastash add <name> <command> add an alias (--folder f, --note n, --force to replace)
  aliastash rm <name>...         remove aliases
  aliastash setup [--remove]     load aliastash in ~/.bashrc and ~/.zshrc (or stop)
  aliastash import --shells      add the aliases bash and zsh have now
  aliastash import <file> [--replace]   load an export or a file with alias lines
  aliastash export <file>        save all aliases to a file
  aliastash completion bash|zsh  print a tab completion script
  aliastash man [--install]      show the manual (--install: for "man aliastash")
  aliastash update [--source]    update to the latest release (or build from source)
  aliastash version              print the version
`

const legal = `Copyright (C) 2026 Loved-Ubuntu and aliastash contributors
License GPL-3.0-or-later <https://www.gnu.org/licenses/gpl-3.0.html>
This is free software: you are free to change and redistribute it, as long as
your version is open source under the same license. There is NO WARRANTY.
Source: https://github.com/Loved-Ubuntu/aliastash`

func main() {
	st, err := store.Load()
	if err != nil {
		fail(err)
	}
	if len(os.Args) < 2 {
		if !term.IsTerminal(int(os.Stdout.Fd())) {
			listCmd(st)
			return
		}
		if err := ui.Run(st, version); err != nil {
			fail(err)
		}
		return
	}
	args := os.Args[2:]
	switch os.Args[1] {
	case "__complete":
		for _, c := range complete(st, args) {
			fmt.Println(c)
		}
	case "-h", "--help", "help":
		fmt.Print(usage)
	case "-v", "--version", "version":
		fmt.Println("aliastash", version)
		fmt.Println(legal)
	case "list", "ls":
		listCmd(st)
	case "add":
		addCmd(st, args)
	case "rm", "remove", "del":
		rmCmd(st, args)
	case "setup":
		setupCmd(st, args)
	case "import":
		importCmd(st, args)
	case "export":
		exportCmd(st, args)
	case "completion":
		shellName := ""
		if len(args) > 0 {
			shellName = args[0]
		}
		s, err := completionScript(shellName)
		if err != nil {
			fail(err)
		}
		fmt.Print(s)
	case "man":
		manCmd(args)
	case "update":
		updateCmd(st, args)
	default:
		fail(fmt.Errorf("unknown command %q (see aliastash help)", os.Args[1]))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "aliastash:", err)
	os.Exit(1)
}

// save writes the store and the shell file, so open shells pick it up.
func save(st *store.Store) {
	if err := st.Save(); err != nil {
		fail(err)
	}
	if err := shell.Write(st.Aliases); err != nil {
		fail(err)
	}
}

func listCmd(st *store.Store) {
	w := 0
	for _, a := range st.Aliases {
		w = max(w, len(a.Name))
	}
	for _, a := range st.Aliases {
		line := fmt.Sprintf("%-*s  %s", w, a.Name, a.Command)
		if a.Folder != "" {
			line += "   [" + a.Folder + "]"
		}
		fmt.Println(line)
	}
}

func addCmd(st *store.Store, args []string) {
	var a store.Alias
	force := false
	var rest []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--force", "-f":
			force = true
		case "--folder", "--note":
			if i+1 >= len(args) {
				fail(fmt.Errorf("%s needs a value", args[i]))
			}
			if args[i] == "--folder" {
				a.Folder = args[i+1]
			} else {
				a.Note = args[i+1]
			}
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	if len(rest) < 2 {
		fail(errors.New(`usage: aliastash add <name> <command>   e.g. aliastash add gs 'git status'`))
	}
	a.Name, a.Command = rest[0], strings.Join(rest[1:], " ")
	if err := shell.CheckName(a.Name); err != nil {
		fail(err)
	}
	if err := shell.CheckCommand(a.Command); err != nil {
		fail(err)
	}
	old := ""
	if st.Get(a.Name) != nil {
		if !force {
			fail(fmt.Errorf("%s already exists (use --force to replace it)", a.Name))
		}
		old = a.Name
	}
	if err := st.Put(old, a); err != nil {
		fail(err)
	}
	save(st)
	fmt.Println("Added", shell.Line(a))
	if p, err := exec.LookPath(a.Name); err == nil {
		fmt.Println("Note: it hides the command", p)
	}
	warnNotSetUp()
}

// warnNotSetUp says so when no startup file loads aliastash: the aliases
// are saved, but no shell has them yet.
func warnNotSetUp() {
	for _, p := range shell.Startup() {
		if shell.Hooked(p) {
			return
		}
	}
	fmt.Println("Note: your shells do not load aliastash yet, so the alias does not work there: run aliastash setup")
}

func rmCmd(st *store.Store, args []string) {
	if len(args) == 0 {
		fail(errors.New("usage: aliastash rm <name>..."))
	}
	for _, n := range args {
		if !st.Delete(n) {
			fail(fmt.Errorf("no alias named %q", n))
		}
	}
	save(st)
	fmt.Println("Removed", strings.Join(args, ", "))
}

func setupCmd(st *store.Store, args []string) {
	if len(args) == 1 && args[0] == "--remove" {
		changed, err := shell.Unsetup()
		if err != nil {
			fail(err)
		}
		if len(changed) == 0 {
			fmt.Println("aliastash was not set up")
			return
		}
		fmt.Println("Removed the aliastash line from", strings.Join(changed, ", "))
		return
	}
	save(st) // the files the line reads
	r, err := shell.Setup()
	if err != nil {
		fail(err)
	}
	for _, p := range r.Added {
		fmt.Println("Added one line to", p)
	}
	for _, p := range r.Already {
		fmt.Println("Already set up in", p)
	}
	if len(r.Added)+len(r.Already) == 0 {
		fail(errors.New("no ~/.bashrc or ~/.zshrc to add the line to"))
	}
	if len(r.Added) > 0 {
		fmt.Println("New shells have your aliases. In this shell, run: . " + shell.Quote(shell.InitFile()))
	}
}

func importCmd(st *store.Store, args []string) {
	replace, shells, file := false, false, ""
	for _, a := range args {
		switch a {
		case "--replace":
			replace = true
		case "--shells":
			shells = true
		default:
			file = a
		}
	}
	var in []store.Alias
	var folders []string
	switch {
	case shells && file == "" && !replace:
		found := shell.FromShells()
		for _, f := range found {
			if f.Err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", f.Shell, f.Err)
			}
			for _, b := range f.Bad {
				fmt.Fprintf(os.Stderr, "%s: skipped (not a plain alias): %s\n", f.Shell, b)
			}
		}
		in = shell.Combine(found)
	case file != "" && !shells:
		var err error
		in, folders, err = ui.ReadImport(file)
		if err != nil {
			fail(err)
		}
	default:
		fail(errors.New("usage: aliastash import --shells, or aliastash import <file> [--replace]"))
	}
	r := st.Merge(in, folders, replace)
	save(st)
	fmt.Printf("Imported %d alias(es)", len(r.Added))
	if len(r.Same) > 0 {
		fmt.Printf(", %d already here", len(r.Same))
	}
	fmt.Println()
	if len(r.Differs) > 0 {
		sort.Strings(r.Differs)
		fmt.Println("Kept as they are here (another command in the import):", strings.Join(r.Differs, ", "))
	}
}

func exportCmd(st *store.Store, args []string) {
	if len(args) != 1 {
		fail(errors.New("usage: aliastash export <file>"))
	}
	if _, err := os.Stat(args[0]); err == nil {
		fail(fmt.Errorf("%s exists: pick another name", args[0]))
	}
	data, err := st.Export()
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(args[0], data, 0o600); err != nil {
		fail(err)
	}
	fmt.Printf("Exported %d aliases to %s\n", len(st.Aliases), args[0])
}

// updateCmd replaces aliastash with the latest release, or a fresh source build.
func updateCmd(st *store.Store, args []string) {
	s := st.Settings
	opts := update.Options{Method: s.UpdateMethod, RepoURL: s.RepoURL, Branch: s.Branch, Out: os.Stdout}
	if s.SourceDir != "" {
		opts.SourceDir = expandHome(s.SourceDir)
	}
	for _, a := range args {
		switch a {
		case "--source":
			opts.Method = update.MethodSource
		case "--release":
			opts.Method = update.MethodRelease
		default:
			fail(fmt.Errorf("unknown option %q (use --source or --release)", a))
		}
	}
	res, err := update.Run(opts)
	if err != nil {
		fail(err)
	}
	if !res.UpToDate {
		if err := update.RefreshManual(res.Binary); err != nil {
			fmt.Fprintln(os.Stderr, "aliastash: could not update the manual:", err)
		}
	}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func manCmd(args []string) {
	switch {
	case len(args) == 1 && args[0] == "--install":
		if err := store.WriteFile(update.ManPath(), manPage, 0o644); err != nil {
			fail(err)
		}
		// man als: a page that points at aliastash(1), as man pages do for a second name
		als := filepath.Join(filepath.Dir(update.ManPath()), "als.1")
		if err := store.WriteFile(als, []byte(".so man1/aliastash.1\n"), 0o644); err != nil {
			fail(err)
		}
		fmt.Println("Installed the manual as", update.ManPath(), "(read it with: man aliastash, or man als)")
		return
	case len(args) > 0:
		fail(errors.New("usage: aliastash man [--install]"))
	}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		if _, err := exec.LookPath("man"); err == nil {
			cmd := exec.Command("man", "-l", "-")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(manPage), os.Stdout, os.Stderr
			if cmd.Run() == nil {
				return
			}
		}
	}
	os.Stdout.Write(manPage)
}
