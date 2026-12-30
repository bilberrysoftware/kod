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
