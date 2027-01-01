/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"fmt"
	"os"
	"strings"
)

// TermMode records whether ANSI colour and emoji decoration are enabled for
// human-readable terminal output.
type TermMode struct {
	Colour bool
	Emoji  bool
}

// TermLevel identifies the status level of a human-readable line.
type TermLevel int

const (
	// TermLevelNone is a plain status line with no colour or emoji.
	TermLevelNone TermLevel = iota
	// TermLevelSuccess is a completed/success status line.
	TermLevelSuccess
	// TermLevelInfo is an informational status line.
	TermLevelInfo
	// TermLevelWarning is a warning status line.
	TermLevelWarning
	// TermLevelError is an error status line.
	TermLevelError
)

// Environment variables controlling decorated terminal output.
const (
	// EnvNoColor disables ANSI colour when set to a non-empty value.
	EnvNoColor = "NO_COLOR"
	// EnvNoEmoji disables emoji prefixes when set to a non-empty value.
	EnvNoEmoji = "KOD_NO_EMOJI"
	// EnvPlain disables both colour and emoji when set to a non-empty value.
	EnvPlain = "KOD_PLAIN"
)

const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
)

// termStdoutIsTerminal is overridable in tests; production uses stdout's
// character-device mode (Linux and macOS only).
var termStdoutIsTerminal = func() bool {
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// DetectTermMode decides whether decorated terminal output is allowed. It
// requires stdout to be a terminal, a usable TERM, not CI mode and not
// KOD_PLAIN. NO_COLOR disables colour only; KOD_NO_EMOJI disables emoji only.
func DetectTermMode() TermMode {
	if !termStdoutIsTerminal() {
		return TermMode{}
	}
	termName := strings.TrimSpace(os.Getenv("TERM"))
	if termName == "" || strings.EqualFold(termName, "dumb") || strings.EqualFold(termName, "unknown") {
		return TermMode{}
	}
	if CIMode() {
		return TermMode{}
	}
	if strings.TrimSpace(os.Getenv(EnvPlain)) != "" {
		return TermMode{}
	}
	mode := TermMode{Colour: true, Emoji: true}
	if strings.TrimSpace(os.Getenv(EnvNoColor)) != "" {
		mode.Colour = false
	}
	if strings.TrimSpace(os.Getenv(EnvNoEmoji)) != "" {
		mode.Emoji = false
	}
	return mode
}

func termLevelEmoji(level TermLevel) string {
	switch level {
	case TermLevelSuccess:
		return "✅"
	case TermLevelInfo:
		return "ℹ️"
	case TermLevelWarning:
		return "⚠️"
	case TermLevelError:
		return "❌"
	default:
		return ""
	}
}

func termLevelColour(level TermLevel) string {
	switch level {
	case TermLevelSuccess:
		return ansiGreen
	case TermLevelInfo:
		return ansiCyan
	case TermLevelWarning:
		return ansiYellow
	case TermLevelError:
		return ansiRed
	default:
		return ""
	}
}

// DecorateTermMessage applies the mode's emoji prefix and ANSI colour to a
// human-readable message. With an empty mode the message is returned unchanged.
func DecorateTermMessage(mode TermMode, level TermLevel, message string) string {
	prefix := ""
	if mode.Emoji {
		if emoji := termLevelEmoji(level); emoji != "" {
			prefix = emoji + " "
		}
	}
	body := prefix + message
	if mode.Colour {
		if colour := termLevelColour(level); colour != "" {
			return colour + body + ansiReset
		}
	}
	return body
}

func printTermLevel(level TermLevel, args ...any) {
	message := strings.TrimSuffix(fmt.Sprintln(args...), "\n")
	fmt.Println(DecorateTermMessage(DetectTermMode(), level, message))
}

// Successln prints a success status line, decorated only in interactive mode.
func Successln(args ...any) { printTermLevel(TermLevelSuccess, args...) }

// Infoln prints an informational status line, decorated only in interactive mode.
func Infoln(args ...any) { printTermLevel(TermLevelInfo, args...) }

// Warnln prints a warning status line, decorated only in interactive mode.
func Warnln(args ...any) { printTermLevel(TermLevelWarning, args...) }

// Errorln prints an error status line, decorated only in interactive mode.
func Errorln(args ...any) { printTermLevel(TermLevelError, args...) }

// DecoratedEmojiPrefix returns lead+emoji+trail when emoji decoration is
// enabled, or an empty string otherwise. Used for child-command output prefixes.
func DecoratedEmojiPrefix(lead, emoji, trail string) string {
	if !DetectTermMode().Emoji {
		return ""
	}
	return lead + emoji + trail
}

// EmojiLineln prints a message preceded by emoji when emoji decoration is
// enabled, and prints the plain message otherwise.
func EmojiLineln(emoji, message string) {
	if DetectTermMode().Emoji {
		fmt.Println(emoji + " " + message)
		return
	}
	fmt.Println(message)
}
