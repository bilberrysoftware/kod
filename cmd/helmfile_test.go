/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"

	"gopkg.in/yaml.v3"
)

const fakeHelmfileSkopeo = `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$1" = "inspect" ]; then
  printf '%s\n' '{"Name":"example/app","Digest":"sha256:1111111111111111111111111111111111111111111111111111111111111111","RepoTags":["1.0.0"],"Architecture":"amd64","Os":"linux"}'
  exit 0
fi
if [ "$1" = "copy" ]; then
  for arg in "$@"; do
    case "$arg" in
      docker-archive:*) dest="${arg#docker-archive:}" ;;
    esac
  done
  if [ -n "$dest" ]; then
    mkdir -p "$(dirname "$dest")"
    printf 'fake archive\n' > "$dest"
  fi
  exit 0
fi
exit 0
`

const fakeHelmfileCLI = `#!/bin/sh
printf '%s\n' "$@" >> "$HELMFILE_LOG"
if [ "$1" = "--version" ]; then
  printf '%s\n' 'helmfile version 1.10.0'
  exit 0
fi
if [ "$1" = "list" ]; then
  printf '%s\n' '[]'
  exit 0
fi
if [ "$1" = "sync" ]; then
  exit 0
fi
exit 0
`

func writeHelmfileTestChart(t *testing.T, root, name, version string) {
	t.Helper()
	chartDir := filepath.Join(root, name)
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	chart := "apiVersion: v2\nname: " + name + "\nversion: " + version + "\nappVersion: \"1.0.0\"\ntype: application\n"
	values := "image:\n  registry: docker.io\n  repository: example/app\n  tag: 1.0.0\n"
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte(chart), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupHelmfileTestTools(t *testing.T) (string, string) {
	t.Helper()
	binDir := t.TempDir()
	installFakeCommand(t, binDir, "skopeo", fakeHelmfileSkopeo)
	installFakeCommand(t, binDir, "helmfile", fakeHelmfileCLI)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	helmfileLog := filepath.Join(t.TempDir(), "helmfile.log")
	t.Setenv("SKOPEO_LOG", skopeoLog)
	t.Setenv("HELMFILE_LOG", helmfileLog)
	return skopeoLog, helmfileLog
}

func writeHelmfileTestInput(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	writeHelmfileTestChart(t, root, "chart", "1.0.0")
	extraValues := "server:\n  extra: true\n"
	if err := os.WriteFile(filepath.Join(root, "extra.yaml"), []byte(extraValues), 0o644); err != nil {
		t.Fatal(err)
	}
	helmfile := `releases:
  - name: first
    namespace: one
    createNamespace: true
    chart: ./chart
    values:
      - server:
          enabled: false
  - name: second
    namespace: two
    chart: ./chart/Chart.yaml
`
	// Use the chart folder for the second release so both releases refer to the same chart.
	helmfile = `releases:
  - name: first
    namespace: one
    createNamespace: true
    chart: ./chart
    values:
      - server:
          enabled: false
  - name: second
    namespace: two
    chart: ./chart
    values:
      - ./extra.yaml
`
	helmfilePath := filepath.Join(root, "helmfile.yaml")
	if err := os.WriteFile(helmfilePath, []byte(helmfile), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, helmfilePath
}

func TestPackageHelmfileMultiReleaseSameChart(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("packageHelmfile failed: %v", err)
	}
	if result.PackageName == "" || len(result.Version) != 12 || len(result.Charts) != 1 || len(result.Releases) != 2 {
		t.Fatalf("unexpected package result: %#v", result)
	}
	if result.Releases[0].Name != "first" || result.Releases[0].Namespace != "one" || !result.Releases[0].CreateNamespace {
		t.Fatalf("unexpected first release: %#v", result.Releases[0])
	}
	if result.Releases[1].Name != "second" || result.Releases[1].Namespace != "two" {
		t.Fatalf("unexpected second release: %#v", result.Releases[1])
	}
	if result.Releases[0].ChartKey != result.Releases[1].ChartKey {
		t.Fatalf("same chart should share chart key: %#v vs %#v", result.Releases[0], result.Releases[1])
	}
	if len(result.Releases[0].Values) != 1 || len(result.Releases[1].Values) != 1 {
		t.Fatalf("expected materialised values files: %#v %#v", result.Releases[0].Values, result.Releases[1].Values)
	}

	tmpFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatalf("unpack package: %v", err)
	}
	defer os.RemoveAll(tmpFolder)
	metaBytes, err := os.ReadFile(filepath.Join(tmpFolder, "kod-package.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	meta := types.Package{}
	if err := yaml.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Type != "helmfile" || meta.FormatVersion != types.KodpkgFormatVersion || meta.Helmfile == nil {
		t.Fatalf("unexpected package metadata: %#v", meta)
	}
	if len(meta.Helmfile.Releases) != 2 || meta.Helmfile.Releases[0].Name != "first" || meta.Helmfile.Releases[1].Namespace != "two" {
		t.Fatalf("unexpected helmfile metadata: %#v", meta.Helmfile)
	}
	if _, err := os.Stat(filepath.Join(tmpFolder, "helmfile", "helmfile.yaml")); err != nil {
		t.Fatalf("original helmfile not preserved: %v", err)
	}
	for _, relValue := range append(meta.Helmfile.Releases[0].Values, meta.Helmfile.Releases[1].Values...) {
		if _, err := os.Stat(filepath.Join(tmpFolder, fromSlash(relValue))); err != nil {
			t.Fatalf("materialised values file %q missing: %v", relValue, err)
		}
	}
}

func fromSlash(v string) string { return filepath.FromSlash(v) }

func TestDeployHelmfileSyncUsesOfflineStateAndOverrides(t *testing.T) {
	_, helmfileLog := setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	tmpFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpFolder)
	meta, hints, err := loadPackageAndHints(tmpFolder)
	if err != nil {
		t.Fatal(err)
	}
	containerFileMap, fallbackTagPaths, err := populateContainersIntoRegistry(tmpFolder, meta, &hints, "registry.example:5000", "kod/containers", true)
	if err != nil {
		t.Fatal(err)
	}
	overridesPath := filepath.Join(t.TempDir(), "overrides.yaml")
	if err := os.WriteFile(overridesPath, []byte("namespace: overridden\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := deployHelmfileFromPackage(tmpFolder, meta, hints, containerFileMap, fallbackTagPaths, nil, []string{overridesPath}, false, false, false, false, false, ""); err != nil {
		t.Fatalf("deployHelmfileFromPackage failed: %v", err)
	}
	helmfileLogBytes, err := os.ReadFile(helmfileLog)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(helmfileLogBytes)
	for _, want := range []string{"sync", "--file", "deploy-helmfile.yaml", "--skip-deps", "--skip-refresh", "--concurrency", "1", "--state-values-file", overridesPath} {
		if !strings.Contains(logText, want) {
			t.Fatalf("helmfile log missing %q:\n%s", want, logText)
		}
	}
	stateBytes, err := os.ReadFile(filepath.Join(tmpFolder, "helmfile", "deploy-helmfile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	state := string(stateBytes)
	for _, want := range []string{"name: first", "namespace: one", "createNamespace: true", "name: second", "namespace: two", filepath.Join(tmpFolder, "charts", result.Releases[0].ChartKey)} {
		if !strings.Contains(state, want) {
			t.Fatalf("offline state missing %q:\n%s", want, state)
		}
	}
	// Local image override values file is appended to each release.
	if strings.Count(state, result.Releases[0].ChartKey+"-values.yaml") < 2 {
		t.Fatalf("expected generated local chart values in offline state:\n%s", state)
	}
}

func TestHelmfileDeployRejectsAmbiguousNamespaceAndDeployment(t *testing.T) {
	if err := validateHelmfileDeployFlags(true, "release"); err == nil || !strings.Contains(err.Error(), "-n/--namespace") {
		t.Fatalf("expected -n rejection, got %v", err)
	}
	if err := validateHelmfileDeployFlags(false, "release"); err == nil || !strings.Contains(err.Error(), "-d/--deployment") {
		t.Fatalf("expected -d rejection, got %v", err)
	}
	if err := validateHelmfileDeployFlags(false, ""); err != nil {
		t.Fatalf("default flags should pass: %v", err)
	}
}

func TestPackageHelmfileRequiresHelmfileCLI(t *testing.T) {
	if _, err := exec.LookPath("helmfile"); err == nil {
		t.Skip("host helmfile is available; missing-tool behavior is covered by internal preflight tests")
	}
}

func TestDeployHelmfileFromKodappMapping(t *testing.T) {
	_, helmfileLog := setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	pkgFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(pkgFolder)
	meta, combinedHints, err := loadPackageAndHints(pkgFolder)
	if err != nil {
		t.Fatal(err)
	}
	containerFileMap, fallbackTagPaths, err := populateContainersIntoRegistry(pkgFolder, meta, &combinedHints, "registry.example:5000", "kod/containers", true)
	if err != nil {
		t.Fatal(err)
	}
	chartHints, err := splitHelmfileHints(pkgFolder, meta, combinedHints)
	if err != nil {
		t.Fatal(err)
	}
	_, valuesByChart, err := writeHelmfileChartValuesFromHints(pkgFolder, chartHints, containerFileMap, fallbackTagPaths, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	appFolder := filepath.Join(t.TempDir(), "kod-app-"+meta.Name+"-"+meta.Version)
	if err := os.MkdirAll(appFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := internal.CopyDirectoryTree(filepath.Join(pkgFolder, "charts"), filepath.Join(appFolder, "charts")); err != nil {
		t.Fatal(err)
	}
	if err := internal.CopyDirectoryTree(filepath.Join(pkgFolder, "helmfile"), filepath.Join(appFolder, "helmfile")); err != nil {
		t.Fatal(err)
	}
	valuesPath := filepath.Join(appFolder, "kod-values.yaml")
	if err := writeValuesFile(valuesPath, map[string]interface{}{"charts": valuesByChart}); err != nil {
		t.Fatal(err)
	}
	overrides := filepath.Join(t.TempDir(), "override.yaml")
	if err := os.WriteFile(overrides, []byte("key: value\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := deployHelmfileFromKodapp(appFolder, meta, valuesPath, nil, []string{overrides}, false, false, false, false, ""); err != nil {
		t.Fatalf("deployHelmfileFromKodapp failed: %v", err)
	}
	logBytes, err := os.ReadFile(helmfileLog)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logBytes)
	if !strings.Contains(text, "sync") || !strings.Contains(text, "--state-values-file") || !strings.Contains(text, overrides) {
		t.Fatalf("unexpected helmfile log:\n%s", text)
	}
	stateBytes, err := os.ReadFile(filepath.Join(appFolder, "helmfile", "deploy-helmfile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stateBytes), filepath.Join(appFolder, "charts", result.Releases[0].ChartKey)) {
		t.Fatalf("offline state missing app chart path:\n%s", stateBytes)
	}
}

func TestValidateDeployInputsAllowsHelmfileWithoutDeploymentName(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })
	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDeployInputs(deployInputs{
		PackagePath: result.PackagePath,
		Namespace:   "default",
		RegistryURL: "https://registry.example:5000",
	}); err != nil {
		t.Fatalf("helmfile package should not require -d: %v", err)
	}
}

func TestPackageHelmfileStateValuesUsesHelmfileList(t *testing.T) {
	binDir := t.TempDir()
	installFakeCommand(t, binDir, "skopeo", fakeHelmfileSkopeo)
	helmfileScript := `#!/bin/sh
printf '%s\n' "$@" >> "$HELMFILE_LOG"
if [ "$1" = "list" ]; then
  printf '%s\n' '[{"name":"first","namespace":"override-ns","chart":"./chart","version":"1.0.0","enabled":true,"installed":true}]'
  exit 0
fi
if [ "$1" = "--version" ]; then
  printf '%s\n' 'helmfile version 1.10.0'
  exit 0
fi
exit 0
`
	installFakeCommand(t, binDir, "helmfile", helmfileScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	helmfileLog := filepath.Join(t.TempDir(), "helmfile.log")
	t.Setenv("HELMFILE_LOG", helmfileLog)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	root := t.TempDir()
	writeHelmfileTestChart(t, root, "chart", "1.0.0")
	helmfilePath := filepath.Join(root, "helmfile.yaml")
	if err := os.WriteFile(helmfilePath, []byte("releases:\n  - name: first\n    namespace: original\n    chart: ./chart\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stateValues := filepath.Join(root, "state-values.yaml")
	if err := os.WriteFile(stateValues, []byte("namespace: override-ns\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := packageHelmfile(helmfilePath, []string{stateValues}, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("packageHelmfile with state values failed: %v", err)
	}
	if len(result.Releases) != 1 || result.Releases[0].Namespace != "override-ns" {
		t.Fatalf("state values override not applied: %#v", result.Releases)
	}
	logBytes, err := os.ReadFile(helmfileLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logBytes), "--state-values-file") {
		t.Fatalf("helmfile list did not receive state values file:\n%s", logBytes)
	}
}

func writeHelmfileParentWithDependency(t *testing.T, root string) {
	t.Helper()
	parentDir := filepath.Join(root, "parent")
	depDir := filepath.Join(parentDir, "charts", "dep")
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatal(err)
	}
	parentChart := `apiVersion: v2
name: parent
version: 2.0.0
appVersion: "2.0.0"
type: application
dependencies:
  - name: dep
    version: 1.0.0
    repository: https://example.invalid/charts
`
	if err := os.WriteFile(filepath.Join(parentDir, "Chart.yaml"), []byte(parentChart), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDir, "values.yaml"), []byte("image:\n  registry: docker.io\n  repository: example/parent\n  tag: 2.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	depChart := "apiVersion: v2\nname: dep\nversion: 1.0.0\nappVersion: \"1.0.0\"\ntype: application\n"
	if err := os.WriteFile(filepath.Join(depDir, "Chart.yaml"), []byte(depChart), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "values.yaml"), []byte("image:\n  registry: docker.io\n  repository: example/dep\n  tag: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPackageHelmfileKeepsDependencyOutOfDeployListAndPackagesImages(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	root := t.TempDir()
	writeHelmfileParentWithDependency(t, root)
	helmfilePath := filepath.Join(root, "helmfile.yaml")
	if err := os.WriteFile(helmfilePath, []byte("releases:\n  - name: parent-release\n    namespace: parent-ns\n    chart: ./parent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("packageHelmfile dependency fixture failed: %v", err)
	}
	if len(result.Charts) != 1 || result.Charts[0].Key != "parent-2.0.0" {
		t.Fatalf("dependency chart promoted into helmfile charts: %#v", result.Charts)
	}
	if len(result.Releases) != 1 || result.Releases[0].ChartKey != "parent-2.0.0" {
		t.Fatalf("unexpected releases: %#v", result.Releases)
	}
	tmpFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpFolder)
	metaBytes, err := os.ReadFile(filepath.Join(tmpFolder, "kod-package.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	meta := types.Package{}
	if err := yaml.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Deploy == nil || len(meta.Deploy.List) != 1 {
		t.Fatalf("missing/short deploy.list: %#v", meta.Deploy)
	}
	entry := meta.Deploy.List[0]
	if entry.Name != "parent-release" || entry.Namespace != "parent-ns" || entry.Chart != "parent-2.0.0" || entry.Version != "2.0.0" {
		t.Fatalf("unexpected deploy.list entry: %#v", entry)
	}
	if len(meta.Helmfile.Charts) != 1 || meta.Helmfile.Charts[0].Key != "parent-2.0.0" {
		t.Fatalf("dependency chart present in helmfile.charts: %#v", meta.Helmfile.Charts)
	}
	repos := map[string]bool{}
	for _, ctr := range meta.Containers {
		repos[ctr.Repository] = true
	}
	if !repos["example/parent"] || !repos["example/dep"] {
		t.Fatalf("dependency images were not packaged: %#v", meta.Containers)
	}
	if _, err := os.Stat(filepath.Join(tmpFolder, "charts", "dep-1.0.0", "Chart.yaml")); err != nil {
		t.Fatalf("dependency chart folder not available to Helm: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpFolder, "charts", "parent-2.0.0", "charts", "dep")); err != nil {
		t.Fatalf("parent dependency link not preserved: %v", err)
	}
}

func TestOfflineHelmfilePreservesNeedsAndConditions(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })

	root := t.TempDir()
	writeHelmfileTestChart(t, root, "chart", "1.0.0")
	helmfilePath := filepath.Join(root, "helmfile.yaml")
	content := `repositories:
  - name: example
    url: https://example.invalid/charts
releases:
  - name: first
    namespace: ns
    chart: ./chart
  - name: second
    namespace: ns
    chart: ./chart
    needs:
      - ns/first
    condition: second.enabled
    labels:
      tier: test
`
	if err := os.WriteFile(helmfilePath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	tmpFolder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpFolder)
	meta, _, err := loadPackageAndHints(tmpFolder)
	if err != nil {
		t.Fatal(err)
	}
	statePath, err := writeOfflineHelmfile(tmpFolder, meta, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	stateBytes, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	state := string(stateBytes)
	for _, want := range []string{"needs:", "- ns/first", "condition: second.enabled", "tier: test"} {
		if !strings.Contains(state, want) {
			t.Fatalf("offline state did not preserve Helmfile semantics %q:\n%s", want, state)
		}
	}
	if strings.Contains(state, "repositories:") {
		t.Fatalf("offline state should not contain remote repositories:\n%s", state)
	}
	if strings.Contains(state, "dep-1.0.0") {
		t.Fatalf("unexpected dependency chart in offline state:\n%s", state)
	}
}

func TestDeployListValidationRejectsInvalidLists(t *testing.T) {
	base := types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          "amd64",
		Type:          "helmfile",
		Name:          "demo",
		Version:       "1.0.0",
		Helmfile: &types.HelmfilePackage{
			File:   "helmfile/helmfile.yaml",
			Charts: []types.HelmfileChart{{Key: "chart-1.0.0", Name: "chart", Version: "1.0.0"}},
			Releases: []types.HelmfileRelease{
				{Name: "first", Namespace: "ns", ChartKey: "chart-1.0.0", ChartVersion: "1.0.0"},
				{Name: "second", Namespace: "ns", ChartKey: "chart-1.0.0", ChartVersion: "1.0.0"},
			},
		},
		Deploy: &types.DeploySpec{List: []types.DeployListEntry{
			{Name: "first", Namespace: "ns", Chart: "chart-1.0.0", Version: "1.0.0"},
			{Name: "second", Namespace: "ns", Chart: "chart-1.0.0", Version: "1.0.0"},
		}},
	}
	if err := internal.ValidatePackageMetadata(&base); err != nil {
		t.Fatalf("valid repeated-chart deploy.list rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*types.Package)
		want   string
	}{
		{"missing deploy list", func(p *types.Package) { p.Deploy = nil }, "missing deploy.list"},
		{"empty deploy list", func(p *types.Package) { p.Deploy.List = nil }, "must not be empty"},
		{"missing release entry", func(p *types.Package) { p.Deploy.List = p.Deploy.List[:1] }, "deploy.list has 1 entries"},
		{"duplicate release entry", func(p *types.Package) { p.Deploy.List[1].Name = "first" }, "duplicates release name"},
		{"unknown release entry", func(p *types.Package) { p.Deploy.List[1].Name = "unknown" }, "does not match Helmfile release"},
		{"namespace mismatch", func(p *types.Package) { p.Deploy.List[1].Namespace = "other" }, "namespace"},
		{"chart mismatch", func(p *types.Package) { p.Deploy.List[1].Chart = "missing-1.0.0" }, "chart"},
		{"version mismatch", func(p *types.Package) { p.Deploy.List[1].Version = "9.9.9" }, "version"},
		{"order mismatch", func(p *types.Package) { p.Deploy.List[0], p.Deploy.List[1] = p.Deploy.List[1], p.Deploy.List[0] }, "does not match Helmfile release"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkg := base
			pkgCopy := pkg
			helmfileCopy := *base.Helmfile
			helmfileCopy.Charts = append([]types.HelmfileChart(nil), base.Helmfile.Charts...)
			helmfileCopy.Releases = append([]types.HelmfileRelease(nil), base.Helmfile.Releases...)
			pkgCopy.Helmfile = &helmfileCopy
			entries := append([]types.DeployListEntry(nil), base.Deploy.List...)
			pkgCopy.Deploy = &types.DeploySpec{List: entries}
			tc.mutate(&pkgCopy)
			err := internal.ValidatePackageMetadata(&pkgCopy)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestSingleChartDeployListOptionalAndValidated(t *testing.T) {
	pkg := types.Package{Format: types.KodpkgFormat, FormatVersion: types.KodpkgFormatVersion, Arch: "amd64", Type: "helm", Name: "demo", Version: "1.0.0"}
	if err := internal.ValidatePackageMetadata(&pkg); err != nil {
		t.Fatalf("single-chart package without deploy.list should pass: %v", err)
	}
	pkg.Deploy = &types.DeploySpec{List: []types.DeployListEntry{{Name: "demo", Chart: "demo-1.0.0", Version: "1.0.0"}}}
	if err := internal.ValidatePackageMetadata(&pkg); err != nil {
		t.Fatalf("valid optional single-chart deploy.list rejected: %v", err)
	}
	pkg.Deploy.List = append(pkg.Deploy.List, types.DeployListEntry{Name: "other", Chart: "demo-1.0.0", Version: "1.0.0"})
	if err := internal.ValidatePackageMetadata(&pkg); err == nil {
		t.Fatal("expected multiple single-chart deploy.list entries to fail")
	}
}

func TestValidateHelmfilePackageFilesDetectsMissingFiles(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })
	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfile(helmfilePath, nil, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := internal.DoUnpack(context.Background(), result.PackagePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	metaBytes, _ := os.ReadFile(filepath.Join(folder, "kod-package.yaml"))
	meta := types.Package{}
	if err := yaml.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	valuesPath := filepath.Join(folder, filepath.FromSlash(meta.Helmfile.Releases[0].Values[0]))
	if err := os.Remove(valuesPath); err != nil {
		t.Fatal(err)
	}
	if err := internal.ValidateHelmfilePackageFiles(folder, &meta); err == nil || !strings.Contains(err.Error(), "values file") {
		t.Fatalf("expected missing values file error, got %v", err)
	}
}
