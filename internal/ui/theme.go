// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/cloud-j-luna/nori/internal/kinds"
)

// theme holds every color the UI draws with, resolved for the terminal's
// background.
type theme struct {
	dark     bool
	health   map[kinds.Health]color.Color
	text     color.Color
	muted    color.Color
	border   color.Color
	accent   color.Color
	selected color.Color
}

func newTheme(dark bool) theme {
	ld := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(dark)) }
	return theme{
		dark: dark,
		health: map[kinds.Health]color.Color{
			kinds.Failed:      c("#C4161C", "#FF5F5F"),
			kinds.Warning:     c("#9A6700", "#FFD75F"),
			kinds.Progressing: c("#00739E", "#5FD7FF"),
			kinds.OK:          c("#1A7F37", "#5FD75F"),
			kinds.Idle:        c("#6E7781", "#9E9E9E"),
			kinds.Unknown:     c("#A626A4", "#FF87FF"),
		},
		text:     c("#1F2328", "#E4E4E4"),
		muted:    c("#6E7781", "#8A8A8A"),
		border:   c("#AFB8C1", "#585858"),
		accent:   c("#0969DA", "#5FAFFF"),
		selected: c("#DDE3EA", "#303A46"),
	}
}

func (t theme) fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// tone is the color of a summary segment's value.
func (t theme) tone(tone kinds.Tone) color.Color {
	if tone == kinds.ToneMuted {
		return t.muted
	}
	return t.text
}
