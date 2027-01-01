/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"strings"
	"testing"
)

func withTermTTY(t *testing.T, isTTY bool) {
	t.Helper()
	original := termStdoutIsTerminal
	termStdoutIsTerminal = func() bool { return isTTY }
	t.Cleanup(func() { termStdoutIsTerminal = original })
}

func clearTermEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TERM", "xterm-256color")
	t.Setenv(EnvNoColor, "")
	t.Setenv(EnvNoEmoji, "")
	t.Setenv(EnvPlain, "")
}

func TestDetectTermModeRequiresTTY(t *testing.T) {
	clearTermEnv(t)
	withTermTTY(t, false)
	originalCI := CIMode()
	SetCIMode(false)
	t.Cleanup(func() { SetCIMode(originalCI) })

	if mode := DetectTermMode(); mode.Colour || mode.Emoji {
		t.Fatalf("non-TTY must disable decoration, got %#v", mode)
	}
}

func TestDetectTermModeInteractiveAndDisablePaths(t *testing.T) {
	originalCI := CIMode()
	SetCIMode(false)
	t.Cleanup(func() { SetCIMode(originalCI) })
	withTermTTY(t, true)

	cases := []struct {
		name       string
		term       string
		noColor    string
		noEmoji    string
		plain      string
		ci         bool
		wantColour bool
		wantEmoji  bool
	}{
		{name: "interactive", term: "xterm-256color", wantColour: true, wantEmoji: true},
		{name: "dumb term", term: "dumb", wantColour: false, wantEmoji: false},
		{name: "empty term", term: "", wantColour: false, wantEmoji: false},
		{name: "no color only", term: "xterm", noColor: "1", wantColour: false, wantEmoji: true},
		{name: "no emoji only", term: "xterm", noEmoji: "1", wantColour: true, wantEmoji: false},
		{name: "plain disables both", term: "xterm", plain: "1", wantColour: false, wantEmoji: false},
		{name: "ci disables both", term: "xterm", ci: true, wantColour: false, wantEmoji: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TERM", tc.term)
			t.Setenv(EnvNoColor, tc.noColor)
			t.Setenv(EnvNoEmoji, tc.noEmoji)
			t.Setenv(EnvPlain, tc.plain)
			SetCIMode(tc.ci)
			mode := DetectTermMode()
			if mode.Colour != tc.wantColour || mode.Emoji != tc.wantEmoji {
				t.Fatalf("DetectTermMode() = %#v, want colour=%v emoji=%v", mode, tc.wantColour, tc.wantEmoji)
			}
		})
	}
}

func TestDecorateTermMessage(t *testing.T) {
	message := "Package written to /tmp/demo.kodpkg"

	if got := DecorateTermMessage(TermMode{}, TermLevelSuccess, message); got != message {
		t.Fatalf("empty mode should return plain message, got %q", got)
	}

	emojiOnly := DecorateTermMessage(TermMode{Emoji: true}, TermLevelWarning, "WARNING: something")
	if !strings.HasPrefix(emojiOnly, "⚠️ ") || strings.Contains(emojiOnly, "\x1b[") {
		t.Fatalf("emoji-only decoration unexpected: %q", emojiOnly)
	}
	if got := DecorateTermMessage(TermMode{Emoji: true}, TermLevelWarning, "WARNING: something"); got != "⚠️ WARNING: something" {
		t.Fatalf("unexpected emoji message: %q", got)
	}

	colourOnly := DecorateTermMessage(TermMode{Colour: true}, TermLevelError, "Error: boom")
	if !strings.HasPrefix(colourOnly, ansiRed) || !strings.HasSuffix(colourOnly, ansiReset) {
		t.Fatalf("colour decoration unexpected: %q", colourOnly)
	}
	stripped := strings.TrimSuffix(strings.TrimPrefix(colourOnly, ansiRed), ansiReset)
	if stripped != "Error: boom" {
		t.Fatalf("stripped colour message = %q", stripped)
	}

	both := DecorateTermMessage(TermMode{Colour: true, Emoji: true}, TermLevelSuccess, "Done.")
	if !strings.HasPrefix(both, ansiGreen) || !strings.HasSuffix(both, ansiReset) || !strings.Contains(both, "✅ Done.") {
		t.Fatalf("combined decoration unexpected: %q", both)
	}

	if got := DecorateTermMessage(TermMode{Colour: true, Emoji: true}, TermLevelNone, "plain"); got != "plain" {
		t.Fatalf("TermLevelNone should not decorate: %q", got)
	}
}

func TestDecoratedEmojiPrefix(t *testing.T) {
	originalCI := CIMode()
	SetCIMode(false)
	t.Cleanup(func() { SetCIMode(originalCI) })
	clearTermEnv(t)

	withTermTTY(t, true)
	if got := DecoratedEmojiPrefix("  ", "🌐", " "); got != "  🌐 " {
		t.Fatalf("interactive prefix = %q", got)
	}
	t.Setenv(EnvNoEmoji, "1")
	if got := DecoratedEmojiPrefix("  ", "🌐", " "); got != "" {
		t.Fatalf("KOD_NO_EMOJI prefix = %q", got)
	}
}
