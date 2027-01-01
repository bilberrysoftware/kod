/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kod/internal"
	"kod/types"

	"gopkg.in/yaml.v3"
)

type helmfileChartHints struct {
	Chart  types.HelmfileChart
	Hints  types.HintsFile
	Values map[string]interface{}
}

func loadHelmfileChartHints(tmpFolder string, kodPackage types.Package) ([]helmfileChartHints, error) {
	if kodPackage.Helmfile == nil {
		return nil, fmt.Errorf("helmfile package is missing helmfile metadata")
	}
	charts := make([]helmfileChartHints, 0, len(kodPackage.Helmfile.Charts))
	for _, chart := range kodPackage.Helmfile.Charts {
		hintsPath := filepath.Join(tmpFolder, "charts", chart.Key+"-hints.yaml")
		data, err := os.ReadFile(hintsPath)
		if err != nil {
			return nil, fmt.Errorf("error reading hints file for chart %q: %w", chart.Key, err)
		}
		hints := types.HintsFile{}
		if err := yaml.Unmarshal(data, &hints); err != nil {
			return nil, fmt.Errorf("error parsing hints file for chart %q: %w", chart.Key, err)
		}
		internal.NormaliseHintsMetadata(&hints)
		if err := internal.ValidateHintsMetadata(&hints); err != nil {
			return nil, err
		}
		charts = append(charts, helmfileChartHints{Chart: chart, Hints: hints})
	}
	return charts, nil
}

// splitHelmfileHints distributes updated aggregate hints back to each chart
// in the same order that loadPackageAndHints appended them.
func splitHelmfileHints(tmpFolder string, kodPackage types.Package, combined types.HintsFile) ([]helmfileChartHints, error) {
	charts, err := loadHelmfileChartHints(tmpFolder, kodPackage)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, chart := range charts {
		total += len(chart.Hints.Images)
	}
	if total != len(combined.Images) {
		return nil, fmt.Errorf("helmfile aggregate hints count %d does not match chart hints count %d", len(combined.Images), total)
	}
	offset := 0
	for idx := range charts {
		count := len(charts[idx].Hints.Images)
		charts[idx].Hints.Images = append([]types.ContainerImageHint(nil), combined.Images[offset:offset+count]...)
		offset += count
	}
	return charts, nil
}

func writeHelmfileChartValuesFromHints(tmpFolder string, charts []helmfileChartHints, containerFileMap, fallbackTagPaths map[string]string, additionalImagePullSecrets []string, noDigests bool) (map[string]string, map[string]map[string]interface{}, error) {
	return writeHelmfileChartValuesFromHintsTo(tmpFolder, charts, containerFileMap, fallbackTagPaths, additionalImagePullSecrets, noDigests, os.Stdout)
}

func writeHelmfileChartValuesFromHintsTo(tmpFolder string, charts []helmfileChartHints, containerFileMap, fallbackTagPaths map[string]string, additionalImagePullSecrets []string, noDigests bool, warnings io.Writer) (map[string]string, map[string]map[string]interface{}, error) {
	files := map[string]string{}
	valuesByChart := map[string]map[string]interface{}{}
	for _, chart := range charts {
		valuesFile := generateDeploymentValuesTo(chart.Hints, containerFileMap, fallbackTagPaths, additionalImagePullSecrets, noDigests, warnings)
		valuesPath := filepath.Join(tmpFolder, "charts", chart.Chart.Key+"-values.yaml")
		if err := writeValuesFile(valuesPath, valuesFile); err != nil {
			return nil, nil, fmt.Errorf("error writing values file for chart %q: %w", chart.Chart.Key, err)
		}
		files[chart.Chart.Key] = valuesPath
		valuesByChart[chart.Chart.Key] = valuesFile
	}
	return files, valuesByChart, nil
}

func writeHelmfileChartValuesFromMapping(tmpFolder string, charts []helmfileChartHints, valuesDoc map[string]interface{}, additionalImagePullSecrets []string) (map[string]string, error) {
	rawCharts, ok := valuesDoc["charts"]
	if !ok {
		return nil, fmt.Errorf("helmfile .kodapp kod-values.yaml is missing charts mapping")
	}
	chartValues, ok := rawCharts.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("helmfile .kodapp kod-values.yaml charts entry is not a mapping")
	}
	files := map[string]string{}
	for _, chart := range charts {
		raw, ok := chartValues[chart.Chart.Key]
		if !ok {
			return nil, fmt.Errorf("helmfile .kodapp kod-values.yaml is missing values for chart %q", chart.Chart.Key)
		}
		valuesMap, ok := raw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("helmfile .kodapp values for chart %q are not a mapping", chart.Chart.Key)
		}
		copied := map[string]interface{}{}
		for k, v := range valuesMap {
			copied[k] = v
		}
		applyPullSecretOverrides(copied, chart.Hints, additionalImagePullSecrets)
		valuesPath := filepath.Join(tmpFolder, "charts", chart.Chart.Key+"-values.yaml")
		if err := writeValuesFile(valuesPath, copied); err != nil {
			return nil, fmt.Errorf("error writing values file for chart %q: %w", chart.Chart.Key, err)
		}
		files[chart.Chart.Key] = valuesPath
	}
	return files, nil
}

func writeOfflineHelmfile(tmpFolder string, kodPackage types.Package, generatedValues map[string]string) (string, error) {
	return writeOfflineHelmfileWithChartRefs(tmpFolder, kodPackage, generatedValues, nil)
}

func writeOfflineHelmfileWithChartRefs(tmpFolder string, kodPackage types.Package, generatedValues map[string]string, chartRefs map[string]types.KodOCiChart) (string, error) {
	if kodPackage.Helmfile == nil {
		return "", fmt.Errorf("helmfile package is missing helmfile metadata")
	}
	if kodPackage.Deploy == nil || len(kodPackage.Deploy.List) == 0 {
		return "", fmt.Errorf("helmfile package is missing deploy.list")
	}
	helmfilePath := filepath.Join(tmpFolder, filepath.FromSlash(kodPackage.Helmfile.File))
	originalBytes, err := os.ReadFile(helmfilePath)
	if err != nil {
		return "", fmt.Errorf("preserved Helmfile %q cannot be read: %w", kodPackage.Helmfile.File, err)
	}
	raw := map[string]interface{}{}
	if err := yaml.Unmarshal(originalBytes, &raw); err != nil {
		return "", fmt.Errorf("failed parsing preserved Helmfile: %w", err)
	}
	rawReleases, ok := raw["releases"].([]interface{})
	if !ok {
		return "", fmt.Errorf("preserved Helmfile has no releases list")
	}
	if len(rawReleases) != len(kodPackage.Deploy.List) || len(rawReleases) != len(kodPackage.Helmfile.Releases) {
		return "", fmt.Errorf("preserved Helmfile releases count %d does not match deploy.list %d / helmfile.releases %d", len(rawReleases), len(kodPackage.Deploy.List), len(kodPackage.Helmfile.Releases))
	}
	// Remote repository definitions are chart-resolution inputs; local packaged
	// chart paths replace them for offline execution. All other Helmfile fields
	// (needs, conditions, labels, namespaces, ordering) are preserved verbatim.
	delete(raw, "repositories")
	for idx, rawEntry := range rawReleases {
		releaseMap, ok := rawEntry.(map[string]interface{})
		if !ok {
			return "", fmt.Errorf("preserved Helmfile release %d is not a mapping", idx+1)
		}
		entry := kodPackage.Deploy.List[idx]
		metaRelease := kodPackage.Helmfile.Releases[idx]
		if rawName, ok := releaseMap["name"].(string); ok && strings.TrimSpace(rawName) != "" && rawName != entry.Name {
			return "", fmt.Errorf("preserved Helmfile release %d name %q does not match deploy.list entry %q", idx+1, rawName, entry.Name)
		}
		if metaRelease.Name != entry.Name || metaRelease.ChartKey != entry.Chart || metaRelease.ChartVersion != entry.Version || metaRelease.Namespace != entry.Namespace {
			return "", fmt.Errorf("deploy.list entry %q does not match preserved Helmfile release record", entry.Name)
		}
		if chartRef, ok := chartRefs[entry.Chart]; ok {
			if strings.TrimSpace(chartRef.Ref) == "" || strings.TrimSpace(chartRef.Version) == "" {
				return "", fmt.Errorf("stored OCI chart reference for chart %q is incomplete", entry.Chart)
			}
			releaseMap["chart"] = chartRef.Ref
			releaseMap["version"] = chartRef.Version
		} else {
			chartPath := filepath.Join(tmpFolder, "charts", entry.Chart)
			if _, err := os.Stat(filepath.Join(chartPath, "Chart.yaml")); err != nil {
				return "", fmt.Errorf("packaged chart %q for release %q is missing: %w", entry.Chart, entry.Name, err)
			}
			releaseMap["chart"] = chartPath
		}
		values := make([]string, 0, len(metaRelease.Values)+1)
		for _, relValue := range metaRelease.Values {
			values = append(values, filepath.Join(tmpFolder, filepath.FromSlash(relValue)))
		}
		if generated, ok := generatedValues[entry.Chart]; ok {
			values = append(values, generated)
		}
		if len(values) > 0 {
			releaseMap["values"] = values
		} else {
			delete(releaseMap, "values")
		}
		rawReleases[idx] = releaseMap
	}
	raw["releases"] = rawReleases
	statePath := filepath.Join(tmpFolder, "helmfile", "deploy-helmfile.yaml")
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return "", err
	}
	data, err := yaml.Marshal(raw)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(statePath, data, 0o644); err != nil {
		return "", err
	}
	return statePath, nil
}

func runHelmfileSync(statePath string, deployValuesFiles []string) error {
	args := []string{"sync", "--file", statePath, "--skip-deps", "--skip-refresh", "--concurrency", "1"}
	if activeHelm4 {
		args = append(args, "--helm-binary", helmBinary())
	}
	if helmWait {
		args = append(args, "--wait")
	}
	for _, valuesFile := range deployValuesFiles {
		args = append(args, "--state-values-file", valuesFile)
	}
	if helmWait {
		fmt.Println("Waiting for Helmfile releases and Kubernetes resources to become ready (helmfile sync --wait) ...")
	}
	cmd := exec.Command("helmfile", args...)
	fmt.Println("Executing", cmd.String())
	var output internal.SaveOutput
	output.Prefix = internal.DecoratedEmojiPrefix("  ", "🌐", " ")
	var stderr bytes.Buffer
	cmd.Stdin = os.Stdin
	cmd.Stdout = &output
	cmd.Stderr = &stderr
	internal.ConfigureCommand(cmd)
	if err := cmd.Run(); err != nil {
		return internal.WrapCIError(fmt.Errorf("helmfile sync failed: %v: %s", err, strings.TrimSpace(output.String()+" "+stderr.String())), "preconfigure Helmfile/Helm repository credentials and KUBECONFIG before running with --ci")
	}
	return nil
}

func createHelmfileNamespacesAndSecrets(kodPackage types.Package, secretNames []string) error {
	if kodPackage.Helmfile == nil || len(secretNames) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	for _, release := range kodPackage.Helmfile.Releases {
		namespace := strings.TrimSpace(release.Namespace)
		if namespace == "" {
			namespace = "default"
		}
		if _, exists := seen[namespace]; exists {
			continue
		}
		seen[namespace] = struct{}{}
		if exists, err := internal.NamespaceExists(namespace); err != nil || !exists {
			createCmd := exec.Command("kubectl", "create", "namespace", namespace)
			internal.ConfigureCommand(createCmd)
			if output, createErr := createCmd.CombinedOutput(); createErr != nil && !strings.Contains(string(output), "AlreadyExists") {
				return fmt.Errorf("failed creating namespace %q for helmfile release: %v: %s", namespace, createErr, strings.TrimSpace(string(output)))
			}
		}
		if err := internal.CreateSecretFromDockerJsonInHomeLocation(namespace, secretNames[0]); err != nil {
			return err
		}
	}
	return nil
}

func validateHelmfileDeployFlags(namespaceChanged bool, deploymentName string) error {
	if namespaceChanged {
		return fmt.Errorf("-n/--namespace cannot be used with a Helmfile package; release namespaces come from the Helmfile or a Helmfile overrides file (-f)")
	}
	if strings.TrimSpace(deploymentName) != "" {
		return fmt.Errorf("-d/--deployment cannot be used with a Helmfile package; release names come from the Helmfile or a Helmfile overrides file (-f)")
	}
	return nil
}
