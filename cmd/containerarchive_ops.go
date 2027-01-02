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
	"kod/types"
)

func containerImageFormat(ctr types.ContainerImage) (string, error) {
	format, err := internal.NormalizeContainerImageFormat(ctr.ImageFormat)
	if err != nil {
		return "", fmt.Errorf("container image %s:%s: %w", ctr.Repository, ctr.Tag, err)
	}
	return format, nil
}

// copyContainerImageToArchive stores a remote image in the package container
// archive using Skopeo for Docker archives or ORAS for OCI layout archives.
func copyContainerImageToArchive(srcPath, destPath, imageFormat, targetOS, targetArch, registryConfig string) (string, error) {
	format, err := internal.NormalizeContainerImageFormat(imageFormat)
	if err != nil {
		return "", err
	}
	if format == types.ContainerImageFormatOCIArchive {
		fmt.Println("Copying container image with ORAS to OCI archive:", destPath)
		return internal.CopyImageToOCIArchive(srcPath, destPath, targetOS, targetArch, registryConfig)
	}
	skopeoExec := exec.Command("skopeo", skopeoCopyPlatformArgs(srcPath, "docker-archive:"+destPath, targetOS, targetArch)...)
	var output internal.SaveOutput
	output.Prefix = internal.DecoratedEmojiPrefix("", "🚢", " ")
	skopeoExec.Stdin = os.Stdin
	skopeoExec.Stdout = &output
	skopeoExec.Stderr = &output
	internal.ConfigureCommand(skopeoExec)
	fmt.Println("Executing", skopeoExec.String())
	runErr := skopeoExec.Run()
	return output.String(), runErr
}

// pushContainerArchiveToRegistry copies a packaged container archive into the
// target registry using Skopeo for Docker archives or ORAS for OCI archives.
func pushContainerArchiveToRegistry(archivePath, destRef, imageFormat string) (string, error) {
	format, err := internal.NormalizeContainerImageFormat(imageFormat)
	if err != nil {
		return "", err
	}
	var command string
	var args []string
	if format == types.ContainerImageFormatOCIArchive {
		command = "oras"
		args = []string{"cp", "--from-oci-layout", archivePath + ":" + internal.OCIArchiveLayoutTag, destRef}
	} else {
		command = "skopeo"
		args = []string{"copy", "docker-archive:" + archivePath, "docker://" + destRef, "--retry-times", "5"}
	}
	copyExec := exec.Command(command, args...)
	fmt.Println("Executing", copyExec.String())
	var output internal.SaveOutput
	output.Prefix = internal.DecoratedEmojiPrefix("  ", "🚢", " ")
	copyExec.Stdin = os.Stdin
	copyExec.Stdout = &output
	copyExec.Stderr = &output
	internal.ConfigureCommand(copyExec)
	runErr := copyExec.Run()
	return output.String(), runErr
}

func checkExistingOCIArchiveDigestConflict(archivePath, destinationRef, sourceRef, sourceDigest string) error {
	src := strings.TrimSpace(sourceDigest)
	if src == "" {
		return nil
	}
	info, err := internal.InspectOCIArchive(archivePath)
	if err != nil {
		return nil
	}
	if strings.EqualFold(src, info.ManifestDigest) {
		return nil
	}
	return internal.ValidateContainerDigestConflict(sourceRef, destinationRef, src, info.ManifestDigest)
}

func checkExistingOCIArchiveTargetConflict(archivePath, targetRef, sourceRef, sourceDigest string) error {
	src := strings.TrimSpace(sourceDigest)
	if src == "" {
		return nil
	}
	existingDigest, err := inspectSkopeoDigest("docker://" + targetRef)
	if err != nil || strings.TrimSpace(existingDigest) == "" {
		return nil
	}
	if strings.EqualFold(src, strings.TrimSpace(existingDigest)) {
		return nil
	}
	info, inspectErr := internal.InspectOCIArchive(archivePath)
	if inspectErr == nil {
		if strings.EqualFold(strings.TrimSpace(existingDigest), info.ManifestDigest) {
			return nil
		}
		if targetRaw, rawErr := inspectSkopeoRawConfig("docker://" + targetRef); rawErr == nil {
			if equal, compareErr := internal.ConfigsSemanticallyEqualRaw(info.RawConfig, targetRaw); compareErr == nil && equal {
				return nil
			}
		}
	}
	return internal.ValidateContainerDigestConflict(sourceRef, targetRef, src, existingDigest)
}

func appendContainerArchiveCopyCommand(plan *internal.CommandPlan, ctr types.ContainerImage, archivePath, destRef string) error {
	format, err := containerImageFormat(ctr)
	if err != nil {
		return err
	}
	if format == types.ContainerImageFormatOCIArchive {
		plan.Add("oras", "cp", "--from-oci-layout", archivePath+":"+internal.OCIArchiveLayoutTag, destRef)
		return nil
	}
	plan.Add("skopeo", "copy", "docker-archive:"+archivePath, "docker://"+destRef, "--retry-times", "5")
	return nil
}

func containersRequireOCIArchive(containers []types.ContainerImage) bool {
	for _, ctr := range containers {
		format, err := internal.NormalizeContainerImageFormat(ctr.ImageFormat)
		if err == nil && format == types.ContainerImageFormatOCIArchive {
			return true
		}
	}
	return false
}
