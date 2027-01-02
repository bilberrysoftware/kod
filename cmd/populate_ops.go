/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kod/internal"
	"kod/types"

	"gopkg.in/yaml.v3"
)

func normaliseRegistryHost(registryUrl string) string {
	host := strings.TrimSpace(registryUrl)
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "oci://")
	return strings.TrimRight(host, "/")
}

func normaliseProjectPath(project string) string {
	return strings.Trim(strings.TrimSpace(project), "/")
}

func validateKodAppDeployFlags(manifest types.KodAppMetadata, registryChanged bool, registryUrl string, projectChanged bool, projectFolder string, requestNoDigests bool) error {
	if registryChanged && normaliseRegistryHost(registryUrl) != manifest.Registry.Host {
		return fmt.Errorf("-r/--registry %q does not match .kodapp registry %q", registryUrl, manifest.Registry.Host)
	}
	if projectChanged && normaliseProjectPath(projectFolder) != manifest.Registry.Project {
		return fmt.Errorf("-j/--project %q does not match .kodapp project %q", projectFolder, manifest.Registry.Project)
	}
	if requestNoDigests && !manifest.Values.NoDigests {
		return fmt.Errorf("--no-digests conflicts with kod-values.yaml generated with digests; re-run kod populate with --no-digests")
	}
	return nil
}

func loadPackageAndHints(tmpFolder string) (types.Package, types.HintsFile, error) {
	fmt.Println("Reading kod-package.yaml")
	return loadPackageAndHintsQuiet(tmpFolder)
}

func loadPackageAndHintsQuiet(tmpFolder string) (types.Package, types.HintsFile, error) {
	kodPackage := types.Package{}
	packageBytes, err := os.ReadFile(filepath.Join(tmpFolder, "kod-package.yaml"))
	if err != nil {
		return kodPackage, types.HintsFile{}, fmt.Errorf("error reading kod-package.yaml: %w", err)
	}
	if err := yaml.Unmarshal(packageBytes, &kodPackage); err != nil {
		return kodPackage, types.HintsFile{}, fmt.Errorf("error parsing kod-package.yaml: %w", err)
	}
	internal.NormalisePackageMetadata(&kodPackage)
	if err := internal.ValidatePackageMetadata(&kodPackage); err != nil {
		return kodPackage, types.HintsFile{}, err
	}
	if err := internal.ValidateHelmfilePackageFiles(tmpFolder, &kodPackage); err != nil {
		return kodPackage, types.HintsFile{}, err
	}
	hints := types.HintsFile{}
	if kodPackage.Type == "helmfile" {
		charts, chartHintsErr := loadHelmfileChartHints(tmpFolder, kodPackage)
		if chartHintsErr != nil {
			return kodPackage, hints, chartHintsErr
		}
		hints.Format = types.KodHintsFormat
		hints.FormatVersion = types.KodHintsFormatVersion
		for _, chart := range charts {
			hints.Images = append(hints.Images, chart.Hints.Images...)
			hints.ImagePullSecrets = append(hints.ImagePullSecrets, chart.Hints.ImagePullSecrets...)
			hints.IgnoreImages = append(hints.IgnoreImages, chart.Hints.IgnoreImages...)
		}
		return kodPackage, hints, nil
	}
	hintsBytes, err := os.ReadFile(filepath.Join(tmpFolder, "charts", kodPackage.Name+"-"+kodPackage.Version+"-hints.yaml"))
	if err != nil {
		return kodPackage, hints, fmt.Errorf("error reading hints file: %w", err)
	}
	if err := yaml.Unmarshal(hintsBytes, &hints); err != nil {
		return kodPackage, hints, fmt.Errorf("error parsing hints file: %w", err)
	}
	internal.NormaliseHintsMetadata(&hints)
	if err := internal.ValidateHintsMetadata(&hints); err != nil {
		return kodPackage, hints, err
	}
	return kodPackage, hints, nil
}

func populatedRepositoryPath(ctr types.ContainerImage, projectFolder string) string {
	repoPath := ""
	if strings.HasPrefix(projectFolder, "/") {
		repoPath += projectFolder[1:]
	} else {
		repoPath += projectFolder
	}
	if ctr.Registry != "" {
		repoPath += "/" + ctr.Registry
	}
	if !strings.HasSuffix(repoPath, "/") {
		repoPath += "/"
	}
	return repoPath + ctr.Repository
}

type populatedContainerResult struct {
	ContainerFileMap map[string]string
	FallbackTagPaths map[string]string
	TargetDigests    map[string]types.ContainerImageDigests
	TargetRefs       map[string]string
}

func populatedContainerKey(ctr types.ContainerImage) string {
	return ctr.Registry + "\x00" + ctr.Repository + "\x00" + ctr.Tag
}

func cloneContainerDigestsLocal(source *types.ContainerImageDigests) *types.ContainerImageDigests {
	if source == nil {
		return nil
	}
	cloned := *source
	cloned.SourceLayerDigests = append([]string(nil), source.SourceLayerDigests...)
	cloned.SourceDiffIDs = append([]string(nil), source.SourceDiffIDs...)
	cloned.TargetDiffIDs = append([]string(nil), source.TargetDiffIDs...)
	return &cloned
}

// populateContainersIntoRegistry copies container tars into registryUrl using
// skopeo and rewrites hints to the populated image references. In strict mode
// (used by populate), missing archives fail instead of being skipped.
func populateContainersIntoRegistry(tmpFolder string, kodPackage types.Package, hints *types.HintsFile, registryUrl, projectFolder string, strict bool) (map[string]string, map[string]string, error) {
	result, err := populateContainersIntoRegistryDetailed(tmpFolder, kodPackage, hints, registryUrl, projectFolder, strict)
	if err != nil {
		return nil, nil, err
	}
	return result.ContainerFileMap, result.FallbackTagPaths, nil
}

func populateContainersIntoRegistryDetailed(tmpFolder string, kodPackage types.Package, hints *types.HintsFile, registryUrl, projectFolder string, strict bool) (populatedContainerResult, error) {
	result := populatedContainerResult{
		ContainerFileMap: make(map[string]string),
		FallbackTagPaths: make(map[string]string),
		TargetDigests:    make(map[string]types.ContainerImageDigests),
		TargetRefs:       make(map[string]string),
	}
	containerFileMap := result.ContainerFileMap
	fallbackTagPaths := result.FallbackTagPaths

	fmt.Println("Loading container images into local registry...")
	ctrRootFolder := filepath.Join(tmpFolder, "containers")
	folder, err := os.Stat(ctrRootFolder)
	if err != nil {
		return result, fmt.Errorf("containers folder %s does not exist", ctrRootFolder)
	}
	if !folder.IsDir() {
		return result, fmt.Errorf("containers folder %s is not a directory", ctrRootFolder)
	}
	if containersRequireOCIArchive(kodPackage.Containers) {
		if err := internal.CheckOrasVersion(); err != nil {
			return result, fmt.Errorf("OCI container image archives require ORAS v1.5.0+: %w", err)
		}
	}
	fmt.Println("Reading containers within folder", ctrRootFolder)

	regPath := normaliseRegistryHost(registryUrl)
	for _, ctr := range kodPackage.Containers {
		fmt.Println("Processing container with repository", ctr.Repository, "and tag", ctr.Tag)
		containerKey := populatedContainerKey(ctr)
		isVerifiedPackage := ctr.Digests != nil && strings.TrimSpace(ctr.Digests.SourceManifestDigest) != ""
		var sourceInfo internal.SourceImageDigestInfo
		imageFormat, formatErr := internal.NormalizeContainerImageFormat(ctr.ImageFormat)
		if formatErr != nil {
			return result, formatErr
		}

		repoPath := populatedRepositoryPath(ctr, projectFolder)

		destPath := regPath + "/" + repoPath
		finalPath := destPath + ":" + ctr.Tag

		for hIdx, hint := range hints.Images {
			if hint.PackagedImage.Registry == ctr.Registry &&
				hint.PackagedImage.Tag == ctr.Tag &&
				hint.PackagedImage.Repository == ctr.Repository {
				hint.PackagedImage.Registry = regPath
				hint.PackagedImage.Repository = repoPath
				hint.PackagedImage.Tag = ctr.Tag
				if ctr.Digest != "" {
					hint.PackagedImage.Digest = ctr.Digest
				}
				if ctr.Digests != nil {
					hint.PackagedImage.Digests = cloneContainerDigestsLocal(ctr.Digests)
				}
				hints.Images[hIdx] = hint
				continue
			}
			if hint.PackagedImage.Registry == ctr.Registry &&
				hint.PackagedImage.Repository == ctr.Repository {
				fmt.Println("")
				if !internal.ContainerVersionExists(kodPackage.Containers, hint.PackagedImage) {
					fmt.Println("WARNING Hint has an invalid container tag. Setting to this available container tag. Reg:", hint.PackagedImage.Registry, "Repo:", hint.PackagedImage.Repository, "Tag:", hint.PackagedImage.Tag, "->", ctr.Tag)
					hint.PackagedImage.Registry = regPath
					hint.PackagedImage.Repository = repoPath
					hint.PackagedImage.Tag = ctr.Tag
					if ctr.Digest != "" {
						hint.PackagedImage.Digest = ctr.Digest
					}
					if ctr.Digests != nil {
						hint.PackagedImage.Digests = cloneContainerDigestsLocal(ctr.Digests)
					}
					hints.Images[hIdx] = hint
					continue
				}
			}
		}

		ctrPath := containerArchivePath(tmpFolder, ctr)
		if _, err := os.Stat(ctrPath); err != nil {
			if strict {
				return result, fmt.Errorf("container archive is missing: %s", ctrPath)
			}
			internal.Warnln("WARNING: Container archive doesn't exist. Skipping copy of this archive. Archive path:", ctrPath)
			continue
		}
		if isVerifiedPackage {
			if strings.TrimSpace(ctr.Digests.PackagedManifestDigest) == "" {
				return result, fmt.Errorf("container image %s:%s is missing packagedManifestDigest metadata", ctr.Registry, ctr.Repository+":"+ctr.Tag)
			}
			sourceInfo = internal.SourceDigestInfoFromMetadata(ctr.Digests)
			archiveInfo, verifyErr := internal.VerifyContainerArchive(ctrPath, imageFormat, sourceInfo)
			if verifyErr != nil {
				return result, fmt.Errorf("container archive verification failed before upload for %s:%s: %w", ctr.Repository, ctr.Tag, verifyErr)
			}
			if !strings.EqualFold(archiveInfo.ManifestDigest, strings.TrimSpace(ctr.Digests.PackagedManifestDigest)) {
				return result, fmt.Errorf("container archive for %s:%s has manifest digest %s but package records %s", ctr.Repository, ctr.Tag, archiveInfo.ManifestDigest, ctr.Digests.PackagedManifestDigest)
			}
			sourceInfo.RawConfig = append([]byte(nil), archiveInfo.RawConfig...)
			sourceInfo.SourceOS = archiveInfo.OS
			sourceInfo.SourceArchitecture = archiveInfo.Architecture
		}
		if imageFormat == types.ContainerImageFormatOCIArchive {
			if err := checkExistingOCIArchiveTargetConflict(ctrPath, finalPath, containerImageReference(ctr), ctr.Digest); err != nil {
				return result, err
			}
		} else if err := checkExistingImageDigestConflict("docker://"+finalPath, "docker-archive:"+ctrPath, finalPath, containerImageReference(ctr), ctr.Digest); err != nil {
			return result, err
		}
		containerFileMap[regPath+"/"+repoPath+":"+ctr.Tag] = ctrPath
		fallbackTagPaths[regPath+"/"+repoPath] = ctr.Tag

		copyOutput, copyErr := pushContainerArchiveToRegistry(ctrPath, finalPath, imageFormat)
		if copyErr != nil {
			tool := "skopeo"
			if imageFormat == types.ContainerImageFormatOCIArchive {
				tool = "oras"
			}
			fmt.Println("Error running container image copy with", tool, ". Try", tool, "login", registryUrl, "first?", copyErr, "details:", copyOutput)
			return result, internal.WrapCIError(fmt.Errorf("error running %s copy: %w", tool, copyErr), fmt.Sprintf("preconfigure %s login or auth file for %s before running with --ci (passwords are never passed on the command line)", tool, registryUrl))
		}
		// Registries may rewrite the manifest when accepting a copied archive, so
		// pin generated values to the digest actually present in the destination.
		if isVerifiedPackage {
			targetInfo, verifyErr := internal.VerifyTargetImageAgainstSource("docker://"+finalPath, sourceInfo)
			if verifyErr != nil {
				return result, fmt.Errorf("target verification failed after upload for %s:%s: %w", ctr.Repository, ctr.Tag, verifyErr)
			}
			updatedDigests := cloneContainerDigestsLocal(ctr.Digests)
			updatedDigests.TargetManifestDigest = targetInfo.ManifestDigest
			updatedDigests.TargetConfigDigest = targetInfo.ConfigDigest
			updatedDigests.TargetDiffIDs = append([]string(nil), targetInfo.DiffIDs...)
			for hIdx, hint := range hints.Images {
				if hint.PackagedImage.Registry == regPath &&
					hint.PackagedImage.Repository == repoPath &&
					hint.PackagedImage.Tag == ctr.Tag {
					hint.PackagedImage.Digest = targetInfo.ManifestDigest
					hint.PackagedImage.Digests = cloneContainerDigestsLocal(updatedDigests)
					hints.Images[hIdx] = hint
				}
			}
			result.TargetDigests[containerKey] = *updatedDigests
			result.TargetRefs[containerKey] = finalPath
		} else {
			localDigest, inspectErr := inspectSkopeoDigest("docker://" + finalPath)
			if inspectErr == nil && strings.TrimSpace(localDigest) != "" {
				localDigest = strings.TrimSpace(localDigest)
				for hIdx, hint := range hints.Images {
					if hint.PackagedImage.Registry == regPath &&
						hint.PackagedImage.Repository == repoPath &&
						hint.PackagedImage.Tag == ctr.Tag {
						hint.PackagedImage.Digest = localDigest
						hints.Images[hIdx] = hint
					}
				}
				result.TargetDigests[containerKey] = types.ContainerImageDigests{TargetManifestDigest: localDigest}
				result.TargetRefs[containerKey] = finalPath
			}
		}
	}
	return result, nil
}

func applyPullSecretOverrides(valuesFile map[string]interface{}, hints types.HintsFile, additionalImagePullSecrets []string) {
	applyPullSecretOverridesTo(valuesFile, hints, additionalImagePullSecrets, os.Stdout)
}

func applyPullSecretOverridesTo(valuesFile map[string]interface{}, hints types.HintsFile, additionalImagePullSecrets []string, warnings io.Writer) {
	for _, ipsh := range hints.ImagePullSecrets {
		if "" != ipsh.SecretArrayPath {
			parts := strings.Split(ipsh.SecretArrayPath, ".")
			lastLevel := valuesFile
			for pIdx, part := range parts {
				if pIdx == len(parts)-1 {
					var secretArray []types.SecretReference
					for _, value := range ipsh.PackagedSecrets {
						secretArray = append(secretArray, value)
					}
					for _, value := range additionalImagePullSecrets {
						secretArray = append(secretArray, types.SecretReference{Name: value})
					}
					if ipsh.SecretArrayFormat == types.SecretArrayFormatStrings {
						names := make([]string, 0, len(secretArray))
						for _, secret := range secretArray {
							names = append(names, secret.Name)
						}
						lastLevel[part] = names
					} else {
						var content []types.SecretReference
						for _, secret := range secretArray {
							content = append(content, secret)
						}
						lastLevel[part] = content
					}
				} else {
					nested, ok := hintNestedMap(lastLevel, part)
					if !ok {
						fmt.Fprintln(warnings, "DEBUG: intermediate level has value that isn't interface. Skipping secret hint:", ipsh, "part:", part, "parts:", parts)
						break
					}
					lastLevel = nested
				}
			}
		}
		if "" != ipsh.SecretNamePath {
			if "" != ipsh.EnabledFlagPath {
				internal.SetRelativeMapValueBoolean(&valuesFile, "", ipsh.EnabledFlagPath, true)
			}
			var secretArray []types.SecretReference
			for _, value := range ipsh.PackagedSecrets {
				secretArray = append(secretArray, value)
			}
			for _, value := range additionalImagePullSecrets {
				secretArray = append(secretArray, types.SecretReference{Name: value})
			}
			if len(secretArray) > 0 {
				internal.SetRelativeMapValue(&valuesFile, "", ipsh.SecretNamePath, secretArray[0].Name)
			}
		}
	}
}

func generateDeploymentValues(hints types.HintsFile, containerFileMap, fallbackTagPaths map[string]string, additionalImagePullSecrets []string, noDigests bool) map[string]interface{} {
	return generateDeploymentValuesTo(hints, containerFileMap, fallbackTagPaths, additionalImagePullSecrets, noDigests, os.Stdout)
}

func generateDeploymentValuesTo(hints types.HintsFile, containerFileMap, fallbackTagPaths map[string]string, additionalImagePullSecrets []string, noDigests bool, warnings io.Writer) map[string]interface{} {
	valuesFile := map[string]interface{}{}
	for _, hint := range hints.Images {
		if hint.Skipped {
			continue
		}
		if hint.RegistryPath == hint.RepositoryPath+"./" && hint.TagPath == hint.RepositoryPath+".:" && !strings.Contains(hint.RepositoryPath, "/") {
			finalVersion := hint.PackagedImage.Tag
			ctrId := hint.PackagedImage.Registry + "/" + hint.PackagedImage.Repository
			if containerFileMap[ctrId+":"+hint.PackagedImage.Tag] == "" {
				fmt.Fprintln(warnings, fmt.Sprintf("WARNING: Version '%s' in helm chart for container '%s' isn't available in archive. Attempting fallback version", hint.PackagedImage.Tag, ctrId))
				if fallback := fallbackTagPaths[ctrId]; fallback == "" {
					fmt.Fprintln(warnings, " - WARNING: No valid fallback tag value detected for container:", ctrId)
				} else {
					fmt.Fprintln(warnings, " - Found valid fallback tag:", fallback)
					finalVersion = fallback
				}
			}
			fullImage := hint.PackagedImage.Registry + "/" + hint.PackagedImage.Repository + ":" + finalVersion
			if !noDigests && hint.PackagedImage.Digest != "" && hint.DigestPath == hint.RepositoryPath+".@" {
				fullImage += "@" + hint.PackagedImage.Digest
			}
			internal.SetRelativeMapValue(&valuesFile, hint.ParentPath, hint.RepositoryPath, fullImage)
			continue
		}
		parts := strings.Split(hint.ParentPath, ".")
		lastLevel := valuesFile
		for pIdx, part := range parts {
			if pIdx == len(parts)-1 {
				content := hintLeafContentMap(lastLevel, part)
				slashIdx := strings.LastIndex(hint.RepositoryPath, "/")
				absolutePaths := slashIdx != -1
				if absolutePaths {
					nsPath := hint.RepositoryPath[:slashIdx]
					namePath := hint.RepositoryPath[slashIdx+1:]
					nsValue := ""
					nameValue := hint.PackagedImage.Repository
					actualSlashIdx := strings.LastIndex(hint.PackagedImage.Repository, "/")
					if actualSlashIdx != -1 {
						nsValue = hint.PackagedImage.Repository[:actualSlashIdx]
						nameValue = hint.PackagedImage.Repository[actualSlashIdx+1:]
					}
					internal.SetRelativeMapValue(&valuesFile, hint.ParentPath, hint.RegistryPath, hint.PackagedImage.Registry)
					internal.SetRelativeMapValue(&valuesFile, hint.ParentPath, nsPath, nsValue)
					internal.SetRelativeMapValue(&valuesFile, hint.ParentPath, namePath, nameValue)
				} else {
					content[hint.RepositoryPath] = hint.PackagedImage.Repository
					if hint.RegistryPath == hint.RepositoryPath+"./" {
						if strings.HasSuffix(hint.PackagedImage.Registry, "/") {
							content[hint.RepositoryPath] = hint.PackagedImage.Registry + content[hint.RepositoryPath]
						} else {
							content[hint.RepositoryPath] = hint.PackagedImage.Registry + "/" + content[hint.RepositoryPath]
						}
					} else {
						content[hint.RegistryPath] = hint.PackagedImage.Registry
					}
					if hint.TagPath == hint.RepositoryPath+".:" {
						if hint.DigestPath != hint.RepositoryPath+".@" {
							content[hint.RepositoryPath] = content[hint.RepositoryPath] + ":" + hint.PackagedImage.Tag
						}
					} else {
						content[hint.TagPath] = hint.PackagedImage.Tag
					}
					if !noDigests && hint.DigestPath != "" {
						if hint.DigestPath == hint.RepositoryPath+".@" {
							content[hint.RepositoryPath] = content[hint.RepositoryPath] + "@" + hint.PackagedImage.Digest
						} else {
							content[hint.DigestPath] = hint.PackagedImage.Digest
						}
					}
				}

				finalVersion := hint.PackagedImage.Tag
				ctrId := hint.PackagedImage.Registry + "/" + hint.PackagedImage.Repository
				ctrTarFile := containerFileMap[ctrId+":"+hint.PackagedImage.Tag]
				if ctrTarFile == "" {
					fmt.Fprintln(warnings, fmt.Sprintf("WARNING: Version '%s' in helm chart for container '%s' isn't available in archive. Attempting fallback version", hint.PackagedImage.Tag, ctrId))
					fallback := fallbackTagPaths[ctrId]
					if fallback == "" {
						fmt.Fprintln(warnings, " - WARNING: No valid fallback tag value detected for container:", ctrId)
					} else {
						fmt.Fprintln(warnings, " - Found valid fallback tag:", fallback)
						finalVersion = fallback
					}
				}

				if absolutePaths {
					if hint.TagPath != "" {
						internal.SetRelativeMapValue(&valuesFile, hint.ParentPath, hint.TagPath, finalVersion)
					}
					if hint.DigestPath != "" {
						internal.SetRelativeMapValue(&valuesFile, hint.ParentPath, hint.DigestPath, hint.PackagedImage.Digest)
					}
				} else {
					content[hint.TagPath] = finalVersion
					lastLevel[part] = content
				}
			} else {
				if nil == lastLevel[part] {
					newIface := map[string]interface{}{}
					lastLevel[part] = newIface
				}
				lastLevel = lastLevel[part].(map[string]interface{})
			}
		}
	}
	applyPullSecretOverridesTo(valuesFile, hints, additionalImagePullSecrets, warnings)
	return valuesFile
}

func loadValuesFile(path string) (map[string]interface{}, error) {
	valuesFile := map[string]interface{}{}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return valuesFile, err
	}
	if len(bytes) == 0 {
		return valuesFile, nil
	}
	if err := yaml.Unmarshal(bytes, &valuesFile); err != nil {
		return valuesFile, err
	}
	return valuesFile, nil
}

func writeValuesFile(path string, valuesFile map[string]interface{}) error {
	bytes, err := yaml.Marshal(valuesFile)
	if err != nil {
		return err
	}
	return os.WriteFile(path, bytes, 0o644)
}
