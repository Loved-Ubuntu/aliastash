// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	colAccent = lipgloss.Color("#3DDC84")
	colFill   = lipgloss.Color("#1E8449")
	colSelect = lipgloss.Color("#145A32")
	colWhite  = lipgloss.Color("#FFFFFF")
	colText   = lipgloss.Color("252")
	colDim    = lipgloss.Color("243")
	colPanel  = lipgloss.Color("236")
	colButton = lipgloss.Color("238")
	colRed    = lipgloss.Color("#FF5F87")
	colGreen  = lipgloss.Color("#5FD787")

	rowStyle          = lipgloss.NewStyle().Foreground(colText)
	dimStyle          = lipgloss.NewStyle().Foreground(colDim)
	headerStyle       = lipgloss.NewStyle().Foreground(colDim).Bold(true)
	errStyle          = lipgloss.NewStyle().Foreground(colRed)
	okStyle           = lipgloss.NewStyle().Foreground(colGreen)
	logoStyle         = lipgloss.NewStyle().Bold(true).Foreground(colWhite).Background(colFill).Padding(0, 1).MarginRight(1)
	tabStyle          = lipgloss.NewStyle().Foreground(colText).Background(colPanel).Padding(0, 2).MarginRight(1)
	tabActiveStyle    = tabStyle.Foreground(colWhite).Background(colSelect).Bold(true)
	rowSelectedStyle  = lipgloss.NewStyle().Foreground(colWhite).Background(colSelect).Bold(true)
	folderStyle       = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	searchStyle       = lipgloss.NewStyle().Foreground(colWhite).Background(colFill).Bold(true)
	buttonStyle       = lipgloss.NewStyle().Foreground(colText).Background(colButton).Padding(0, 2)
	buttonActiveStyle = buttonStyle.Foreground(colWhite).Background(colFill).Bold(true)
	boxStyle          = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(1, 2)
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	labelStyle        = lipgloss.NewStyle().Foreground(colText)
	labelFocusStyle   = labelStyle.Foreground(colAccent).Bold(true)
	inputBoxStyle     = lipgloss.NewStyle().Background(colPanel).Padding(0, 1)
	inputFocusStyle   = inputBoxStyle.Background(colButton)
)

// truncate cuts s to w cells, with … when it is cut.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return string(r[:w-1]) + "…"
}

// cols lays out (text, width) pairs as fixed-width columns; width 0 drops a column.
func cols(parts ...any) string {
	var b strings.Builder
	for i := 0; i+1 < len(parts); i += 2 {
		s, _ := parts[i].(string)
		w, _ := parts[i+1].(int)
		if w <= 0 {
			continue
		}
		s = truncate(s, w-1)
		b.WriteString(s + strings.Repeat(" ", max(0, w-lipgloss.Width(s))))
	}
	return b.String()
}

// clean makes text from a file or a shell safe to draw: no control characters.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return '?'
		}
		return r
	}, s)
}
