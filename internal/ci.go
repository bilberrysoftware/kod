/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
)

var ciMode atomic.Bool

// SetCIMode records whether Kod is running in non-interactive CI mode.
func SetCIMode(enabled bool) {
	ciMode.Store(enabled)
}

// CIMode reports whether non-interactive CI mode is enabled.
func CIMode() bool {
	return ciMode.Load()
}

// ConfigureCommand applies CI stdin handling to an external command. In default
// mode it does not change the command; callers keep their existing stdin
// behaviour.
func ConfigureCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if CIMode() {
		cmd.Stdin = nil
	}
}

// ConfigureHookCommand applies CI handling to an install.sh hook and advertises
// CI mode through KOD_CI=1. Default mode leaves the command unchanged.
func ConfigureHookCommand(cmd *exec.Cmd) {
	if cmd == nil || !CIMode() {
		return
	}
	cmd.Stdin = nil
	cmd.Env = withEnvValue(cmd.Env, "KOD_CI", "1")
}

func withEnvValue(env []string, key, value string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+1)
	prefix := key + "="
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

// WrapCIError adds an actionable CI hint to an error only in CI mode. The
// original error is preserved and no credentials are added to the message.
func WrapCIError(err error, hint string) error {
	if err == nil || !CIMode() || strings.TrimSpace(hint) == "" {
		return err
	}
	return fmt.Errorf("%w; --ci: %s; configure it before running in CI (interactive prompts are disabled)", err, strings.TrimSpace(hint))
}
