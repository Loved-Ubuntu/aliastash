// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
)

const inputWidth = 50

type field struct {
	key, label, hint string
	choice           bool
	input            textinput.Model
	options, values  []string // choice fields: labels shown, values stored
	at               int      // choice fields: the chosen option
	hintFn           func(f *form) string
}

func textField(key, label, value, hint string) *field {
	ti := textinput.New()
	ti.Prompt = ""
	ti.CharLimit = 4096
	ti.Width = inputWidth
	ti.SetValue(value)
	return &field{key: key, label: label, hint: hint, input: ti}
}

func choiceField(key, label, hint string, options, values []string, current string) *field {
	f := &field{key: key, label: label, hint: hint, choice: true, options: options, values: values}
	for i, v := range values {
		if v == current {
			f.at = i
		}
	}
	return f
}

func (fl *field) value() string {
	if fl.choice {
		if len(fl.values) == 0 {
			return ""
		}
		return fl.values[fl.at]
	}
	return strings.TrimSpace(fl.input.Value())
}

func (fl *field) cycle(d int) {
	if n := len(fl.options); n > 0 {
		fl.at = (fl.at + d + n) % n
	}
}

func (fl *field) hintIn(f *form) string {
	if fl.hintFn != nil {
		return fl.hintFn(f)
	}
	return fl.hint
}

// form is a modal editor made of fields plus Save/Cancel buttons.
type form struct {
	title   string
	intro   string
	fields  []*field
	focus   int // index into fields; len(fields) = Save, len(fields)+1 = Cancel
	err     string
	onSave  func(m *Model, f *form) error // gets the live model: Bubble Tea passes models by value
	preview func(f *form) string          // drawn under the fields, redrawn on every edit
	// onChange runs after every edit (the theme form previews with it);
	// onCancel runs when the form is cancelled.
	onChange func(f *form)
	onCancel func(m *Model)
	width    int // room for text inside the form, set while drawing
}

func newForm(title string, fields []*field, onSave func(m *Model, f *form) error) *form {
	f := &form{title: title, fields: fields, onSave: onSave}
	f.setFocus(0)
	return f
}

func (f *form) get(key string) string {
	if fl := f.field(key); fl != nil {
		return fl.value()
	}
	return ""
}

func (f *form) field(key string) *field {
	for _, fl := range f.fields {
		if fl.key == key {
			return fl
		}
	}
	return nil
}

func (f *form) saveIdx() int   { return len(f.fields) }
func (f *form) cancelIdx() int { return len(f.fields) + 1 }

func (f *form) setFocus(i int) {
	n := len(f.fields) + 2
	f.focus = (i + n) % n
	for idx, fl := range f.fields {
		if idx == f.focus && !fl.choice {
			fl.input.Focus()
		} else {
			fl.input.Blur()
		}
	}
}

func (f *form) focused() *field {
	if f.focus < len(f.fields) {
		return f.fields[f.focus]
	}
	return nil
}

type formResult int

const (
	formContinue formResult = iota
	formSave
	formCancel
)

func (f *form) update(msg tea.Msg) (formResult, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		fl := f.focused()
		switch msg.String() {
		case "esc":
			return formCancel, nil
		case "ctrl+s":
			return formSave, nil
		case "up", "shift+tab":
			f.setFocus(f.focus - 1)
			return formContinue, nil
		case "down", "tab":
			f.setFocus(f.focus + 1)
			return formContinue, nil
		case "enter":
			switch {
			case f.focus == f.cancelIdx():
				return formCancel, nil
			case f.focus >= len(f.fields)-1: // the last field or Save
				return formSave, nil
			}
			f.setFocus(f.focus + 1)
			return formContinue, nil
		case "left", "right", " ":
			d := 1
			if msg.String() == "left" {
				d = -1
			}
			if fl == nil && msg.String() != " " { // on the buttons
				if f.focus == f.saveIdx() {
					f.setFocus(f.cancelIdx())
				} else {
					f.setFocus(f.saveIdx())
				}
				return formContinue, nil
			}
			if fl != nil && fl.choice {
				fl.cycle(d)
				return formContinue, nil
			}
		}
		if fl != nil && !fl.choice {
			var cmd tea.Cmd
			fl.input, cmd = fl.input.Update(msg)
			return formContinue, cmd
		}
	case tea.MouseMsg:
		if msg.Action != tea.MouseActionRelease || msg.Button != tea.MouseButtonLeft {
			return formContinue, nil
		}
		if zone.Get("form-save").InBounds(msg) {
			return formSave, nil
		}
		if zone.Get("form-cancel").InBounds(msg) {
			return formCancel, nil
		}
		for i, fl := range f.fields {
			if zone.Get(fmt.Sprintf("field-%d", i)).InBounds(msg) {
				if fl.choice && f.focus == i {
					fl.cycle(1)
				}
				f.setFocus(i)
				return formContinue, textinput.Blink
			}
		}
	}
	return formContinue, nil
}

// formLayout says how much of a form to draw; view picks the fullest one that fits.
type formLayout struct {
	box     lipgloss.Style
	gaps    bool // blank lines between fields
	help    bool // the key help line
	intro   bool
	preview bool
	tight   bool // the hint on one line, no blank line under the title
	rows    int  // fields to show (0: all)
}

// view draws the form within width × height: inputs get narrower on a narrow
// terminal; on a short one it drops spacing, help, intro and preview, and
// then shows only the fields around the focused one.
func (f *form) view(width, height int) string {
	small := boxStyle.Padding(0, 1)
	tries := []formLayout{
		{boxStyle, true, true, true, true, false, 0},
		{small, true, true, true, true, false, 0},
		{small, false, true, true, true, false, 0},
		{small, false, false, true, true, false, 0},
		{small, false, false, false, true, false, 0},
		{small, false, false, false, false, false, 0},
		{small, false, false, false, false, true, 0},
	}
	var out string
	for _, l := range tries {
		if out = f.render(width, l); lipgloss.Height(out) <= height {
			return out
		}
	}
	l := tries[len(tries)-1]
	for l.rows = len(f.fields) - 1; l.rows > 1; l.rows-- {
		if out = f.render(width, l); lipgloss.Height(out) <= height {
			break
		}
	}
	return f.render(width, l)
}

func (f *form) render(width int, l formLayout) string {
	frameW, _ := l.box.GetFrameSize()
	avail := max(30, width-frameW-2)
	labelW := 12
	f.width = avail

	var b strings.Builder
	b.WriteString(titleStyle.Render(truncate(f.title, avail)) + "\n")
	if !l.tight {
		b.WriteString("\n")
	}
	if l.intro && f.intro != "" {
		b.WriteString(lipgloss.NewStyle().Width(min(labelW+inputWidth+4, avail)).Render(f.intro) + "\n\n")
	}
	idx := make([]int, len(f.fields))
	for i := range idx {
		idx[i] = i
	}
	above, below := 0, 0
	if l.rows > 0 && l.rows < len(idx) {
		at := min(f.focus, len(idx)-1)
		start := max(0, min(at-l.rows/2, len(idx)-l.rows))
		above, below = start, len(idx)-start-l.rows
		idx = idx[start : start+l.rows]
	}
	gap := "\n"
	if l.gaps {
		gap = "\n\n"
	}
	if above > 0 {
		b.WriteString(dimStyle.Render(fmt.Sprintf("↑ %d more", above)) + "\n")
	}
	for _, i := range idx {
		fl := f.fields[i]
		lst, box := labelStyle.Width(labelW), inputBoxStyle
		if i == f.focus {
			lst, box = labelFocusStyle.Width(labelW), inputFocusStyle
		}
		inW := max(8, min(inputWidth, avail-labelW-2))
		var val string
		if fl.choice {
			text := "(none)"
			if len(fl.options) > 0 {
				text = fl.options[fl.at]
			}
			val = box.Width(inW + 2).Render(truncate("‹ "+text+" ›", inW))
		} else {
			fl.input.Width = inW
			val = box.Width(inW + 2).Render(fl.input.View())
		}
		row := lipgloss.JoinHorizontal(lipgloss.Top, lst.Render(truncate(fl.label, labelW-1)), val)
		b.WriteString(zone.Mark(fmt.Sprintf("field-%d", i), row) + gap)
	}
	if below > 0 {
		b.WriteString(dimStyle.Render(fmt.Sprintf("↓ %d more", below)) + "\n")
		if l.gaps {
			b.WriteString("\n")
		}
	}
	if fl := f.focused(); fl != nil {
		if hint := fl.hintIn(f); hint != "" && l.tight {
			b.WriteString(dimStyle.Render(truncate(hint, avail)) + gap)
		} else if hint != "" {
			b.WriteString(lipgloss.NewStyle().MarginLeft(labelW).Render(dimStyle.Width(avail-labelW).Render(hint)) + gap)
		}
	}
	if l.preview && f.preview != nil {
		if p := f.preview(f); p != "" {
			b.WriteString(p + gap)
		}
	}
	save, cancel := buttonStyle, buttonStyle
	if f.focus == f.saveIdx() {
		save = buttonActiveStyle
	}
	if f.focus == f.cancelIdx() {
		cancel = buttonActiveStyle
	}
	b.WriteString(zone.Mark("form-save", save.Render("Save")) + " " + zone.Mark("form-cancel", cancel.Render("Cancel")))
	if f.err != "" {
		b.WriteString("\n" + errStyle.Width(avail).Render(f.err))
	}
	if l.help {
		b.WriteString("\n\n" + dimStyle.Width(avail).Render("↑/↓ move · ←/→ change option · ctrl+s save · esc cancel"))
	}
	return l.box.Render(b.String())
}
