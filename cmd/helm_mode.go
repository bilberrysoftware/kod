/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"kod/internal"
)

var packageHelm4 bool
var populateHelm4 bool
var deployHelm4 bool
var destroyHelm4 bool
var activeHelm4 bool

// resolveHelmExecutable selects the Helm binary. Helm 3 ("helm") is always the
// default; --helm4 requires a separate Helm 4 binary (KOD_HELM4_BIN or "helm4"
// on PATH) and never silently substitutes Helm 4 for Helm 3.
func resolveHelmExecutable(helm4 bool) (string, error) {
	if !helm4 {
		return "helm", nil
	}
	candidate := strings.TrimSpace(os.Getenv("KOD_HELM4_BIN"))
	if candidate == "" {
		candidate = "helm4"
	}
	path, err := exec.LookPath(candidate)
	if err != nil {
		return "", fmt.Errorf("--helm4 requires the Helm 4 binary: set KOD_HELM4_BIN to a Helm v4 executable or install it as 'helm4' on PATH (Helm 3 remains the default and is not replaced): %w", err)
	}
	if output, verr := exec.Command(path, "version", "--short").CombinedOutput(); verr == nil {
		version := strings.TrimSpace(string(output))
		if version != "" && !strings.Contains(strings.ToLower(version), "v4") {
			return "", fmt.Errorf("--helm4 requires Helm v4 but %q reports %q; Helm 3 remains the default", path, version)
		}
	}
	return path, nil
}

// configureHelmMode applies the requested Helm major mode for this command.
func configureHelmMode(helm4 bool) error {
	path, err := resolveHelmExecutable(helm4)
	if err != nil {
		return err
	}
	activeHelm4 = helm4
	internal.SetHelmBinary(path)
	return nil
}

// helmBinary returns the configured Helm executable for direct exec calls.
func helmBinary() string {
	if activeHelm4 {
		if path, err := resolveHelmExecutable(true); err == nil {
			return path
		}
	}
	return internal.HelmBinary()
}
