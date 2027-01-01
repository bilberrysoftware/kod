/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"
	"strings"
)

// helmAuthFailureOutput reports whether Helm output indicates an
// authentication/authorisation failure that needs preconfigured credentials.
func helmAuthFailureOutput(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range []string{
		"401", "unauthorized", "403", "forbidden", "authentication required",
		"needs authentication", "login required", "not logged in", "access denied",
		"denied: requested access", "invalid username/password", "invalid credentials",
		"token expired", "credentials",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// wrapHelmFetchError adds fail-fast credential guidance for Helm auth failures
// without putting credentials on command lines or logs.
func wrapHelmFetchError(operation, target string, err error, output string) error {
	trimmed := strings.TrimSpace(output)
	baseTarget := strings.TrimSpace(target)
	if baseTarget == "" {
		baseTarget = "the configured Helm repository/registry"
	}
	base := fmt.Errorf("helm %s failed for %s: %v: %s", operation, baseTarget, err, trimmed)
	if helmAuthFailureOutput(trimmed) {
		return fmt.Errorf("%w; Helm authentication appears to be required. Preconfigure Helm credentials before packaging (for HTTPS chart repositories use 'helm repo add <name> <url> --username <user> --password <token>' or a Helm repository credentials file; for OCI registries use 'helm registry login <host>'). Kod never accepts credentials in URLs/flags and does not print them", base)
	}
	return base
}
