/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import "strings"

var configuredHelmBinary = "helm"

// SetHelmBinary selects the Helm executable used by internal Helm helpers.
// The default remains "helm" (Helm 3); --helm4 explicitly selects Helm 4.
func SetHelmBinary(path string) {
	if strings.TrimSpace(path) == "" {
		configuredHelmBinary = "helm"
		return
	}
	configuredHelmBinary = path
}

// HelmBinary returns the configured Helm executable.
func HelmBinary() string {
	if strings.TrimSpace(configuredHelmBinary) == "" {
		return "helm"
	}
	return configuredHelmBinary
}
