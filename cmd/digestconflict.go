/*
Copyright © 2026 Kod project Contributors
*/
package cmd

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"

	"kod/internal"
	"kod/types"

	"gopkg.in/yaml.v3"
)

// inspectSkopeoDigest inspects a skopeo transport reference and returns its
// manifest digest. It captures stderr so a missing destination probe does not
// produce noisy errors.
func inspectSkopeoDigest(inspectPath string) (string, error) {
	execCmd := exec.Command("skopeo", "inspect", inspectPath)
	fmt.Println("Executing", execCmd.String())
	var output internal.SaveOutput
	var stderr bytes.Buffer
	output.NoEchoToStdOut = true
	execCmd.Stdout = &output
	execCmd.Stderr = &stderr
	if err := execCmd.Run(); err != nil {
		return "", err
	}
	inspectData := types.SkopeoInspectResult{}
	if err := yaml.Unmarshal(output.SavedOutput, &inspectData); err != nil {
		return "", fmt.Errorf("could not parse skopeo inspect output: %w", err)
	}
	return strings.TrimSpace(inspectData.Digest), nil
}

// checkExistingImageDigestConflict inspects an existing destination and applies
// the shared digest conflict rule before a copy is attempted. A missing or
// uninspectable destination is treated as absent so the normal copy path runs.
func checkExistingImageDigestConflict(inspectPath, destinationRef, sourceRef, sourceDigest string) error {
	src := strings.TrimSpace(sourceDigest)
	if src == "" || strings.TrimSpace(inspectPath) == "" {
		return nil
	}
	existingDigest, err := inspectSkopeoDigest(inspectPath)
	if err != nil {
		return nil
	}
	return internal.ValidateContainerDigestConflict(sourceRef, destinationRef, src, existingDigest)
}
