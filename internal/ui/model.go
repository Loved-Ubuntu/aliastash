// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

// Package ui is aliastash's terminal interface.
package ui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/Loved-Ubuntu/aliastash/internal/shell"
	"github.com/Loved-Ubuntu/aliastash/internal/store"
	"github.com/Loved-Ubuntu/aliastash/internal/update"
)

type screen int

const (
	screenMain screen = iota
	screenForm
	screenConfirm
	screenOutput
)

type tabID int

const (
	tabAliases tabID = iota
	tabSettings
	tabCount
)

var tabNames = [tabCount]string{"Aliases", "Settings"}

const (
	actUpdate = iota
	actUpdateSettings
	actSetup
	actTheme
	actImportShells
	actExport
	actImport
	actAbout
)

var settingsItems = []struct{ title, desc string }{
	{"Update aliastash", "get the latest version (checksum-verified)"},
	{"Update settings", "release or source build, repository, branch and source directory"},
	{"Shell setup", ""}, // description depends on the state
	{"Theme", ""},       // shows the current one
	{"Import from my shells", "add the aliases bash and zsh have now"},
	{"Export aliases", "save them to a file, to move them to another computer"},
	{"Import a file", "an aliastash export, or a file with alias lines"},
	{"About", "version, files and license"},
}

type confirmDialog struct {
	message string
	yes     bool
	onYes   func(m *Model) tea.Cmd
	onNo    func(m *Model) // optional
}

// Model is the root Bubble Tea model.
type Model struct {
	st      *store.Store
	version string

	width, height int
	screen        screen
	tab           tabID
	cursor        [tabCount]int
	offset        [tabCount]int

	query     string
	searching bool
	search    textinput.Model

	opened map[string]bool // folders opened in the list; all start closed

	form    *form
	confirm *confirmDialog
	output  struct {
		title, body     string
		running, failed bool // running: an update is busy; failed: it failed
	}

	status    string
	statusErr bool
}

type shellsMsg struct{ found []shell.Found }

// New makes the interface for a store.
func New(st *store.Store, version string) Model {
	si := textinput.New()
	si.Prompt = ""
	si.Placeholder = "name, command, folder, note…"
	si.CharLimit = 100
	applyTheme(st.Theme)
	m := Model{st: st, version: version, search: si, opened: map[string]bool{}}
	if !m.hooked() {
		m.setStatus("Not active in your shell yet: Settings → Shell setup", false)
		m.askSetup()
	}
	return m
}

// askSetup offers, when aliastash opens, to add the startup line: without
// it no shell has the aliases. It asks until the answer is no.
func (m *Model) askSetup() {
	if m.st.Settings.NoSetupPrompt {
		return
	}
	var files []string
	for _, p := range shell.Startup() {
		if _, err := os.Stat(p); err == nil {
			files = append(files, homeShort(p))
		}
	}
	if len(files) == 0 {
		return // no startup file to add the line to
	}
	m.confirm = &confirmDialog{
		message: "Your shells do not load aliastash yet, so your aliases do not work there.\n\n" +
			"Add one line to " + strings.Join(files, " and ") + " that loads them?\nNothing else in it is changed; Settings → Shell setup removes it again.",
		yes:   true,
		onYes: func(m *Model) tea.Cmd { m.setup(); return nil },
		onNo: func(m *Model) {
			m.st.Settings.NoSetupPrompt = true
			_ = m.st.Save()
			m.setStatus("Not set up: Settings → Shell setup does it later", false)
		},
	}
	m.screen = screenConfirm
}

// setup adds the startup line, so new shells have the aliases.
func (m *Model) setup() {
	if !m.save() { // the files the line reads must exist
		return
	}
	r, err := shell.Setup()
	switch {
	case err != nil:
		m.setStatus(err.Error(), true)
	case len(r.Added) > 0:
		m.setStatus("Set up: new terminals have your aliases; in an open one, run: . "+homeShort(shell.InitFile()), false)
	default:
		m.setStatus("No ~/.bashrc or ~/.zshrc to add the line to", true)
	}
}

// homeShort writes a path under the home directory with ~.
func homeShort(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+"/") {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// Run starts the interface.
func Run(st *store.Store, version string) error {
	zone.NewGlobal()
	_, err := tea.NewProgram(New(st, version), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return err
}

func (m Model) Init() tea.Cmd { return nil }

func (m *Model) setStatus(s string, isErr bool) { m.status, m.statusErr = clean(s), isErr }

// hooked reports whether a startup file loads aliastash.
func (m Model) hooked() bool {
	for _, p := range shell.Startup() {
		if shell.Hooked(p) {
			return true
		}
	}
	return false
}

// save writes the store and the shell files; open shells pick up the change.
func (m *Model) save() bool {
	if err := m.st.Save(); err != nil {
		m.setStatus("could not save: "+err.Error(), true)
		return false
	}
	if err := shell.Write(m.st.Aliases); err != nil {
		m.setStatus("could not write the shell file: "+err.Error(), true)
		return false
	}
	return true
}

// savedNote is how a saved change reaches the shell.
func (m Model) savedNote() string {
	if m.hooked() {
		return "open shells have it at their next prompt"
	}
	return "not active yet: Settings → Shell setup"
}

// ---------------------------------------------------------------- list

type listRow struct {
	isFolder bool
	folder   string // folder rows: its path; alias rows: the alias's folder
	depth    int
	idx      int // alias rows: index into st.Aliases
	shown    int // folder rows: aliases listed, at any depth
	total    int // folder rows: aliases, at any depth
}

// listRows builds the rows of a tab. With a search, an alias is listed when
// every word matches it (its folder counts), and a matching folder lists all of it.
func (m Model) listRows(t tabID) []listRow {
	if t == tabSettings {
		rows := make([]listRow, len(settingsItems))
		for i := range rows {
			rows[i].idx = i
		}
		return rows
	}
	words := strings.Fields(strings.ToLower(m.query))
	match := func(s string) bool {
		s = strings.ToLower(s)
		for _, w := range words {
			if !strings.Contains(s, w) {
				return false
			}
		}
		return true
	}
	searching := len(words) > 0
	var build func(parent string, hit bool) []listRow
	build = func(parent string, hit bool) []listRow {
		var rows []listRow
		for _, sub := range m.st.Subfolders(parent) {
			subHit := hit || (searching && match(strings.ReplaceAll(sub, store.FolderSep, " ")))
			inside := build(sub, subHit)
			if searching && !subHit && len(inside) == 0 {
				continue
			}
			shown := 0
			for _, r := range inside {
				if !r.isFolder {
					shown++
				}
			}
			total, _ := m.st.FolderContents(sub)
			rows = append(rows, listRow{isFolder: true, folder: sub, depth: store.FolderDepth(sub), shown: shown, total: total})
			if searching || m.opened[sub] {
				rows = append(rows, inside...)
			}
		}
		depth := 0
		if parent != "" {
			depth = store.FolderDepth(parent) + 1
		}
		for i, a := range m.st.Aliases {
			if a.Folder == parent && (!searching || hit || match(a.Name+" "+a.Command+" "+a.Folder+" "+a.Note)) {
				rows = append(rows, listRow{folder: parent, depth: depth, idx: i})
			}
		}
		return rows
	}
	return build("", false)
}

func (m Model) listHeight() int {
	// tabs, search line, header | list | blank, status, buttons, help
	h := m.height - 5 - len(m.buttonLines())
	if m.showHelp() {
		h--
	}
	return max(3, h)
}

func (m Model) showHelp() bool { return m.height >= 14 }

func (m *Model) clampCursor() {
	t := m.tab
	n := len(m.listRows(t))
	m.cursor[t] = max(0, min(m.cursor[t], n-1))
	lh := m.listHeight()
	if m.cursor[t] < m.offset[t] {
		m.offset[t] = m.cursor[t]
	}
	if m.cursor[t] >= m.offset[t]+lh {
		m.offset[t] = m.cursor[t] - lh + 1
	}
	m.offset[t] = max(0, m.offset[t])
}

func (m *Model) move(d int) {
	m.cursor[m.tab] += d
	m.clampCursor()
}

func (m Model) selectedRow() (listRow, bool) {
	rows := m.listRows(m.tab)
	if c := m.cursor[m.tab]; c >= 0 && c < len(rows) {
		return rows[c], true
	}
	return listRow{}, false
}

func (m Model) selectedAlias() *store.Alias {
	if r, ok := m.selectedRow(); ok && !r.isFolder && m.tab == tabAliases {
		a := m.st.Aliases[r.idx]
		return &a
	}
	return nil
}

func (m Model) selectedFolder() (string, bool) {
	if r, ok := m.selectedRow(); ok && r.isFolder {
		return r.folder, true
	}
	return "", false
}

// currentFolder is the folder the cursor is in: the selected folder, or the selected alias's folder.
func (m Model) currentFolder() string {
	if r, ok := m.selectedRow(); ok && m.tab == tabAliases {
		return r.folder
	}
	return ""
}

func (m *Model) openFolder(path string) {
	for ; path != ""; path = store.FolderParent(path) {
		m.opened[path] = true
	}
}

func (m *Model) selectAlias(name string) {
	if a := m.st.Get(name); a != nil {
		m.openFolder(a.Folder)
	}
	for pos, r := range m.listRows(tabAliases) {
		if !r.isFolder && m.st.Aliases[r.idx].Name == name {
			m.cursor[tabAliases] = pos
		}
	}
	m.clampCursor()
}

func (m *Model) selectFolder(path string) {
	m.openFolder(store.FolderParent(path))
	for pos, r := range m.listRows(tabAliases) {
		if r.isFolder && r.folder == path {
			m.cursor[tabAliases] = pos
		}
	}
	m.clampCursor()
}

// ---------------------------------------------------------------- update

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampCursor()
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	case shellsMsg:
		m.onShells(msg.found)
		return m, nil
	case updateDoneMsg:
		m.output.running = false
		body := msg.log
		switch {
		case msg.err != nil:
			m.output.failed = true
			body += "\nUpdate failed: " + msg.err.Error()
		case !msg.res.UpToDate:
			body += "\nUpdated to " + msg.res.Version + ". Restart aliastash to use the new version."
		}
		m.output.body = body
		return m, nil
	}
	switch m.screen {
	case screenForm:
		res, cmd := m.form.update(msg)
		switch res {
		case formContinue:
			if m.form.onChange != nil {
				m.form.onChange(m.form)
			}
		case formCancel:
			f := m.form
			m.form, m.screen = nil, screenMain
			if f.onCancel != nil {
				f.onCancel(&m)
			}
		case formSave:
			if err := m.form.onSave(&m, m.form); err != nil {
				m.form.err = err.Error()
				return m, nil
			}
			m.form, m.screen = nil, screenMain
			m.clampCursor()
		}
		return m, cmd
	case screenConfirm:
		return m.updateConfirm(msg)
	case screenOutput:
		if m.output.running {
			return m, nil // the update finishes first
		}
		if k, ok := msg.(tea.KeyMsg); ok && (k.String() == "enter" || k.String() == "esc" || k.String() == "q") {
			m.screen = screenMain
		}
		if mm, ok := msg.(tea.MouseMsg); ok && isClick(mm) && zone.Get("output-back").InBounds(mm) {
			m.screen = screenMain
		}
		return m, nil
	}
	return m.updateMain(msg)
}

func isClick(msg tea.MouseMsg) bool {
	return msg.Action == tea.MouseActionRelease && msg.Button == tea.MouseButtonLeft
}

func (m Model) updateMain(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		k := msg.String()
		if m.searching {
			switch k {
			case "esc":
				m.stopSearch(true)
				return m, nil
			case "ctrl+r", "enter":
				m.searching = false
				m.search.Blur()
				return m, nil
			case "up", "down", "pgup", "pgdown":
			default:
				var cmd tea.Cmd
				m.search, cmd = m.search.Update(msg)
				m.query = m.search.Value()
				m.cursor[tabAliases], m.offset[tabAliases] = 0, 0
				m.clampCursor()
				return m, cmd
			}
		}
		switch k {
		case "q":
			return m, tea.Quit
		case "esc":
			if m.query != "" {
				m.stopSearch(true)
				return m, nil
			}
			return m, tea.Quit
		case "ctrl+r", "/":
			if m.tab == tabAliases {
				m.searching = true
				m.search.SetValue(m.query)
				m.search.CursorEnd()
				return m, m.search.Focus()
			}
		case "left", "right", "tab", "shift+tab", "h", "l":
			m.switchTab(1 - m.tab)
		case "1", "2":
			m.switchTab(tabID(k[0] - '1'))
		case "up", "k":
			m.move(-1)
		case "down", "j":
			m.move(1)
		case "pgup":
			m.move(-m.listHeight())
		case "pgdown":
			m.move(m.listHeight())
		case "home", "g":
			m.move(-1 << 30)
		case "end", "G":
			m.move(1 << 30)
		case "enter", " ":
			return m.press("open")
		case "a":
			return m.press("add")
		case "e":
			return m.press("edit")
		case "C":
			return m.press("clone")
		case "d", "delete", "x":
			return m.press("delete")
		case "n", "N":
			return m.press("folder")
		case "u":
			return m.startUpdate()
		}
	case tea.MouseMsg:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.move(-1)
			return m, nil
		case tea.MouseButtonWheelDown:
			m.move(1)
			return m, nil
		}
		if !isClick(msg) {
			return m, nil
		}
		for t := tabID(0); t < tabCount; t++ {
			if zone.Get(fmt.Sprintf("tab-%d", t)).InBounds(msg) {
				m.switchTab(t)
				return m, nil
			}
		}
		for _, b := range m.buttons() {
			if zone.Get("btn-" + b.id).InBounds(msg) {
				return m.press(b.id)
			}
		}
		for i := m.offset[m.tab]; i < m.offset[m.tab]+m.listHeight(); i++ {
			if zone.Get(fmt.Sprintf("item-%d", i)).InBounds(msg) {
				if m.cursor[m.tab] == i {
					return m.press("open")
				}
				m.cursor[m.tab] = i
				m.clampCursor()
				return m, nil
			}
		}
	}
	return m, nil
}

func (m *Model) switchTab(t tabID) {
	m.stopSearch(true)
	m.tab = (t + tabCount) % tabCount
	m.clampCursor()
}

func (m *Model) stopSearch(clear bool) {
	m.searching = false
	m.search.Blur()
	if clear {
		m.query = ""
		m.search.SetValue("")
		m.clampCursor()
	}
}

type button struct{ id, label string }

func (m Model) buttons() []button {
	if m.tab == tabSettings {
		return []button{{"open", "⏎ Select"}, {"update", "u Update"}, {"quit", "q Quit"}}
	}
	if _, ok := m.selectedFolder(); ok {
		return []button{{"open", "⏎ Open/close"}, {"add", "a Add here"}, {"folder", "n New folder"}, {"edit", "e Rename"}, {"delete", "d Delete folder"}}
	}
	return []button{{"open", "⏎ Edit"}, {"add", "a Add"}, {"clone", "C Clone"}, {"folder", "n Folder"}, {"delete", "d Delete"}, {"quit", "q Quit"}}
}

func (m Model) press(id string) (tea.Model, tea.Cmd) {
	switch id {
	case "quit":
		return m, tea.Quit
	case "update":
		return m.startUpdate()
	}
	if m.tab == tabSettings {
		if id == "open" {
			if r, ok := m.selectedRow(); ok {
				return m.setting(r.idx)
			}
		}
		return m, nil
	}
	m.stopSearch(false)
	folder, onFolder := m.selectedFolder()
	switch id {
	case "open":
		if onFolder {
			if m.query == "" {
				m.opened[folder] = !m.opened[folder]
				m.clampCursor()
			}
			return m, nil
		}
		if a := m.selectedAlias(); a != nil {
			m.aliasForm(*a, a.Name, "Edit alias: "+a.Name)
		} else if m.query == "" {
			m.aliasForm(store.Alias{}, "", "New alias")
		}
	case "add":
		m.aliasForm(store.Alias{Folder: m.currentFolder()}, "", "New alias")
	case "edit":
		if onFolder {
			m.folderForm(folder, "")
		} else if a := m.selectedAlias(); a != nil {
			m.aliasForm(*a, a.Name, "Edit alias: "+a.Name)
		}
	case "clone":
		if a := m.selectedAlias(); a != nil {
			c := *a
			c.Name = uniqueName(a.Name, func(n string) bool { return m.st.Get(n) != nil })
			m.aliasForm(c, "", "Clone alias: "+a.Name)
		}
	case "folder":
		m.folderForm("", m.currentFolder())
	case "delete":
		m.askDelete()
	}
	return m, nil
}

// uniqueName is name with "-copy", "-copy2", … that taken(n) says is free (a valid alias name).
func uniqueName(name string, taken func(string) bool) string {
	n := name + "-copy"
	for i := 2; taken(n); i++ {
		n = fmt.Sprintf("%s-copy%d", name, i)
	}
	return n
}

// ---------------------------------------------------------------- forms

func showPath(p string) string { return strings.ReplaceAll(p, store.FolderSep, " / ") }

func (m Model) folderChoices(none, skip string) ([]string, []string) {
	labels, values := []string{none}, []string{""}
	for _, f := range m.st.FolderNames() {
		if skip != "" && store.InFolder(f, skip) {
			continue
		}
		labels = append(labels, showPath(f))
		values = append(values, f)
	}
	return labels, values
}

// aliasForm edits a, which was saved as old ("" for a new alias).
func (m *Model) aliasForm(a store.Alias, old, title string) {
	labels, values := m.folderChoices("(none)", "")
	f := newForm(title, []*field{
		textField("name", "Name", a.Name, "what you type, e.g. gs"),
		textField("command", "Command", a.Command, "what it runs, e.g. git status"),
		choiceField("folder", "Folder", "←/→ to choose · make folders with n in the list", labels, values, a.Folder),
		textField("note", "Note", a.Note, "optional: what it is for"),
	}, func(m *Model, f *form) error {
		n := store.Alias{Name: f.get("name"), Command: f.get("command"), Folder: f.get("folder"), Note: f.get("note")}
		if err := shell.CheckName(n.Name); err != nil {
			return err
		}
		if err := shell.CheckCommand(n.Command); err != nil {
			return err
		}
		if err := m.st.Put(old, n); err != nil {
			return err
		}
		if m.save() {
			m.selectAlias(n.Name)
			m.setStatus("Saved "+n.Name+": "+m.savedNote(), false)
		}
		return nil
	})
	f.preview = func(f *form) string {
		name, cmd := f.get("name"), f.get("command")
		if name == "" || cmd == "" {
			return ""
		}
		if err := shell.CheckName(name); err != nil {
			return errStyle.Render(truncate(err.Error(), f.width))
		}
		line := dimStyle.Render(truncate(clean(shell.Line(store.Alias{Name: name, Command: cmd})), f.width))
		if p, err := exec.LookPath(name); err == nil && name != old {
			line += "\n" + errStyle.Render(truncate("Note: this hides the command "+p, f.width))
		}
		return line
	}
	m.form, m.screen = f, screenForm
}

// folderForm makes a folder inside parent, or renames and moves old.
func (m *Model) folderForm(old, parent string) {
	title, name := "New folder", ""
	if old != "" {
		title, name, parent = "Rename folder: "+store.FolderBase(old), store.FolderBase(old), store.FolderParent(old)
	}
	labels, values := m.folderChoices("(top level)", old)
	f := newForm(title, []*field{
		choiceField("parent", "Inside", "the folder it goes in (←/→ to choose)", labels, values, parent),
		textField("name", "Name", name, "e.g. git, docker, servers"),
	}, func(m *Model, f *form) error {
		var path string
		var err error
		if old == "" {
			path, err = m.st.AddFolder(f.get("parent"), f.get("name"))
		} else {
			path, err = m.st.MoveFolder(old, f.get("parent"), f.get("name"))
		}
		if err != nil {
			return err
		}
		if old != "" {
			var moved []string
			for k, open := range m.opened {
				if open && store.InFolder(k, old) {
					moved = append(moved, k)
				}
			}
			for _, k := range moved {
				delete(m.opened, k)
				m.opened[path+strings.TrimPrefix(k, old)] = true
			}
		}
		if m.save() {
			m.selectFolder(path)
			m.setStatus("Folder "+showPath(path)+" saved", false)
		}
		return nil
	})
	f.setFocus(1) // typing a name and pressing Enter saves
	m.form, m.screen = f, screenForm
}

type updateDoneMsg struct {
	log string
	res update.Result
	err error
}

// updateOptions are the update settings, with the defaults filled in.
func (m Model) updateOptions() update.Options {
	s := m.st.Settings
	return update.Options{Method: s.UpdateMethod, RepoURL: s.RepoURL, Branch: s.Branch, SourceDir: expandHome(s.SourceDir)}
}

// startUpdate replaces aliastash with the latest version, showing what it does.
func (m Model) startUpdate() (tea.Model, tea.Cmd) {
	opts := m.updateOptions()
	m.screen = screenOutput
	m.output.title, m.output.running, m.output.failed = "Updating aliastash", true, false
	m.output.body = "Downloading the latest release…"
	if opts.Method == update.MethodSource {
		m.output.body = "Pulling the source and rebuilding…"
	}
	return m, func() tea.Msg {
		var buf bytes.Buffer
		opts.Out = &buf
		res, err := update.Run(opts)
		if err == nil && !res.UpToDate {
			_ = update.RefreshManual(res.Binary) // an installed manual follows the new version
		}
		return updateDoneMsg{log: buf.String(), res: res, err: err}
	}
}

func (m *Model) updateSettingsForm() {
	s := m.st.Settings
	f := newForm("Update settings", []*field{
		choiceField("method", "Update", "←/→ to change",
			[]string{"Download the latest release (recommended)", "Build from source (needs git and Go)"},
			[]string{"", update.MethodSource}, s.UpdateMethod),
		textField("repo", "Repository", s.RepoURL, "default "+update.DefaultRepoURL),
		textField("branch", "Branch", s.Branch, "source builds only · empty = repository default"),
		textField("src", "Source dir", s.SourceDir, "source builds only · default "+update.DefaultSourceDir()),
	}, func(m *Model, f *form) error {
		n := store.Settings{UpdateMethod: f.get("method"), RepoURL: f.get("repo"), Branch: f.get("branch"), SourceDir: f.get("src")}
		if n.UpdateMethod != update.MethodSource {
			repo := n.RepoURL
			if repo == "" {
				repo = update.DefaultRepoURL
			}
			if _, err := update.ReleaseURL(repo); err != nil {
				return err
			}
		}
		m.st.Settings = n
		if err := m.st.Save(); err != nil {
			return err
		}
		m.setStatus("Update settings saved", false)
		return nil
	})
	m.form, m.screen = f, screenForm
}

// themeForm picks the colour scheme; the whole screen previews it while choosing.
func (m *Model) themeForm() {
	var labels, ids []string
	for _, t := range Themes {
		labels = append(labels, t.Label)
		ids = append(ids, t.ID)
	}
	saved := m.st.Theme
	f := newForm("Theme", []*field{
		choiceField("theme", "Colour", "←/→ to preview · enter to keep · esc to cancel", labels, ids, currentTheme.ID),
	}, func(m *Model, f *form) error {
		m.st.Theme = f.get("theme")
		applyTheme(m.st.Theme)
		if err := m.st.Save(); err != nil {
			return err
		}
		m.setStatus("Theme: "+currentTheme.Label, false)
		return nil
	})
	f.onChange = func(f *form) { applyTheme(f.get("theme")) }
	f.onCancel = func(m *Model) { applyTheme(saved) }
	m.form, m.screen = f, screenForm
}

// pathForm asks for a file, for export and import.
func (m *Model) pathForm(title, path string, fields []*field, onSave func(m *Model, f *form) error) {
	all := append([]*field{textField("path", "File", path, "a path; ~ is your home directory")}, fields...)
	m.form, m.screen = newForm(title, all, onSave), screenForm
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + strings.TrimPrefix(p, "~")
		}
	}
	return p
}

// ---------------------------------------------------------------- settings

func (m Model) setting(i int) (tea.Model, tea.Cmd) {
	switch i {
	case actSetup:
		if m.hooked() {
			m.confirm = &confirmDialog{message: "Remove the aliastash line from your startup files?\nYour aliases stay saved; new shells no longer have them.",
				onYes: func(m *Model) tea.Cmd {
					changed, err := shell.Unsetup()
					if err != nil {
						m.setStatus(err.Error(), true)
					} else {
						m.setStatus("Removed from "+strings.Join(changed, ", "), false)
					}
					return nil
				}}
			m.screen = screenConfirm
			return m, nil
		}
		m.setup()
	case actUpdate:
		return m.startUpdate()
	case actUpdateSettings:
		m.updateSettingsForm()
	case actTheme:
		m.themeForm()
	case actImportShells:
		m.setStatus("Asking bash and zsh for their aliases…", false)
		return m, func() tea.Msg { return shellsMsg{found: shell.FromShells()} }
	case actExport:
		m.pathForm("Export aliases", "~/aliastash-export.json", nil, func(m *Model, f *form) error {
			p := expandHome(f.get("path"))
			if _, err := os.Stat(p); err == nil {
				return fmt.Errorf("%s exists: pick another name", f.get("path"))
			}
			data, err := m.st.Export()
			if err != nil {
				return err
			}
			if err := os.WriteFile(p, data, 0o600); err != nil {
				return err
			}
			m.setStatus(fmt.Sprintf("Exported %d aliases to %s", len(m.st.Aliases), f.get("path")), false)
			return nil
		})
	case actImport:
		mode := choiceField("mode", "Mode", "add: keep what you have and add the rest · replace: only the file's aliases",
			[]string{"Add what is missing", "Replace everything"}, []string{"", "replace"}, "")
		m.pathForm("Import aliases", "~/aliastash-export.json", []*field{mode}, func(m *Model, f *form) error {
			aliases, folders, err := ReadImport(expandHome(f.get("path")))
			if err != nil {
				return err
			}
			r := m.st.Merge(aliases, folders, f.get("mode") == "replace")
			if m.save() {
				m.setStatus(mergeSummary(r), false)
			}
			return nil
		})
	case actAbout:
		hooked := "not set up"
		var in []string
		for _, p := range shell.Startup() {
			if shell.Hooked(p) {
				in = append(in, p)
			}
		}
		if len(in) > 0 {
			hooked = strings.Join(in, ", ")
		}
		m.output.title = "About aliastash"
		m.output.body = fmt.Sprintf("Version:     %s\nAliases:     %s\nShell file:  %s\nLoaded from: %s\n\n"+
			"Free software under the GNU GPL v3 or later: you may use, copy, change\n"+
			"and share it, but changed versions must stay open source under the same\n"+
			"license. It comes with ABSOLUTELY NO WARRANTY.", m.version, m.st.FilePath(), shell.AliasesFile(), hooked)
		m.screen = screenOutput
	}
	return m, nil
}

// ReadImport reads an aliastash export, or a file with alias lines (such as a
// .bash_aliases).
func ReadImport(path string) ([]store.Alias, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if aliases, folders, err := store.ParseExport(data); err == nil {
		return aliases, folders, nil
	}
	aliases, _ := shell.ParseLines(string(data))
	if len(aliases) == 0 {
		return nil, nil, fmt.Errorf("%s is not an aliastash export and has no alias lines", path)
	}
	return aliases, nil, nil
}

func mergeSummary(r store.Merged) string {
	s := fmt.Sprintf("Imported %d alias(es)", len(r.Added))
	if len(r.Same) > 0 {
		s += fmt.Sprintf(", %d already here", len(r.Same))
	}
	if len(r.Differs) > 0 {
		s += fmt.Sprintf(", %d kept as they were (another command here): %s", len(r.Differs), strings.Join(r.Differs, ", "))
	}
	return s
}

// onShells asks whether to add the aliases the shells have.
func (m *Model) onShells(found []shell.Found) {
	in := shell.Combine(found)
	probe := &store.Store{Aliases: append([]store.Alias(nil), m.st.Aliases...)}
	r := probe.Merge(in, nil, false)
	var missing []string
	for _, f := range found {
		if f.Err != nil {
			missing = append(missing, f.Shell)
		}
	}
	note := ""
	if len(missing) > 0 {
		note = " (" + strings.Join(missing, ", ") + " not installed)"
	}
	if len(r.Added) == 0 {
		m.setStatus("No new aliases in your shells"+note, false)
		return
	}
	names := r.Added
	if len(names) > 12 {
		names = append(names[:12:12], fmt.Sprintf("and %d more", len(r.Added)-12))
	}
	msg := fmt.Sprintf("Add %d alias(es) from your shells?%s\n\n%s", len(r.Added), note, strings.Join(names, ", "))
	if len(r.Differs) > 0 {
		msg += fmt.Sprintf("\n\nKept as they are here (another command in the shell): %s", strings.Join(r.Differs, ", "))
	}
	msg += "\n\nYour startup files are not changed: you can remove the old lines yourself."
	m.confirm = &confirmDialog{message: msg, yes: true, onYes: func(m *Model) tea.Cmd {
		r := m.st.Merge(in, nil, false)
		if m.save() {
			m.setStatus(mergeSummary(r), false)
		}
		return nil
	}}
	m.screen = screenConfirm
}

// ---------------------------------------------------------------- confirm

func (m *Model) askDelete() {
	if path, ok := m.selectedFolder(); ok {
		aliases, subs := m.st.FolderContents(path)
		msg := fmt.Sprintf("Delete folder %q?", store.FolderBase(path))
		if subs > 0 {
			msg += fmt.Sprintf("\nThe %d folder(s) inside it are deleted too.", subs)
		}
		if aliases > 0 {
			where := "outside any folder"
			if p := store.FolderParent(path); p != "" {
				where = "in " + showPath(p)
			}
			msg += fmt.Sprintf("\nIts %d alias(es) are kept, %s.", aliases, where)
		}
		m.confirm = &confirmDialog{message: msg, onYes: func(m *Model) tea.Cmd {
			m.st.DeleteFolder(path)
			if m.save() {
				m.setStatus("Deleted folder "+showPath(path), false)
			}
			return nil
		}}
		m.screen = screenConfirm
		return
	}
	a := m.selectedAlias()
	if a == nil {
		return
	}
	name := a.Name
	m.confirm = &confirmDialog{message: fmt.Sprintf("Delete alias %q?\n%s", name, shell.Line(*a)), onYes: func(m *Model) tea.Cmd {
		m.st.Delete(name)
		if m.save() {
			m.setStatus("Deleted "+name+": "+m.savedNote(), false)
		}
		return nil
	}}
	m.screen = screenConfirm
}

func (m Model) updateConfirm(msg tea.Msg) (tea.Model, tea.Cmd) {
	decide := func(yes bool) (tea.Model, tea.Cmd) {
		c := m.confirm
		m.confirm, m.screen = nil, screenMain
		var cmd tea.Cmd
		if yes {
			cmd = c.onYes(&m)
		} else if c.onNo != nil {
			c.onNo(&m)
		}
		m.clampCursor()
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "y":
			return decide(true)
		case "n", "esc", "q":
			return decide(false)
		case "left", "right", "tab", "shift+tab", "h", "l":
			m.confirm.yes = !m.confirm.yes
		case "enter":
			return decide(m.confirm.yes)
		}
	case tea.MouseMsg:
		if isClick(msg) {
			if zone.Get("confirm-yes").InBounds(msg) {
				return decide(true)
			}
			if zone.Get("confirm-no").InBounds(msg) {
				return decide(false)
			}
		}
	}
	return m, nil
}

// ---------------------------------------------------------------- view

func (m Model) View() string {
	if m.width == 0 {
		return ""
	}
	var v string
	switch m.screen {
	case screenForm:
		v = m.center(m.form.view(m.width, m.height))
	case screenConfirm:
		v = m.center(m.confirmView())
	case screenOutput:
		v = m.center(m.outputView())
	default:
		v = m.mainView()
	}
	return zone.Scan(v)
}

func (m Model) center(s string) string {
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, s)
}

func (m Model) box() lipgloss.Style {
	if m.width < 70 || m.height < 24 {
		return boxStyle.Padding(0, 1)
	}
	return boxStyle
}

func (m Model) boxText(want int) int {
	w, _ := m.box().GetFrameSize()
	return max(10, min(want, m.width-w-2))
}

func (m Model) confirmView() string {
	yes, no := buttonStyle, buttonActiveStyle
	if m.confirm.yes {
		yes, no = buttonActiveStyle, buttonStyle
	}
	text := lipgloss.NewStyle().Width(m.boxText(70)).Render(clean2(m.confirm.message))
	return m.box().Render(titleStyle.Render("Confirm") + "\n\n" + text + "\n\n" +
		zone.Mark("confirm-yes", yes.Render("y Yes")) + " " + zone.Mark("confirm-no", no.Render("n No")))
}

// clean2 is clean for text with line breaks.
func clean2(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = clean(l)
	}
	return strings.Join(lines, "\n")
}

func (m Model) outputView() string {
	w := m.boxText(m.width)
	_, frame := m.box().GetFrameSize()
	maxLines := max(3, m.height-frame-4) // title, blank | body | blank, footer
	// long lines wrap rather than being cut: an error must be readable in full
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(clean2(m.output.body), "\n"), "\n") {
		lines = append(lines, strings.Split(lipgloss.NewStyle().Width(w).Render(l), "\n")...)
	}
	if len(lines) > maxLines { // the end of a long log is what matters
		lines = append([]string{dimStyle.Render("…")}, lines[len(lines)-maxLines+1:]...)
	}
	for i, l := range lines {
		lines[i] = strings.TrimRight(truncate(l, w), " ")
	}
	title := titleStyle.Render(m.output.title)
	if m.output.failed {
		title = errStyle.Bold(true).Render(m.output.title + " — failed")
	}
	footer := zone.Mark("output-back", buttonActiveStyle.Render("⏎ Back"))
	if m.output.running {
		footer = dimStyle.Render("Working, please wait…")
	}
	return m.box().Render(title + "\n\n" + strings.Join(lines, "\n") + "\n\n" + footer)
}

func (m Model) tabBar() string {
	render := func(logo bool, pad int) string {
		var parts []string
		if logo {
			parts = append(parts, logoStyle.Render("aliastash"))
		}
		for t := tabID(0); t < tabCount; t++ {
			st := tabStyle
			if t == m.tab {
				st = tabActiveStyle
			}
			label := fmt.Sprintf("%d %s", t+1, tabNames[t])
			if t == tabAliases {
				label += fmt.Sprintf(" (%d)", len(m.st.Aliases))
			}
			parts = append(parts, zone.Mark(fmt.Sprintf("tab-%d", t), st.Padding(0, pad).Render(label)))
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
	}
	for _, v := range []struct {
		logo bool
		pad  int
	}{{true, 2}, {true, 1}, {false, 1}} {
		if bar := render(v.logo, v.pad); lipgloss.Width(bar) <= m.width {
			return bar
		}
	}
	return render(false, 0)
}

// buttonLines lays the buttons out in as many lines as the width needs.
func (m Model) buttonLines() []string {
	lay := func(st lipgloss.Style) []string {
		var lines []string
		line, w := "", 0
		for _, bt := range m.buttons() {
			b := zone.Mark("btn-"+bt.id, st.Render(bt.label))
			bw := lipgloss.Width(b)
			if w > 0 && w+1+bw > m.width {
				lines, line, w = append(lines, line), "", 0
			}
			if w > 0 {
				line, w = line+" ", w+1
			}
			line, w = line+b, w+bw
		}
		return append(lines, line)
	}
	lines := lay(buttonStyle)
	if tight := lay(buttonStyle.Padding(0, 1)); len(lines) > 1 && len(tight) < len(lines) {
		return tight
	}
	return lines
}

// aliasColumns sizes the list: the command takes what is left; NOTE goes first.
func (m Model) aliasColumns() (name, command, note int) {
	w := m.width - 2
	name, note = 18, 24
	if w-name-note < 30 {
		note = 0
	}
	if w-name < 24 {
		name = 12
	}
	return name, max(10, w-name-note), note
}

type rowText struct {
	text   string
	folder bool
}

func (m Model) rows() ([]rowText, string, string) {
	var out []rowText
	list := m.listRows(m.tab)
	if m.tab == tabSettings {
		for _, r := range list {
			si := settingsItems[r.idx]
			desc := si.desc
			switch r.idx {
			case actSetup:
				desc = "not active yet: enter adds one line to ~/.bashrc and ~/.zshrc"
				if m.hooked() {
					desc = "active: your shells load aliastash · enter removes the line"
				}
			case actTheme:
				desc = "colour scheme · now " + currentTheme.Label
			}
			out = append(out, rowText{text: cols(si.title, 24, desc, max(10, m.width-26))})
		}
		return out, "", ""
	}
	nw, cw, ow := m.aliasColumns()
	for _, r := range list {
		if r.isFolder {
			arrow := "▾"
			if !m.opened[r.folder] && m.query == "" {
				arrow = "▸"
			}
			_, subs := m.st.FolderContents(r.folder)
			count := fmt.Sprintf("%d alias", r.total)
			if r.total != 1 {
				count += "es"
			}
			switch {
			case r.total == 0 && subs == 0:
				count = "empty"
			case r.shown != r.total && m.query != "":
				count = fmt.Sprintf("%d of %d", r.shown, r.total)
			}
			if subs > 0 {
				count = fmt.Sprintf("%d folder(s), %s", subs, count)
			}
			out = append(out, rowText{text: strings.Repeat("  ", r.depth) + arrow + " " + store.FolderBase(r.folder) + "  ·  " + count, folder: true})
			continue
		}
		a := m.st.Aliases[r.idx]
		name := a.Name
		if r.depth > 0 {
			name = strings.Repeat(" ", 2*r.depth+1) + name
		}
		out = append(out, rowText{text: cols(name, nw, a.Command, cw, a.Note, ow)})
	}
	return out, "  " + cols("NAME", nw, "COMMAND", cw, "NOTE", ow),
		"No aliases yet. Press a (or click Add) to make one, or import yours in Settings."
}

func (m Model) mainView() string {
	var b strings.Builder
	b.WriteString(m.tabBar() + "\n")
	switch {
	case m.searching:
		b.WriteString(searchStyle.Render(" search ") + " " + m.search.View() + "\n")
	case m.query != "":
		b.WriteString(dimStyle.Render(truncate(fmt.Sprintf(" filter: %q  (ctrl+r to edit, esc to clear)", m.query), m.width)) + "\n")
	default:
		b.WriteString("\n")
	}
	rows, header, empty := m.rows()
	b.WriteString(headerStyle.Render(truncate(header, m.width)) + "\n")
	lh := m.listHeight()
	lines := 0
	if len(rows) == 0 {
		if m.query != "" {
			empty = "Nothing matches the filter."
		}
		b.WriteString(dimStyle.Render(truncate("  "+empty, m.width)) + "\n")
		lines++
	}
	for i := m.offset[m.tab]; i < len(rows) && i < m.offset[m.tab]+lh; i++ {
		st, prefix := rowStyle, "  "
		if rows[i].folder {
			st = folderStyle
		}
		if i == m.cursor[m.tab] {
			st, prefix = rowSelectedStyle, "› "
		}
		line := st.Width(m.width).Render(truncate(prefix+clean(rows[i].text), m.width))
		b.WriteString(zone.Mark(fmt.Sprintf("item-%d", i), line) + "\n")
		lines++
	}
	for ; lines < lh; lines++ {
		b.WriteString("\n")
	}
	b.WriteString("\n")
	if m.statusErr {
		b.WriteString(errStyle.Render(truncate(m.status, m.width)))
	} else {
		b.WriteString(okStyle.Render(truncate(m.status, m.width)))
	}
	b.WriteString("\n" + strings.Join(m.buttonLines(), "\n"))
	if m.showHelp() {
		help := "←/→ tabs · ↑/↓ select · ctrl+r search · click twice to open · q quit"
		b.WriteString("\n" + dimStyle.Render(truncate(help, m.width)))
	}
	return b.String()
}
