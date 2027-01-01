/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"kod/internal"
	"kod/internal/supplychain"
	"kod/types"

	"gopkg.in/yaml.v3"
)

type helmfileChartRef struct {
	Key     string
	Name    string
	Version string
}

type helmfilePackageResult struct {
	PackagePath string
	PackageName string
	Version     string
	Charts      []types.HelmfileChart
	Releases    []types.HelmfileRelease
	TempPath    string
}

func sanitiseHelmfilePackageName(path string) string {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	stem = strings.TrimSuffix(stem, ".gotmpl")
	if stem == "" || stem == "helmfile" {
		stem = filepath.Base(filepath.Dir(path))
	}
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(stem) {
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if valid {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	name := strings.Trim(b.String(), "-._")
	if name == "" {
		return "helmfile"
	}
	return name
}

func helmfileContentVersion(helmfilePath string, stateFiles []string) (string, error) {
	h := sha256.New()
	data, err := os.ReadFile(helmfilePath)
	if err != nil {
		return "", err
	}
	h.Write(data)
	for _, stateFile := range stateFiles {
		abs, err := filepath.Abs(stateFile)
		if err != nil {
			return "", err
		}
		stateData, err := os.ReadFile(abs)
		if err != nil {
			return "", fmt.Errorf("failed to read Helmfile state values file %q: %w", stateFile, err)
		}
		h.Write([]byte{0})
		h.Write(stateData)
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

type helmfileListedRelease struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Chart     string `json:"chart"`
	Version   string `json:"version"`
	Enabled   bool   `json:"enabled"`
	Installed bool   `json:"installed"`
}

func resolveHelmfileList(absHelmfile string, stateValuesFiles []string) ([]helmfileListedRelease, error) {
	args := []string{"list", "--file", absHelmfile, "--output", "json", "--skip-charts", "--skip-deps"}
	for _, stateFile := range stateValuesFiles {
		absState, err := filepath.Abs(stateFile)
		if err != nil {
			return nil, err
		}
		args = append(args, "--state-values-file", absState)
	}
	command := exec.Command("helmfile", args...)
	internal.ConfigureCommand(command)
	fmt.Println("Executing", command.String())
	output, err := command.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("helmfile list failed: %v: %s", err, strings.TrimSpace(string(output)))
	}
	releases := []helmfileListedRelease{}
	if err := json.Unmarshal(output, &releases); err != nil {
		return nil, fmt.Errorf("failed to parse helmfile list output: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return releases, nil
}

func findChartFolder(root string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(root, entry.Name())
		if _, err := os.Stat(filepath.Join(candidate, "Chart.yaml")); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no Chart.yaml found in downloaded chart folder %s", root)
}

func resolveHelmfileChart(helmfileDir string, input internal.HelmfileInput, release internal.HelmfileReleaseInput, version string, cacheDir string) (string, error) {
	chartRef := strings.TrimSpace(release.Chart)
	version = strings.TrimSpace(version)
	if version == "" {
		version = strings.TrimSpace(release.Version)
	}

	localCandidate := chartRef
	if !filepath.IsAbs(localCandidate) {
		localCandidate = filepath.Join(helmfileDir, localCandidate)
	}
	if info, err := os.Stat(localCandidate); err == nil {
		if info.IsDir() {
			if _, chartErr := os.Stat(filepath.Join(localCandidate, "Chart.yaml")); chartErr == nil {
				return localCandidate, nil
			}
			return "", fmt.Errorf("local chart folder %q has no Chart.yaml", localCandidate)
		}
		if strings.HasSuffix(strings.ToLower(localCandidate), ".tgz") || strings.HasSuffix(strings.ToLower(localCandidate), ".tar.gz") {
			dest := filepath.Join(cacheDir, "local-"+sanitiseHelmfilePackageName(localCandidate))
			if err := os.RemoveAll(dest); err != nil {
				return "", err
			}
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return "", err
			}
			if _, err := internal.ExtractTarArchive(context.Background(), localCandidate, dest); err != nil {
				return "", fmt.Errorf("failed to unpack local chart archive %q: %w", localCandidate, err)
			}
			return findChartFolder(dest)
		}
		return "", fmt.Errorf("local chart reference %q is not a chart folder or archive", localCandidate)
	}

	if strings.HasPrefix(chartRef, "oci://") {
		dest := filepath.Join(cacheDir, fmt.Sprintf("oci-%d", time.Now().UnixNano()))
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", err
		}
		args := helmPullArgs(chartRef, dest, version)
		command := exec.Command(helmBinary(), args...)
		internal.ConfigureCommand(command)
		fmt.Println("Executing", command.String())
		if output, err := command.CombinedOutput(); err != nil {
			return "", wrapHelmFetchError("pull", chartRef, err, string(output))
		}
		return findChartFolder(dest)
	}

	repoURL, ok := internal.HelmfileRepositoryURL(input, chartRef)
	if !ok {
		return "", fmt.Errorf("chart reference %q is neither a local chart, an oci:// URL nor a configured Helmfile repository/chart reference", chartRef)
	}
	parts := strings.SplitN(chartRef, "/", 2)
	chartName := parts[1]
	dest := filepath.Join(cacheDir, fmt.Sprintf("repo-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	args := []string{"pull", chartName, "--repo", repoURL, "--untar", "--untardir", dest}
	args = appendChartVersionArgs(args, version)
	command := exec.Command(helmBinary(), args...)
	internal.ConfigureCommand(command)
	fmt.Println("Executing", command.String())
	if output, err := command.CombinedOutput(); err != nil {
		return "", wrapHelmFetchError("pull", repoURL, err, string(output))
	}
	return findChartFolder(dest)
}

func materialiseHelmfileReleaseValues(tempPath, helmfileDir string, release types.HelmfileRelease, releaseIndex int, releaseInput internal.HelmfileReleaseInput) ([]string, error) {
	values := []string{}
	valuesDir := filepath.Join(tempPath, "helmfile", "values")
	if len(releaseInput.Values) > 0 {
		if err := os.MkdirAll(valuesDir, 0o755); err != nil {
			return nil, err
		}
	}
	for valueIndex, rawValue := range releaseInput.Values {
		relName := fmt.Sprintf("%02d-%s-values-%03d.yaml", releaseIndex+1, sanitiseHelmfilePackageName(release.Name), valueIndex+1)
		dest := filepath.Join(valuesDir, relName)
		switch v := rawValue.(type) {
		case string:
			src := v
			if !filepath.IsAbs(src) {
				src = filepath.Join(helmfileDir, src)
			}
			data, err := os.ReadFile(src)
			if err != nil {
				return nil, fmt.Errorf("failed to read values file %q for release %q: %w", v, release.Name, err)
			}
			if err := os.WriteFile(dest, data, 0o644); err != nil {
				return nil, err
			}
		case map[string]interface{}:
			data, err := yaml.Marshal(v)
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(dest, data, 0o644); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("release %q has unsupported values entry %T", release.Name, rawValue)
		}
		values = append(values, filepath.ToSlash(filepath.Join("helmfile", "values", relName)))
	}
	return values, nil
}

func collectHelmfileDetectionValues(helmfileDir string, releases []internal.HelmfileReleaseInput, chartRef, chartVersion string) ([]string, []map[string]interface{}, error) {
	detectionFiles := []string{}
	detectionMaps := []map[string]interface{}{}
	chartRef = strings.TrimSpace(chartRef)
	chartVersion = strings.TrimSpace(chartVersion)
	for _, release := range releases {
		if strings.TrimSpace(release.Chart) != chartRef || strings.TrimSpace(release.Version) != chartVersion {
			continue
		}
		for _, rawValue := range release.Values {
			switch value := rawValue.(type) {
			case string:
				path := value
				if !filepath.IsAbs(path) {
					path = filepath.Join(helmfileDir, path)
				}
				if _, err := os.Stat(path); err != nil {
					return nil, nil, fmt.Errorf("failed reading values file %q for release %q: %w", value, release.Name, err)
				}
				detectionFiles = append(detectionFiles, path)
			case map[string]interface{}:
				detectionMaps = append(detectionMaps, value)
			}
		}
	}
	return detectionFiles, detectionMaps, nil
}

func fetchHelmfileContainers(tempPath string, containerList *types.ContainerImageList, targetOS, targetArch string, registryRegexp []*regexp.Regexp) ([]types.ComplianceWarning, []string) {
	warnings := []types.ComplianceWarning{}
	sourceRegistries := make([]string, len(containerList.Containers))
	ctrFolder := filepath.Join(tempPath, "containers")
	if err := os.MkdirAll(ctrFolder, 0o755); err != nil {
		fmt.Println("Error creating containers folder:", ctrFolder, "error:", err)
		os.Exit(1)
	}
	for idx := range containerList.Containers {
		ctr := containerList.Containers[idx]
		if ctr.RequestedTag == "" && ctr.LatestResolution == "" {
			ctr.RequestedTag = ctr.Tag
		}
		sourceRegistry := ctr.Registry
		if sourceRegistry == "" {
			first := strings.SplitN(ctr.Repository, "/", 2)[0]
			if strings.Contains(first, ".") || strings.Contains(first, ":") {
				sourceRegistry = first
				ctr.Repository = strings.TrimPrefix(ctr.Repository, first+"/")
			} else {
				sourceRegistry = "docker.io"
			}
		}
		ctr.Registry = sourceRegistry
		sourceRegistries[idx] = sourceRegistry
		if registryMatchesHideRegexps(ctr.Registry, registryRegexp) {
			ctr.Registry = ""
		}
		cf := ctrFolder
		if ctr.Registry != "" {
			cf = filepath.Join(ctrFolder, ctr.Registry)
		}
		ctrFile := filepath.Join(cf, ctr.Repository, ctr.Tag+".tar")
		if _, err := os.Stat(ctrFile); err == nil {
			if policyErr := internal.ValidateContainerTagPolicyWithOptions(sourceRegistry+"/"+ctr.Repository, ctr.Tag, ctr.Digest, "", internal.LatestTagPolicy{AllowLatest: packageAllowLatestTag, ResolveLatest: packageResolveLatestTag}); policyErr != nil {
				internal.Errorln("Error:", policyErr)
				os.Exit(1)
			}
			containerList.Containers[idx] = ctr
			continue
		}
		srcRef := sourceRegistry + "/" + ctr.Repository
		imagePath := "docker://" + srcRef + ":" + ctr.Tag
		inspectExec := exec.Command("skopeo", skopeoInspectPlatformArgs(imagePath, targetOS, targetArch)...)
		internal.ConfigureCommand(inspectExec)
		fmt.Println("Executing", inspectExec.String())
		var inspectOutput internal.SaveOutput
		inspectOutput.NoEchoToStdOut = true
		var inspectErrBuffer bytes.Buffer
		inspectExec.Stdout = &inspectOutput
		inspectExec.Stderr = &inspectErrBuffer
		if err := inspectExec.Run(); err != nil {
			fallbackPath := ""
			if strings.HasPrefix(ctr.Tag, "v") {
				fallbackPath = "docker://" + srcRef + ":" + ctr.Tag[1:]
			} else {
				fallbackPath = "docker://" + srcRef + ":v" + ctr.Tag
			}
			fmt.Println("Attempting tag version workaround:", fallbackPath)
			retryExec := exec.Command("skopeo", skopeoInspectPlatformArgs(fallbackPath, targetOS, targetArch)...)
			internal.ConfigureCommand(retryExec)
			retryOutput := internal.SaveOutput{NoEchoToStdOut: true}
			var retryErr bytes.Buffer
			retryExec.Stdout = &retryOutput
			retryExec.Stderr = &retryErr
			if retryErrRun := retryExec.Run(); retryErrRun == nil {
				inspectOutput = retryOutput
				imagePath = fallbackPath
				if strings.HasPrefix(ctr.Tag, "v") {
					ctr.Tag = ctr.Tag[1:]
				} else {
					ctr.Tag = "v" + ctr.Tag
				}
				warnings = append(warnings, types.ComplianceWarning{
					Type:      types.ReferencedTypeContainerImage,
					Reference: srcRef + ":" + ctr.Tag,
					Message:   fmt.Sprintf("Container tag for %q was adjusted to %q to match the registry", ctr.Repository, ctr.Tag),
				})
			} else {
				fmt.Println("Error inspecting container image", imagePath, err, "details:", strings.TrimSpace(inspectErrBuffer.String()+" "+retryErr.String()))
				if internal.IsWrongArchitectureMessage(inspectErrBuffer.String() + " " + retryErr.String()) {
					internal.Warnln("WARNING: container image", imagePath, "does not support target platform", targetOS+"/"+targetArch, "(deferring platform decision to workload scheduling constraints / --wrong-arch-warn-only)")
					continue
				}
				os.Exit(1)
			}
		}
		inspectData := types.SkopeoInspectResult{}
		if err := yaml.Unmarshal(inspectOutput.SavedOutput, &inspectData); err != nil {
			fmt.Println("Error parsing skopeo inspect output:", err)
			os.Exit(1)
		}
		selectedTag := internal.SelectContainerTagFromInspect(ctr.Tag, inspectData)
		if selectedTag != "" && selectedTag != ctr.Tag {
			ctr.Tag = selectedTag
			imagePath = "docker://" + srcRef + ":" + ctr.Tag
			retryInspect := exec.Command("skopeo", skopeoInspectPlatformArgs(imagePath, targetOS, targetArch)...)
			internal.ConfigureCommand(retryInspect)
			retryOutput := internal.SaveOutput{NoEchoToStdOut: true}
			var retryStderr bytes.Buffer
			retryInspect.Stdout = &retryOutput
			retryInspect.Stderr = &retryStderr
			if err := retryInspect.Run(); err == nil {
				if unmarshalErr := yaml.Unmarshal(retryOutput.SavedOutput, &inspectData); unmarshalErr != nil {
					fmt.Println("Error parsing selected tag skopeo inspect output:", unmarshalErr)
					os.Exit(1)
				}
			}
		}
		imageRefForArch := srcRef + ":" + ctr.Tag
		if archErr := internal.ValidateTargetImageArchitecture(imageRefForArch, inspectData.OS, inspectData.Architecture, targetOS, targetArch); archErr != nil {
			internal.Warnln("WARNING:", archErr.Error(), "(deferring platform decision to workload scheduling constraints / --wrong-arch-warn-only)")
			continue
		}
		declaredDigest := strings.TrimSpace(ctr.Digest)
		suggestedTag := internal.SuggestedPinnedContainerTagFromInspect(ctr.Tag, inspectData)
		if policyErr := internal.ValidateContainerTagPolicyWithOptions(imageRefForArch, ctr.Tag, declaredDigest, suggestedTag, internal.LatestTagPolicy{AllowLatest: packageAllowLatestTag, ResolveLatest: packageResolveLatestTag}); policyErr != nil {
			internal.Errorln("Error:", policyErr)
			os.Exit(1)
		}
		ctr.Digest = inspectData.Digest
		ctrFile = filepath.Join(cf, ctr.Repository, ctr.Tag+".tar")
		if err := os.MkdirAll(filepath.Dir(ctrFile), 0o755); err != nil {
			fmt.Println("Error creating container image folder:", err)
			os.Exit(1)
		}
		srcPath := "docker://" + srcRef + ":" + ctr.Tag
		if ctr.Digest != "" {
			srcPath = "docker://" + srcRef + "@" + ctr.Digest
		}
		copyExec := exec.Command("skopeo", skopeoCopyPlatformArgs(srcPath, "docker-archive:"+ctrFile, targetOS, targetArch)...)
		internal.ConfigureCommand(copyExec)
		fmt.Println("Executing", copyExec.String())
		var copyOutput internal.SaveOutput
		copyExec.Stdout = &copyOutput
		copyExec.Stderr = &copyOutput
		if err := copyExec.Run(); err != nil {
			fmt.Println("Error running skopeo copy:", err, "details:", copyOutput.String())
			warnings = append(warnings, types.ComplianceWarning{
				Type:      types.ReferencedTypeContainerImage,
				Reference: imageRefForArch,
				Message:   fmt.Sprintf("Container image copy failed for %q: %v", imageRefForArch, err),
				Detail:    copyOutput.String(),
			})
			internal.Warnln("WARNING: continuing package creation without container", imageRefForArch)
			continue
		}
		containerList.Containers[idx] = ctr
	}
	return warnings, sourceRegistries
}

func packageHelmfile(helmfilePath string, stateValuesFiles []string, targetOS, targetArch string, registryRegexp []*regexp.Regexp, oci bool) (helmfilePackageResult, error) {
	return packageHelmfileWithNamespaces(helmfilePath, stateValuesFiles, nil, targetOS, targetArch, registryRegexp, oci)
}

func packageHelmfileWithNamespaces(helmfilePath string, stateValuesFiles []string, namespacesBytes []byte, targetOS, targetArch string, registryRegexp []*regexp.Regexp, oci bool) (helmfilePackageResult, error) {
	return packageHelmfileWithSigning(helmfilePath, stateValuesFiles, namespacesBytes, targetOS, targetArch, registryRegexp, oci, "", nil, nil)
}

func packageHelmfileWithSigning(helmfilePath string, stateValuesFiles []string, namespacesBytes []byte, targetOS, targetArch string, registryRegexp []*regexp.Regexp, oci bool, signatureAlgorithm string, keys *supplychain.SigningKeys, chartKodinfos []resolvedChartKodinfo) (helmfilePackageResult, error) {
	return packageHelmfileWithSigningOptions(helmfilePath, stateValuesFiles, namespacesBytes, targetOS, targetArch, registryRegexp, oci, signatureAlgorithm, keys, chartKodinfos, helmfilePackageOptions{})
}

func packageHelmfileWithSigningOptions(helmfilePath string, stateValuesFiles []string, namespacesBytes []byte, targetOS, targetArch string, registryRegexp []*regexp.Regexp, oci bool, signatureAlgorithm string, keys *supplychain.SigningKeys, chartKodinfos []resolvedChartKodinfo, options helmfilePackageOptions) (helmfilePackageResult, error) {
	result := helmfilePackageResult{}
	var err error
	if keys == nil {
		keys, err = supplychain.PrepareSigning(signatureAlgorithm)
		if err != nil {
			return result, err
		}
	}
	absHelmfile, err := filepath.Abs(helmfilePath)
	if err != nil {
		return result, fmt.Errorf("failed to resolve Helmfile path: %w", err)
	}
	useResolved, err := helmfileNeedsResolution(absHelmfile, options)
	if err != nil {
		return result, err
	}
	var input internal.HelmfileInput
	var originalBytes []byte
	var originalRelPath string
	var resolvedState *resolvedHelmfilePackage
	var listedReleases []helmfileListedRelease
	if useResolved {
		resolved, resolveErr := resolveHelmfileForPackaging(absHelmfile, options, stateValuesFiles)
		if resolveErr != nil {
			return result, resolveErr
		}
		resolvedState = &resolved
		input = resolved.Input
		originalBytes = resolved.FlattenedState
		originalRelPath = filepath.ToSlash(filepath.Join("helmfile", "resolved-helmfile.yaml"))
	} else {
		input, err = internal.ParseHelmfileInput(absHelmfile)
		if err != nil {
			return result, err
		}
		rawHelmfileBytes, rawReadErr := os.ReadFile(absHelmfile)
		if rawReadErr != nil {
			return result, rawReadErr
		}
		if len(stateValuesFiles) > 0 || strings.Contains(string(rawHelmfileBytes), "{{") {
			listedReleases, err = resolveHelmfileList(absHelmfile, stateValuesFiles)
			if err != nil {
				return result, err
			}
			if len(listedReleases) != len(input.Releases) {
				return result, fmt.Errorf("helmfile list returned %d releases but Helmfile input has %d", len(listedReleases), len(input.Releases))
			}
		}
		originalBytes = rawHelmfileBytes
		originalRelPath = filepath.ToSlash(filepath.Join("helmfile", "helmfile.yaml"))
	}
	packageName := sanitiseHelmfilePackageName(absHelmfile)
	packageVersion, err := helmfileContentVersion(absHelmfile, stateValuesFiles)
	if err != nil {
		return result, err
	}
	result.PackageName = packageName
	result.Version = packageVersion
	tempPath := filepath.Join(os.TempDir(), "kod-package-"+packageName+"-"+packageVersion)
	result.TempPath = tempPath
	if err := os.RemoveAll(tempPath); err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Join(tempPath, "helmfile"), 0o755); err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Join(tempPath, "charts"), 0o755); err != nil {
		return result, err
	}
	if err := os.WriteFile(filepath.Join(tempPath, originalRelPath), originalBytes, 0o644); err != nil {
		return result, err
	}
	if resolvedState != nil && len(resolvedState.SourceFiles) > 0 {
		for relPath, sourceBytes := range resolvedState.SourceFiles {
			dest := filepath.Join(tempPath, "helmfile", "source", filepath.FromSlash(relPath))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return result, err
			}
			if err := os.WriteFile(dest, sourceBytes, 0o644); err != nil {
				return result, err
			}
		}
	}

	helmfileDir := filepath.Dir(absHelmfile)
	cacheDir := filepath.Join(os.TempDir(), "kod-helmfile-chart-cache-"+packageName+"-"+packageVersion)
	if err := os.RemoveAll(cacheDir); err != nil {
		return result, err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return result, err
	}
	defer os.RemoveAll(cacheDir)

	chartCache := map[string]string{}
	resolvedRefs := map[string]string{}
	charts := []types.HelmfileChart{}
	allContainers := types.ContainerImageList{}
	releaseResults := make([]types.HelmfileRelease, 0, len(input.Releases))
	chartKodinfoIndex := make(map[string]int, len(chartKodinfos))
	for idx, ref := range chartKodinfos {
		key := ref.Name + "\x00" + ref.Version
		if _, dup := chartKodinfoIndex[key]; dup {
			return result, fmt.Errorf("duplicate helmfile.chartKodinfos reference for chart %s %s", ref.Name, ref.Version)
		}
		chartKodinfoIndex[key] = idx
	}
	matchedChartKodinfos := make([]bool, len(chartKodinfos))
	chartKodinfoValuesByKey := map[string][]string{}
	effectiveReleases := append([]internal.HelmfileReleaseInput(nil), input.Releases...)
	for releaseIndex := range effectiveReleases {
		if listedReleases == nil {
			continue
		}
		listed := listedReleases[releaseIndex]
		effectiveReleases[releaseIndex].Name = listed.Name
		effectiveReleases[releaseIndex].Namespace = listed.Namespace
		if listed.Chart != "" {
			effectiveReleases[releaseIndex].Chart = listed.Chart
		}
		if listed.Version != "" {
			effectiveReleases[releaseIndex].Version = listed.Version
		}
	}

	for releaseIndex, releaseInput := range effectiveReleases {
		resolveKey := strings.TrimSpace(releaseInput.Chart) + "@" + strings.TrimSpace(releaseInput.Version)
		chartKey := ""
		chartVersion := ""
		if cachedKey, ok := resolvedRefs[resolveKey]; ok {
			parts := strings.SplitN(cachedKey, "@", 2)
			chartKey = parts[0]
			if len(parts) == 2 {
				chartVersion = parts[1]
			}
		} else {
			chartFolder, err := resolveHelmfileChart(helmfileDir, input, releaseInput, releaseInput.Version, cacheDir)
			if err != nil {
				return result, fmt.Errorf("release %q: %w", releaseInput.Name, err)
			}
			if cached, ok := chartCache[chartFolder]; ok {
				parts := strings.SplitN(cached, "@", 2)
				chartKey = parts[0]
				if len(parts) == 2 {
					chartVersion = parts[1]
				}
			} else {
				chartDef := types.HelmChart{}
				chartYamlBytes, err := os.ReadFile(filepath.Join(chartFolder, "Chart.yaml"))
				if err != nil {
					return result, err
				}
				if err := yaml.Unmarshal(chartYamlBytes, &chartDef); err != nil {
					return result, err
				}
				chartKey = chartDef.Name + "-" + chartDef.Version
				chartVersion = chartDef.Version
				var matchedKodinfo *resolvedChartKodinfo
				if idx, ok := chartKodinfoIndex[chartDef.Name+"\x00"+chartDef.Version]; ok {
					matchedKodinfo = &chartKodinfos[idx]
					matchedChartKodinfos[idx] = true
					if digestErr := verifyHelmfileChartKodinfoDigest(helmfileDir, releaseInput.Chart, matchedKodinfo.Digest); digestErr != nil {
						return result, fmt.Errorf("release %q: %w", releaseInput.Name, digestErr)
					}
				}
				var chartKodinfoHints []string
				var chartKodinfoValuesAbs []string
				if matchedKodinfo != nil {
					chartKodinfoHints = matchedKodinfo.HintPaths
					relValues, absValues, valuesErr := materialiseChartKodinfoValues(tempPath, chartKey, matchedKodinfo.ValuePaths)
					if valuesErr != nil {
						return result, valuesErr
					}
					chartKodinfoValuesByKey[chartKey] = relValues
					chartKodinfoValuesAbs = absValues
				}
				chartResult := types.HelmChartProcessingResult{}
				chartTempRoot := filepath.Join(os.TempDir(), "kod-package-"+chartDef.Name+"-"+chartDef.Version)
				_ = os.RemoveAll(chartTempRoot)
				detectionFiles, detectionMaps, err := collectHelmfileDetectionValues(helmfileDir, effectiveReleases, releaseInput.Chart, releaseInput.Version)
				if err != nil {
					return result, err
				}
				detectionFiles = append(append([]string{}, chartKodinfoValuesAbs...), detectionFiles...)
				rootFolder, processedChartDef, err := internal.ProcessChartFolderWithOptions(nil, detectionFiles, detectionMaps, chartKodinfoHints, "", true, chartFolder, true, &chartResult)
				if err != nil {
					return result, fmt.Errorf("failed processing chart for release %q: %w", releaseInput.Name, err)
				}
				if processedChartDef.Name != "" {
					chartKey = processedChartDef.Name + "-" + processedChartDef.Version
					chartVersion = processedChartDef.Version
				}
				if _, statErr := os.Stat(filepath.Join(rootFolder, "charts", chartKey, "Chart.yaml")); statErr != nil {
					return result, fmt.Errorf("packaged chart %q missing from %s: %w", chartKey, rootFolder, statErr)
				}
				entries, err := os.ReadDir(filepath.Join(rootFolder, "charts"))
				if err != nil {
					return result, err
				}
				for _, entry := range entries {
					src := filepath.Join(rootFolder, "charts", entry.Name())
					dst := filepath.Join(tempPath, "charts", entry.Name())
					if entry.IsDir() {
						if err := internal.CopyDirectoryTree(src, dst); err != nil {
							return result, err
						}
					} else {
						data, err := os.ReadFile(src)
						if err != nil {
							return result, err
						}
						if err := os.WriteFile(dst, data, 0o644); err != nil {
							return result, err
						}
					}
				}
				_ = os.RemoveAll(rootFolder)
				internal.PopulateContainerList(&allContainers, &chartResult)
				chartCache[chartFolder] = chartKey + "@" + chartVersion
				charts = append(charts, types.HelmfileChart{Key: chartKey, Name: processedChartDef.Name, Version: processedChartDef.Version})
			}
			resolvedRefs[resolveKey] = chartKey + "@" + chartVersion
		}
		release := types.HelmfileRelease{
			Name:            strings.TrimSpace(releaseInput.Name),
			Namespace:       strings.TrimSpace(releaseInput.Namespace),
			CreateNamespace: releaseInput.CreateNamespace,
			ChartKey:        chartKey,
			ChartRef:        strings.TrimSpace(releaseInput.Chart),
			ChartVersion:    chartVersion,
		}
		values, err := materialiseHelmfileReleaseValues(tempPath, helmfileDir, release, releaseIndex, releaseInput)
		if err != nil {
			return result, err
		}
		if defaults := chartKodinfoValuesByKey[chartKey]; len(defaults) > 0 {
			values = append(append([]string{}, defaults...), values...)
		}
		release.Values = values
		releaseResults = append(releaseResults, release)
	}

	for idx, matched := range matchedChartKodinfos {
		if !matched {
			return result, fmt.Errorf("helmfile.chartKodinfos[%d] (%s %s) does not match any packaged chart in the Helmfile", idx, chartKodinfos[idx].Name, chartKodinfos[idx].Version)
		}
	}

	hideMatchedRegistriesInContainers(allContainers.Containers, registryRegexp)
	if err := rewriteHintsFilesForHiddenRegistries(filepath.Join(tempPath, "charts"), registryRegexp); err != nil {
		return result, fmt.Errorf("error rewriting hints files for hidden registries: %w", err)
	}
	for _, versionWarning := range internal.DetectContainerVersionWarnings(allContainers.Containers) {
		fmt.Println(versionWarning.Message())
	}
	warnings, sourceRegistries := fetchHelmfileContainers(tempPath, &allContainers, targetOS, targetArch, registryRegexp)
	finalContainers, skippedContainers, finaliseErr := finaliseContainerDigestsWithOptions(tempPath, allContainers.Containers, sourceRegistries, targetOS, targetArch, ContainerDigestOptions{WarnOnly: packageWrongArchWarnOnly, AllowLatest: packageAllowLatestTag, ResolveLatest: packageResolveLatestTag}, filepath.Join(tempPath, "charts"), "", nil)
	if finaliseErr != nil {
		return result, finaliseErr
	}
	allContainers.Containers = finalContainers
	allContainers.Containers = internal.DeduplicateContainerImages(allContainers.Containers)
	if err := internal.SynchroniseHintsWithContainers(filepath.Join(tempPath, "charts"), allContainers.Containers); err != nil {
		return result, fmt.Errorf("error synchronising hints files with packaged containers: %w", err)
	}

	var sanitiseMap map[string]string
	if packageSanitise {
		sanitiseMap = buildSanitiseRegistryMap(collectSanitiseRegistries(allContainers.Containers, skippedContainers))
		allContainers.Containers = neutraliseContainerRegistries(allContainers.Containers, sanitiseMap)
		skippedContainers = neutraliseSkippedRegistries(skippedContainers, sanitiseMap)
	}

	helmfileMeta := &types.HelmfilePackage{
		File:        originalRelPath,
		Environment: options.Environment,
		Selectors:   append([]string(nil), options.Selector...),
		Charts:      charts,
		Releases:    releaseResults,
	}
	if resolvedState != nil {
		helmfileMeta.Environment = resolvedState.Environment
	}
	deployEntries := make([]types.DeployListEntry, 0, len(releaseResults))
	for _, release := range releaseResults {
		deployEntries = append(deployEntries, types.DeployListEntry{
			Name:      release.Name,
			Namespace: release.Namespace,
			Chart:     release.ChartKey,
			Version:   release.ChartVersion,
		})
	}
	pkgDef := types.Package{
		Format:             types.KodpkgFormat,
		FormatVersion:      types.KodpkgFormatVersion,
		Arch:               targetArch,
		Type:               "helmfile",
		Name:               packageName,
		Version:            packageVersion,
		Sources:            []string{filepath.Base(absHelmfile)},
		Containers:         allContainers.Containers,
		SkippedContainers:  skippedContainers,
		Helmfile:           helmfileMeta,
		Deploy:             &types.DeploySpec{List: deployEntries},
		SignatureAlgorithm: keys.Scheme,
	}
	if err := internal.ValidatePackageMetadata(&pkgDef); err != nil {
		return result, err
	}
	if err := internal.ValidateHelmfilePackageFiles(tempPath, &pkgDef); err != nil {
		return result, err
	}
	pkgBytes, err := yaml.Marshal(pkgDef)
	if err != nil {
		return result, err
	}
	if err := os.WriteFile(filepath.Join(tempPath, "kod-package.yaml"), pkgBytes, 0o644); err != nil {
		return result, err
	}
	warnBytes, err := yaml.Marshal(newComplianceReport(time.Now().Format(time.RFC3339), warnings))
	if err != nil {
		return result, err
	}
	warnPath := filepath.Join(tempPath, "kod-compliance-report.yaml")
	if err := os.WriteFile(warnPath, warnBytes, 0o644); err != nil {
		return result, err
	}
	if len(namespacesBytes) > 0 {
		if err := os.WriteFile(filepath.Join(tempPath, types.KodNamespacesFileName), namespacesBytes, 0o644); err != nil {
			return result, fmt.Errorf("error writing embedded namespaces file: %w", err)
		}
	}
	if err := internal.DereferenceSymlinks(tempPath); err != nil {
		return result, fmt.Errorf("error materialising package symlinks: %w", err)
	}
	if packageSanitise {
		if err := applySanitiseToPackage(tempPath, sanitiseMap); err != nil {
			return result, fmt.Errorf("error sanitising package registries: %w", err)
		}
		internal.Infoln(fmt.Sprintf("Sanitised %d container registry name(s) in the package.", len(sanitiseMap)))
	}
	sbomComponents := sbomComponentsForHelmfileCharts(charts)
	sbomComponents = append(sbomComponents, sbomComponentsForContainers(pkgDef.Containers)...)
	sbomPath, sbomBytes, err := writePackageSBOM(tempPath, packageName, packageVersion, "helmfile", targetOS+"-"+targetArch, "package", keys.Scheme, sbomComponents, []string{"supplier", "licence"})
	if err != nil {
		return result, fmt.Errorf("error writing SBOM: %w", err)
	}
	if _, err := supplychain.WriteSumfile(tempPath); err != nil {
		return result, fmt.Errorf("error writing package sumfile: %w", err)
	}

	firstFolder := "kod-" + packageName + "-" + packageVersion
	if len(options.Selector) > 0 {
		firstFolder += "-sel-" + helmfileSelectorHash(options.Selector)
	}
	packagePath := internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), firstFolder+".kodpkg"), targetOS, targetArch)
	if err := createPackageArchive(context.Background(), tempPath, packagePath, firstFolder); err != nil {
		return result, fmt.Errorf("error writing package archive: %w", err)
	}
	fmt.Println("Package archive created with external tar:", packagePath)
	if err := signPackageArtifacts(packagePath, sbomPath, sbomBytes, keys); err != nil {
		return result, fmt.Errorf("error signing package: %w", err)
	}
	if oci {
		if _, err := createSignedOCIWrapper(packagePath, strings.TrimSuffix(packagePath, ".kodpkg")+".kodoci", targetArch, keys, sbomPath, sbomBytes); err != nil {
			return result, fmt.Errorf("error creating OCI wrapper: %w", err)
		}
	}
	result.PackagePath = packagePath
	result.Charts = charts
	result.Releases = releaseResults
	if len(warnings) > 0 {
		internal.Warnln("WARNING: Kod package archive was created with compliance warnings. See this file for details:", warnPath)
	}
	internal.Successln("Package written to", packagePath)
	if packageCleanup {
		cleanupTempPaths([]string{tempPath})
	}
	return result, nil
}
