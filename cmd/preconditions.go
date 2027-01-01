/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kod/internal"
	"kod/types"
)

// checkSkopeoLogin verifies the current skopeo login state for a target
// registry before any image copy runs. It returns the logged-in user (when
// skopeo reports one) and an actionable error when authentication is missing.
func checkSkopeoLogin(registryURL string) (string, error) {
	registry := strings.TrimRight(strings.TrimSpace(registryURL), "/")
	loginCmd := exec.Command("skopeo", "login", "--get-login", registry)
	var output internal.SaveOutput
	var stderr bytes.Buffer
	output.NoEchoToStdOut = true
	loginCmd.Stdin = os.Stdin
	loginCmd.Stdout = &output
	loginCmd.Stderr = &stderr
	internal.ConfigureCommand(loginCmd)
	if err := loginCmd.Run(); err != nil {
		detail := strings.TrimSpace(strings.TrimSpace(stderr.String()) + " " + strings.TrimSpace(output.String()))
		message := fmt.Sprintf("not logged in to target registry %s (skopeo login check failed: %v)", registry, err)
		if detail != "" {
			message += ": " + detail
		}
		message += fmt.Sprintf("; run 'skopeo login %s' before copying images", registry)
		return "", internal.WrapCIError(fmt.Errorf("%s", message), fmt.Sprintf("preconfigure skopeo login or auth file for %s before running with --ci (run 'skopeo login %s' outside CI; passwords are never passed on the command line)", registry, registry))
	}
	return strings.TrimSpace(output.String()), nil
}

func containerArchivePath(tmpFolder string, ctr types.ContainerImage) string {
	paths := []string{tmpFolder, "containers"}
	paths = append(paths, strings.Split(ctr.Registry, "/")...)
	paths = append(paths, strings.Split(ctr.Repository, "/")...)
	paths = append(paths, ctr.Tag+".tar")
	return filepath.Join(paths...)
}

// validateRequiredContainerArchives ensures every container referenced by a
// package has a packaged archive before any copy or Helm installation begins.
func validateRequiredContainerArchives(tmpFolder string, containers []types.ContainerImage) error {
	for _, ctr := range containers {
		ctrPath := containerArchivePath(tmpFolder, ctr)
		info, err := os.Stat(ctrPath)
		if err != nil || info.IsDir() {
			return fmt.Errorf("required container image %q is missing from the package (expected archive %s)", containerImageReference(ctr), ctrPath)
		}
	}
	return nil
}
