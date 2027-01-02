/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kod/internal"
	"kod/types"
)

func skippedContainerKey(ctr types.SkippedContainer) string {
	return ctr.Registry + "\x00" + ctr.Repository + "\x00" + ctr.Tag
}

type ContainerDigestOptions struct {
	WarnOnly      bool
	AllowLatest   bool
	ResolveLatest bool
}

func finaliseContainerDigests(tempPath string, containers []types.ContainerImage, sourceRegistries []string, targetOS, targetArch string, warnOnly bool, chartsDir, rootChartDir string, valuesFiles []string) ([]types.ContainerImage, []types.SkippedContainer, error) {
	return finaliseContainerDigestsWithOptions(tempPath, containers, sourceRegistries, targetOS, targetArch, ContainerDigestOptions{WarnOnly: warnOnly}, chartsDir, rootChartDir, valuesFiles)
}

func finaliseContainerDigestsWithOptions(tempPath string, containers []types.ContainerImage, sourceRegistries []string, targetOS, targetArch string, opts ContainerDigestOptions, chartsDir, rootChartDir string, valuesFiles []string) ([]types.ContainerImage, []types.SkippedContainer, error) {
	finalContainers := make([]types.ContainerImage, 0, len(containers))
	skippedContainers := []types.SkippedContainer{}
	skippedSeen := map[string]bool{}
	var workloadReferences []internal.WorkloadSchedulingReference
	workloadReferencesLoaded := false
	for idx, ctr := range containers {
		imageFormat, formatErr := internal.NormalizeContainerImageFormat(ctr.ImageFormat)
		if formatErr != nil {
			return nil, nil, fmt.Errorf("container image %s:%s: %w", ctr.Repository, ctr.Tag, formatErr)
		}
		ctr.ImageFormat = imageFormat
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
			if opts.WarnOnly && platformUnavailable {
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
		if opts.ResolveLatest && internal.IsLatestContainerTag(ctr.Tag) {
			aliasResult, aliasErr := internal.ResolveLatestTagAlias(repoRef, sourceInfo.SourceManifestDigest, targetOS, targetArch, nil, nil)
			if aliasErr != nil {
				return nil, nil, fmt.Errorf("container image %s:%s latest tag resolution failed: %w", repoRef, ctr.Tag, aliasErr)
			}
			ctr.AliasCandidates = append([]string(nil), aliasResult.Candidates...)
			for _, nonMatch := range aliasResult.NonMatches {
				fmt.Printf("WARNING: alias candidate for %s skipped as non-match: %s\n", repoRef, nonMatch)
			}
			if aliasResult.Alias != "" {
				oldTag := ctr.Tag
				ctr.Tag = aliasResult.Alias
				ctr.AliasTag = aliasResult.Alias
				ctr.LatestResolution = "resolve-alias"
				newPath := containerArchivePath(tempPath, ctr)
				if newPath != archivePath {
					if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
						return nil, nil, fmt.Errorf("creating alias container archive directory: %w", err)
					}
					_, oldStatErr := os.Stat(archivePath)
					_, newStatErr := os.Stat(newPath)
					switch {
					case oldStatErr == nil && os.IsNotExist(newStatErr):
						if err := os.Rename(archivePath, newPath); err != nil {
							return nil, nil, fmt.Errorf("renaming container archive for alias %q: %w", aliasResult.Alias, err)
						}
					case oldStatErr == nil && newStatErr == nil:
						// Another container already created the alias archive. It is
						// reusable only if it verifies against this S01 digest.
						if _, verifyErr := internal.VerifyContainerArchive(newPath, ctr.ImageFormat, sourceInfo); verifyErr != nil {
							return nil, nil, fmt.Errorf("existing alias archive %q does not match S01 digest for %s: %w", newPath, repoRef, verifyErr)
						}
						if err := os.Remove(archivePath); err != nil {
							return nil, nil, fmt.Errorf("removing duplicate latest archive %q: %w", archivePath, err)
						}
					case os.IsNotExist(oldStatErr) && newStatErr == nil:
						// A previous duplicate reference already renamed and verified
						// the archive; reuse it and verify below.
					case os.IsNotExist(oldStatErr) && os.IsNotExist(newStatErr):
						return nil, nil, fmt.Errorf("container archive %q for %s is missing before alias rename", archivePath, repoRef)
					default:
						if oldStatErr != nil {
							return nil, nil, fmt.Errorf("inspecting container archive %q: %w", archivePath, oldStatErr)
						}
						return nil, nil, fmt.Errorf("inspecting alias archive %q: %w", newPath, newStatErr)
					}
					archivePath = newPath
				}
				internal.Warnln(fmt.Sprintf("WARNING: resolved latest-tag image %s:%s to verified alias tag %s (%s); pass --no-resolve-latest-tag to disable default latest-tag resolution", repoRef, oldTag, aliasResult.Alias, sourceInfo.SourceManifestDigest))
			} else if !opts.AllowLatest {
				return nil, nil, fmt.Errorf("container image %s:%s uses latest but no verified non-latest alias tag matches selected manifest digest %s; pin a specific tag or digest, pass --allow-latest-tag to leave it as latest (use --resolve-latest-tag with --allow-latest-tag when only some images have aliases), or pass --no-resolve-latest-tag to reject latest tags instead of resolving them", repoRef, ctr.Tag, sourceInfo.SourceManifestDigest)
			} else {
				ctr.LatestResolution = "allow-latest-unresolved"
				internal.Warnln(fmt.Sprintf("WARNING: container image %s:%s has no verified non-latest alias tag for digest %s; leaving latest under --allow-latest-tag", repoRef, ctr.Tag, sourceInfo.SourceManifestDigest))
			}
		} else if opts.AllowLatest && internal.IsLatestContainerTag(ctr.Tag) && ctr.LatestResolution == "" {
			ctr.LatestResolution = "allow-latest"
		}
		archiveInfo, err := internal.VerifyContainerArchive(archivePath, ctr.ImageFormat, sourceInfo)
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
