/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"os"
	"strings"

	"kod/internal"
	"kod/types"
)

func skippedContainerKey(ctr types.SkippedContainer) string {
	return ctr.Registry + "\x00" + ctr.Repository + "\x00" + ctr.Tag
}

func finaliseContainerDigests(tempPath string, containers []types.ContainerImage, sourceRegistries []string, targetOS, targetArch string, warnOnly bool, chartsDir, rootChartDir string, valuesFiles []string) ([]types.ContainerImage, []types.SkippedContainer, error) {
	finalContainers := make([]types.ContainerImage, 0, len(containers))
	skippedContainers := []types.SkippedContainer{}
	skippedSeen := map[string]bool{}
	var workloadReferences []internal.WorkloadSchedulingReference
	workloadReferencesLoaded := false
	for idx, ctr := range containers {
		sourceRegistry := strings.TrimSpace(ctr.Registry)
		if idx < len(sourceRegistries) && strings.TrimSpace(sourceRegistries[idx]) != "" {
			sourceRegistry = strings.TrimSpace(sourceRegistries[idx])
		}
		if sourceRegistry == "" {
			sourceRegistry = "docker.io"
		}
		repoRef := "docker://" + sourceRegistry + "/" + ctr.Repository
		sourceInfo, err := internal.ResolveSourceImageDigests(repoRef, ctr.Tag, targetOS, targetArch)
		if err != nil {
			platformUnavailable := internal.IsWrongArchitectureMessage(err.Error())
			if platformUnavailable {
				if !workloadReferencesLoaded {
					workloadReferences, _ = internal.InspectChartWorkloadScheduling(chartsDir, rootChartDir, valuesFiles, targetOS)
					workloadReferencesLoaded = true
				}
				if allConstrained, detail := internal.AllWorkloadReferencesConstrainedToOtherOS(workloadReferences, ctr, targetOS); allConstrained {
					archivePath := containerArchivePath(tempPath, ctr)
					_ = os.Remove(archivePath)
					skip := types.SkippedContainer{
						Registry:   sourceRegistry,
						Repository: ctr.Repository,
						Tag:        ctr.Tag,
						Digest:     ctr.Digest,
						Reason:     fmt.Sprintf("image has no %s/%s manifest and all workload references are scheduled to another OS (%s)", targetOS, targetArch, detail),
					}
					if !skippedSeen[skippedContainerKey(skip)] {
						skippedContainers = append(skippedContainers, skip)
						skippedSeen[skippedContainerKey(skip)] = true
					}
					fmt.Printf("WARNING: skipping container image %s:%s for target platform %s/%s because all workload scheduling constraints target another OS (%s)\n", repoRef, ctr.Tag, targetOS, targetArch, detail)
					continue
				}
			}
			if warnOnly && platformUnavailable {
				archivePath := containerArchivePath(tempPath, ctr)
				_ = os.Remove(archivePath)
				skip := types.SkippedContainer{
					Registry:   sourceRegistry,
					Repository: ctr.Repository,
					Tag:        ctr.Tag,
					Digest:     ctr.Digest,
					Reason:     err.Error(),
				}
				if !skippedSeen[skippedContainerKey(skip)] {
					skippedContainers = append(skippedContainers, skip)
					skippedSeen[skippedContainerKey(skip)] = true
				}
				fmt.Printf("WARNING: skipping container image %s:%s because it does not support target platform %s/%s (--wrong-arch-warn-only): %v\n", repoRef, ctr.Tag, targetOS, targetArch, err)
				continue
			}
			return nil, nil, fmt.Errorf("container image %s:%s digest resolution failed: %w", repoRef, ctr.Tag, err)
		}
		archivePath := containerArchivePath(tempPath, ctr)
		archiveInfo, err := internal.VerifyDockerArchive(archivePath, sourceInfo)
		if err != nil {
			return nil, nil, fmt.Errorf("container image %s:%s archive verification failed: %w", repoRef, ctr.Tag, err)
		}
		ctr.Digest = sourceInfo.SourceManifestDigest
		ctr.Digests = sourceInfo.ContainerDigests(archiveInfo.ManifestDigest)
		finalContainers = append(finalContainers, ctr)
	}
	if err := internal.MarkSkippedHints(chartsDir, skippedContainers); err != nil {
		return nil, nil, fmt.Errorf("could not mark skipped image hints: %w", err)
	}
	return finalContainers, skippedContainers, nil
}
