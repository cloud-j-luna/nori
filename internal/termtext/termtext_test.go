// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package termtext

import "testing"

func TestSanitize(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"plain", "luna Running", "luna Running"},
		{"unicode", "café ● ✓ 日本 �", "café ● ✓ 日本 �"},
		{"backslash", `C:\tmp`, `C:\tmp`},
		{"OSC 0 title", "\x1b]0;pwned\x07", `\x1b]0;pwned\x07`},
		{"OSC 52 clipboard", "\x1b]52;c;cm0gLXJm\x1b\\", `\x1b]52;c;cm0gLXJm\x1b\`},
		{"OSC 8 hyperlink", "\x1b]8;;https://evil\x1b\\x\x1b]8;;\x1b\\", `\x1b]8;;https://evil\x1b\x\x1b]8;;\x1b\`},
		{"CSI", "\x1b[2J\x1b[1;1H", `\x1b[2J\x1b[1;1H`},
		{"APC graphics", "\x1b_Gf=100;AAAA\x1b\\", `\x1b_Gf=100;AAAA\x1b\`},
		{"DCS", "\x1bP+q544e\x1b\\", `\x1bP+q544e\x1b\`},
		{"C1 CSI", "a\u009b2Jb", `a\u009b2Jb`},
		{"C1 OSC to ST", "\u009d0;t\u009c", `\u009d0;t\u009c`},
		{"RLO", "txt\u202Eexe.sh", `txt\u202eexe.sh`},
		{"LRI to PDI", "\u2066ab\u2069", `\u2066ab\u2069`},
		{"ALM", "a\u061Cb", `a\u061cb`},
		{"zero width", "lu\u200Bna\u200C\u200D\u200E\u200F", `lu\u200bna\u200c\u200d\u200e\u200f`},
		{"line and paragraph separators", "a\u2028b\u2029c", `a\u2028b\u2029c`},
		{"word joiner and invisible operators", "\u2060\u2061\u2062\u2063\u2064", `\u2060\u2061\u2062\u2063\u2064`},
		{"soft hyphen, mongolian vowel separator, BOM", "\u00AD\u180E\uFEFF", `\u00ad\u180e\ufeff`},
		{"interlinear annotation", "\uFFF9\uFFFA\uFFFB", `\ufff9\ufffa\ufffb`},
		{"tag characters", "a\U000E0001\U000E0041\U000E007F", `a\U000e0001\U000e0041\U000e007f`},
		{"hangul fillers", "\u115F\u1160\u3164\uFFA0", `\u115f\u1160\u3164\uffa0`},
		{"BEL CR LF TAB DEL", "a\x07\r\n\t\x7fb", `a\x07\r\n\t\x7fb`},
		{"invalid UTF-8", "a\xffb", `a\xffb`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Sanitize(tt.in)
			if got != tt.want {
				t.Fatalf("Sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if again := Sanitize(got); again != got {
				t.Fatalf("Sanitize is not idempotent: %q became %q", got, again)
			}
		})
	}
}

func TestSanitizeKeyIsInjective(t *testing.T) {
	inputs := []string{"luna", "luna\u200e", `luna\u200e`, `luna\\u200e`, "a\x1b", `a\x1b`, "a\xff", `a\xff`, "a\u00ff", "a\t", `a\t`}
	seen := map[string]string{}
	for _, in := range inputs {
		out := SanitizeKey(in)
		if prev, ok := seen[out]; ok {
			t.Fatalf("SanitizeKey(%q) = SanitizeKey(%q) = %q", in, prev, out)
		}
		seen[out] = in
		if Sanitize(out) != out {
			t.Fatalf("SanitizeKey(%q) = %q is not terminal safe", in, out)
		}
	}
	if got := SanitizeKey("app.kubernetes.io/name"); got != "app.kubernetes.io/name" {
		t.Fatalf("SanitizeKey changed a plain key to %q", got)
	}
}
