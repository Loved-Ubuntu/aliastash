// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/Loved-Ubuntu/aliastash/internal/shell"
	"github.com/Loved-Ubuntu/aliastash/internal/store"
)

func testModel(t *testing.T) Model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	st, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	st.Aliases = append(st.Aliases, store.Alias{Name: "gs", Command: "git status", Folder: "git"},
		store.Alias{Name: "ll", Command: "ls -alF"})
	zone.NewGlobal()
	out, _ := New(st, "test").Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return out.(Model)
}

func key(m Model, k tea.KeyType) Model {
	out, _ := m.Update(tea.KeyMsg{Type: k})
	return out.(Model)
}

func press(m Model, s string) Model {
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return out.(Model)
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m = press(m, string(r))
	}
	return m
}

func rowTexts(m Model) []string {
	rows, _, _ := m.rows()
	var out []string
	for _, r := range rows {
		out = append(out, strings.TrimSpace(r.text))
	}
	return out
}

func TestAddEditCloneDelete(t *testing.T) {
	m := testModel(t)
	if rows := rowTexts(m); len(rows) != 3 || !strings.HasPrefix(rows[0], "▸ git") || !strings.HasPrefix(rows[1], "als") {
		t.Fatalf("start rows %q", rows)
	}
	if !strings.Contains(m.status, "Shell setup") {
		t.Fatalf("no setup hint: %q", m.status)
	}

	// add
	m = press(m, "a")
	m = typeText(m, "gp")
	m = key(m, tea.KeyDown)
	m = typeText(m, "git push")
	m = key(m, tea.KeyCtrlS)
	if m.screen != screenMain || m.st.Get("gp") == nil {
		t.Fatalf("not added (form err %q)", m.form.err)
	}
	data, _ := os.ReadFile(shell.AliasesFile())
	if !strings.Contains(string(data), "alias gp='git push'") || !strings.Contains(m.status, "Saved gp") {
		t.Fatalf("shell file:\n%s\nstatus %q", data, m.status)
	}

	// a bad name is refused in the form
	m = press(m, "a")
	m = typeText(m, "a b")
	m = key(m, tea.KeyDown)
	m = typeText(m, "x")
	m = key(m, tea.KeyCtrlS)
	if m.screen != screenForm || m.form.err == "" {
		t.Fatal("bad name accepted")
	}
	m = key(m, tea.KeyEsc)

	// edit gp: rename to gpu
	m.selectAlias("gp")
	m = key(m, tea.KeyEnter)
	if m.form == nil || m.form.get("command") != "git push" {
		t.Fatal("edit form")
	}
	m.form.field("name").input.SetValue("gpu")
	m = key(m, tea.KeyCtrlS)
	if m.st.Get("gp") != nil || m.st.Get("gpu") == nil {
		t.Fatalf("rename: %+v", m.st.Aliases)
	}

	// clone: cancel adds nothing, save adds a copy
	m.selectAlias("gpu")
	m = press(m, "C")
	if m.form.get("name") != "gpu-copy" {
		t.Fatalf("clone name %q", m.form.get("name"))
	}
	n := len(m.st.Aliases)
	m = key(m, tea.KeyEsc)
	if len(m.st.Aliases) != n {
		t.Fatal("cancelled clone added an alias")
	}
	m = press(m, "C")
	m = key(m, tea.KeyCtrlS)
	if m.st.Get("gpu-copy") == nil || m.st.Get("gpu-copy").Command != "git push" {
		t.Fatal("clone not saved")
	}

	// delete
	m.selectAlias("gpu-copy")
	m = press(m, "d")
	m = press(m, "y")
	if m.st.Get("gpu-copy") != nil {
		t.Fatal("not deleted")
	}
	if data, _ := os.ReadFile(shell.AliasesFile()); strings.Contains(string(data), "gpu-copy=") {
		t.Fatal("deleted alias still in the shell file")
	}
	reloaded, _ := store.Load()
	if reloaded.Get("gpu") == nil || reloaded.Get("gpu-copy") != nil {
		t.Fatal("not saved to disk")
	}
}

func TestFoldersAndSearch(t *testing.T) {
	m := testModel(t)
	m = key(m, tea.KeyEnter) // open git
	if rows := rowTexts(m); !strings.HasPrefix(rows[1], "gs") {
		t.Fatalf("open: %q", rows)
	}
	m = press(m, "n") // inside git
	if m.form.get("parent") != "git" {
		t.Fatalf("parent %q", m.form.get("parent"))
	}
	m = typeText(m, "remote")
	m = key(m, tea.KeyEnter)
	if !m.st.FolderExists("git/remote") {
		t.Fatal("folder not made")
	}
	m.searching = false
	m.query = "status"
	if rows := rowTexts(m); len(rows) != 2 || !strings.HasPrefix(rows[1], "gs") {
		t.Fatalf("search: %q", rows)
	}
	m.query = ""
	m.selectFolder("git")
	m = press(m, "d")
	m = press(m, "y")
	if m.st.Get("gs").Folder != "" || m.st.FolderExists("git") {
		t.Fatal("deleting the folder lost or kept something")
	}
}

func TestSetupFromSettings(t *testing.T) {
	m := testModel(t)
	bashrc := filepath.Join(os.Getenv("HOME"), ".bashrc")
	os.WriteFile(bashrc, []byte("# mine\n"), 0o644)
	m.switchTab(tabSettings)
	m.cursor[tabSettings] = actSetup
	m = key(m, tea.KeyEnter)
	if !shell.Hooked(bashrc) || !strings.Contains(m.status, "Set up:") {
		t.Fatalf("setup: %q", m.status)
	}
	if _, err := os.Stat(shell.InitFile()); err != nil {
		t.Fatal("init.sh not written")
	}
	m = key(m, tea.KeyEnter) // now it asks to remove
	if m.screen != screenConfirm {
		t.Fatal("no confirm to remove")
	}
	m = press(m, "y")
	if shell.Hooked(bashrc) {
		t.Fatal("not removed")
	}
}

// TestAsksForSetupOnOpen: with a startup file that does not load aliastash,
// opening it asks to set up; yes does, no is remembered.
func TestAsksForSetupOnOpen(t *testing.T) {
	m := testModel(t) // no ~/.bashrc: nothing to ask
	if m.screen != screenMain {
		t.Fatal("asked without a startup file")
	}
	bashrc := filepath.Join(os.Getenv("HOME"), ".bashrc")
	os.WriteFile(bashrc, []byte("# mine\n"), 0o644)

	m = New(m.st, "test")
	if m.screen != screenConfirm || !m.confirm.yes || !strings.Contains(m.confirm.message, "~/.bashrc") {
		t.Fatalf("no setup question: screen %d %+v", m.screen, m.confirm)
	}
	m = key(m, tea.KeyEnter) // yes
	if !shell.Hooked(bashrc) || !strings.Contains(m.status, "new terminals have your aliases") {
		t.Fatalf("not set up: %q", m.status)
	}
	if m = New(m.st, "test"); m.screen != screenMain {
		t.Fatal("asked again after setup")
	}

	// no is remembered
	shell.Unsetup()
	m = New(m.st, "test")
	m = press(m, "n")
	if shell.Hooked(bashrc) || !m.st.Settings.NoSetupPrompt {
		t.Fatal("no was not respected")
	}
	if m = New(m.st, "test"); m.screen != screenMain {
		t.Fatal("asked again after no")
	}
}

func TestImportFromShellsAsks(t *testing.T) {
	m := testModel(t)
	out, _ := m.Update(shellsMsg{found: []shell.Found{
		{Shell: "bash", Aliases: []store.Alias{{Name: "ll", Command: "ls -alF"}, {Name: "k", Command: "kubectl"}}},
		{Shell: "zsh", Err: os.ErrNotExist},
	}})
	m = out.(Model)
	if m.screen != screenConfirm || !strings.Contains(m.confirm.message, "Add 1 alias") || !strings.Contains(m.confirm.message, "zsh not installed") {
		t.Fatalf("dialog %+v", m.confirm)
	}
	if m.st.Get("k") != nil {
		t.Fatal("added before yes")
	}
	m = key(m, tea.KeyEnter)
	if m.st.Get("k") == nil {
		t.Fatal("not added")
	}
}

func TestThemePreviewSaveCancel(t *testing.T) {
	m := testModel(t)
	if currentTheme.ID != "green" {
		t.Fatalf("default theme %q", currentTheme.ID)
	}
	m.switchTab(tabSettings)
	m.cursor[tabSettings] = actTheme
	m = key(m, tea.KeyEnter)
	if m.screen != screenForm || m.form.title != "Theme" {
		t.Fatal("no theme form")
	}
	m = key(m, tea.KeyRight) // previews the next theme at once
	if currentTheme.ID != "purple" {
		t.Fatalf("preview %q", currentTheme.ID)
	}
	m = key(m, tea.KeyEsc) // cancel goes back
	if currentTheme.ID != "green" || m.st.Theme != "" {
		t.Fatalf("after cancel %q / %q", currentTheme.ID, m.st.Theme)
	}
	m = key(m, tea.KeyEnter)
	m = key(m, tea.KeyRight)
	m = key(m, tea.KeyRight)
	m = key(m, tea.KeyEnter) // keep blue
	if currentTheme.ID != "blue" || m.st.Theme != "blue" {
		t.Fatalf("saved %q / %q", currentTheme.ID, m.st.Theme)
	}
	if rows := rowTexts(m); !strings.Contains(rows[actTheme], "now Blue") {
		t.Fatalf("settings row %q", rows[actTheme])
	}
	reloaded, _ := store.Load()
	if reloaded.Theme != "blue" {
		t.Fatal("theme not saved")
	}
	applyTheme("") // leave the default for other tests
}

func TestUpdateScreen(t *testing.T) {
	m := testModel(t)
	m.st.Settings.RepoURL = "https://example.invalid/nope" // no release URL: fails at once, no network
	m = press(m, "u")
	if m.screen != screenOutput || !m.output.running || !strings.Contains(m.View(), "Working, please wait") {
		t.Fatal("update screen not shown while working")
	}
	if k := key(m, tea.KeyEnter); k.screen != screenOutput {
		t.Fatal("left the update screen while it runs")
	}
	out, _ := m.Update(updateDoneMsg{log: "Checking…\n", err: os.ErrPermission})
	m = out.(Model)
	if m.output.running || !m.output.failed || !strings.Contains(m.output.body, "Update failed") {
		t.Fatalf("after failure %+v", m.output)
	}
	// a long error is shown whole, wrapped, also on a narrow screen
	out, _ = m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
	m = out.(Model)
	m.output.body = "Update failed: no release has been published there yet (GitHub builds one after each push to main): try again later, or update from source"
	plain := strings.ReplaceAll(ansi.ReplaceAllString(m.View(), ""), "│", " ") // without the box's sides
	if v := strings.Join(strings.Fields(plain), " "); !strings.Contains(v, "or update from source") {
		t.Fatalf("error cut off:\n%s", ansi.ReplaceAllString(m.View(), ""))
	}
	m = key(m, tea.KeyEnter)
	if m.screen != screenMain {
		t.Fatal("cannot leave after the update ended")
	}

	// update settings: a release needs a GitHub repository
	m.switchTab(tabSettings)
	m.cursor[tabSettings] = actUpdateSettings
	m = key(m, tea.KeyEnter)
	m.form.field("repo").input.SetValue("https://gitlab.com/a/b")
	m = key(m, tea.KeyCtrlS)
	if m.screen != screenForm || !strings.Contains(m.form.err, "github.com") {
		t.Fatalf("non-GitHub release repo accepted: %q", m.form.err)
	}
	m.form.field("method").cycle(1) // build from source: any repository
	m = key(m, tea.KeyCtrlS)
	if m.screen != screenMain || m.st.Settings.UpdateMethod != "source" || m.st.Settings.RepoURL != "https://gitlab.com/a/b" {
		t.Fatalf("settings %+v", m.st.Settings)
	}
}

func TestThemesAreComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, th := range Themes {
		if th.ID == "" || th.Label == "" || th.Accent == "" || th.Fill == "" || th.Select == "" || th.OnFill == "" || seen[th.ID] {
			t.Errorf("theme %+v", th)
		}
		seen[th.ID] = true
	}
	if ThemeByID("nope").ID != Themes[0].ID {
		t.Error("unknown theme does not fall back to the default")
	}
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

func TestFitsSmallTerminals(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {60, 20}, {100, 30}} {
		w, h := size[0], size[1]
		m := testModel(t)
		out, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = out.(Model)
		check := func(what string) {
			t.Helper()
			v := m.View()
			lines := strings.Split(v, "\n")
			if len(lines) > h {
				t.Errorf("%s at %dx%d: %d lines", what, w, h, len(lines))
			}
			for i, l := range lines {
				if lipgloss.Width(l) > w {
					t.Errorf("%s at %dx%d: line %d is %d wide: %q", what, w, h, i, lipgloss.Width(l), ansi.ReplaceAllString(l, ""))
				}
			}
			plain := ansi.ReplaceAllString(v, "")
			if m.screen == screenMain {
				for _, b := range m.buttons() {
					if !strings.Contains(plain, b.label) {
						t.Errorf("%s at %dx%d: button %q missing", what, w, h, b.label)
					}
				}
			}
			if m.screen == screenForm && !strings.Contains(plain, "Save") {
				t.Errorf("%s at %dx%d: no Save", what, w, h)
			}
		}
		check("list")
		m.switchTab(tabSettings)
		check("settings")
		m.switchTab(tabAliases)
		m = press(m, "a")
		for i := 0; i <= len(m.form.fields); i++ {
			m.form.setFocus(i)
			check("form")
		}
	}
}
