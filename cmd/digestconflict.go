/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	internal.ConfigureCommand(execCmd)
	if err := execCmd.Run(); err != nil {
		return "", err
	}
	inspectData := types.SkopeoInspectResult{}
	if err := yaml.Unmarshal(output.SavedOutput, &inspectData); err != nil {
		return "", fmt.Errorf("could not parse skopeo inspect output: %w", err)
	}
	return strings.TrimSpace(inspectData.Digest), nil
}

// inspectSkopeoConfig returns a digest of skopeo's normalised image config.
// Manifest digests can change between an archive and a registry because registries
// store OCI manifests and may re-encode layers, but the image config (including
// its filesystem diff IDs and runtime settings) identifies the same image.
func inspectSkopeoConfig(inspectPath string) (string, error) {
	execCmd := exec.Command("skopeo", "inspect", "--config", inspectPath)
	fmt.Println("Executing", execCmd.String())
	var output internal.SaveOutput
	var stderr bytes.Buffer
	output.NoEchoToStdOut = true
	execCmd.Stdout = &output
	execCmd.Stderr = &stderr
	internal.ConfigureCommand(execCmd)
	if err := execCmd.Run(); err != nil {
		return "", err
	}
	if len(strings.TrimSpace(string(output.SavedOutput))) == 0 {
		return "", fmt.Errorf("empty image config for %s", inspectPath)
	}
	sum := sha256.Sum256(output.SavedOutput)
	return hex.EncodeToString(sum[:]), nil
}

func inspectSkopeoRawConfig(inspectPath string) ([]byte, error) {
	execCmd := exec.Command("skopeo", "inspect", "--raw", "--config", inspectPath)
	fmt.Println("Executing", execCmd.String())
	var output internal.SaveOutput
	var stderr bytes.Buffer
	output.NoEchoToStdOut = true
	execCmd.Stdout = &output
	execCmd.Stderr = &stderr
	internal.ConfigureCommand(execCmd)
	if err := execCmd.Run(); err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(output.SavedOutput))) == 0 {
		return nil, fmt.Errorf("empty raw image config for %s", inspectPath)
	}
	return output.SavedOutput, nil
}

// checkExistingImageDigestConflict inspects an existing destination and applies
// the shared digest conflict rule before a copy is attempted. A missing or
// uninspectable destination is treated as absent so the normal copy path runs.
// When manifest digests differ, identical image configs are allowed because a
// registry transport can rewrite the manifest without changing the image.
func checkExistingImageDigestConflict(inspectPath, sourceInspectPath, destinationRef, sourceRef, sourceDigest string) error {
	src := strings.TrimSpace(sourceDigest)
	if src == "" || strings.TrimSpace(inspectPath) == "" {
		return nil
	}
	existingDigest, err := inspectSkopeoDigest(inspectPath)
	if err != nil {
		return nil
	}
	if strings.EqualFold(src, strings.TrimSpace(existingDigest)) || strings.TrimSpace(existingDigest) == "" {
		return nil
	}
	if strings.TrimSpace(sourceInspectPath) != "" {
		sourceConfig, sourceErr := inspectSkopeoConfig(sourceInspectPath)
		destConfig, destErr := inspectSkopeoConfig(inspectPath)
		if sourceErr == nil && destErr == nil && sourceConfig == destConfig {
			return nil
		}
		sourceRaw, sourceRawErr := inspectSkopeoRawConfig(sourceInspectPath)
		destRaw, destRawErr := inspectSkopeoRawConfig(inspectPath)
		if sourceRawErr == nil && destRawErr == nil {
			if equal, compareErr := internal.ConfigsSemanticallyEqualRaw(sourceRaw, destRaw); compareErr == nil && equal {
				return nil
			}
		}
	}
	return internal.ValidateContainerDigestConflict(sourceRef, destinationRef, src, existingDigest)
}
