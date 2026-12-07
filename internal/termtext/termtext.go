// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package termtext makes text from a server safe to print to a terminal.
package termtext

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisible holds the format and filler characters that print nothing or
// reorder what the operator reads: bidi controls, zero-width characters,
// invisible operators, interlinear annotation, tag characters, and the
// Hangul fillers.
var invisible = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00AD, Hi: 0x00AD, Stride: 1},
		{Lo: 0x061C, Hi: 0x061C, Stride: 1},
		{Lo: 0x115F, Hi: 0x1160, Stride: 1},
		{Lo: 0x180E, Hi: 0x180E, Stride: 1},
		{Lo: 0x200B, Hi: 0x200F, Stride: 1},
		{Lo: 0x2028, Hi: 0x202E, Stride: 1},
		{Lo: 0x2060, Hi: 0x2064, Stride: 1},
		{Lo: 0x2066, Hi: 0x2069, Stride: 1},
		{Lo: 0x3164, Hi: 0x3164, Stride: 1},
		{Lo: 0xFEFF, Hi: 0xFEFF, Stride: 1},
		{Lo: 0xFFA0, Hi: 0xFFA0, Stride: 1},
		{Lo: 0xFFF9, Hi: 0xFFFB, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0xE0000, Hi: 0xE007F, Stride: 1},
	},
}

// Sanitize replaces every C0, DEL, and C1 control character, every invisible
// or bidi formatting character, and every invalid UTF-8 byte with a visible
// escape such as \x1b, \u202e, or \xff, so text from a server cannot start an
// escape sequence, move the cursor, ring the bell, reorder what the operator
// reads, or hide a character. Nothing is deleted, and since an escape is
// printable ASCII, sanitizing twice changes nothing. It is not injective: a
// literal backslash passes through, so use SanitizeKey where two distinct
// strings must stay distinct.
func Sanitize(s string) string { return escape(s, false) }

// SanitizeKey is Sanitize that also escapes a backslash as \\, so distinct
// inputs never render the same, for map keys that must not merge.
func SanitizeKey(s string) string { return escape(s, true) }

func escape(s string, backslash bool) string {
	clean := func(r rune) bool { return !suspect(r) && (!backslash || r != '\\') }
	if strings.IndexFunc(s, func(r rune) bool { return !clean(r) }) < 0 && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case clean(r):
			b.WriteString(s[i : i+size])
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x80:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xFFFF:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
		i += size
	}
	return b.String()
}

func suspect(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r < 0xa0) || unicode.Is(invisible, r)
}
