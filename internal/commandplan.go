/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"io"
	"strings"
)

// CommandPlan is a pure list of shell-safe mutating commands.
type CommandPlan struct {
	Lines []string
	err   error
}

// Add appends one command. Arguments are shell-quoted individually.
func (p *CommandPlan) Add(args ...string) {
	if p.err != nil {
		return
	}
	if len(args) == 0 {
		return
	}
	rendered := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.ContainsAny(arg, "\x00\r\n") {
			p.err = fmt.Errorf("command argument contains an unsafe newline or NUL byte")
			return
		}
		rendered = append(rendered, ShellQuote(arg))
	}
	p.Lines = append(p.Lines, strings.Join(rendered, " "))
}

// Err reports any quoting/validation error recorded while building the plan.
func (p *CommandPlan) Err() error {
	return p.err
}

// WriteLines writes one command per line with a trailing newline for non-empty plans.
func (p *CommandPlan) WriteLines(w io.Writer) error {
	if p.err != nil {
		return p.err
	}
	for _, line := range p.Lines {
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// ShellQuote returns a POSIX shell-safe single-quoted argument when needed.
func ShellQuote(value string) string {
	if value == "" {
		return "''"
	}
	safe := true
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("_@%+=:./-", r) {
			continue
		}
		safe = false
		break
	}
	if safe {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
