/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"
)

const fakeChartOCIHelmScript = `#!/bin/sh
printf '%s\n' "$*" >> "$HELM_LOG"
if [ "$1" = "package" ]; then
  dir="$2"
  dest=""
  shift 2
  while [ "$#" -gt 0 ]; do
    if [ "$1" = "--destination" ] && [ "$#" -ge 2 ]; then
      dest="$2"
      shift 2
    else
      shift
    fi
  done
  name=$(awk '/^name:/{print $2; exit}' "$dir/Chart.yaml")
  version=$(awk '/^version:/{print $2; exit}' "$dir/Chart.yaml")
  tar -C "$(dirname "$dir")" -czf "$dest/$name-$version.tgz" "$(basename "$dir")"
  exit 0
fi
if [ "$1" = "pull" ]; then
  echo "Error: not found" >&2
  exit 1
fi
if [ "$1" = "push" ]; then
  printf 'Digest: sha256:%064d\n' 0 2>/dev/null || printf 'Digest: sha256:0000000000000000000000000000000000000000000000000000000000000000\n'
  exit 0
fi
exit 0
`

func testChartOCIPackage() *types.Package {
	return &types.Package{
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
			},
		},
		Deploy: &types.DeploySpec{List: []types.DeployListEntry{
			{Name: "first", Namespace: "ns", Chart: "chart-1.0.0", Version: "1.0.0"},
		}},
	}
}

func TestResolvePackageOCIMode(t *testing.T) {
	orasErr := errors.New("oras missing")
	cases := []struct {
		name       string
		oci        bool
		noFallback bool
		orasErr    error
		wantOCI    bool
		wantWarn   string
		wantErr    string
	}{
		{"default available", true, false, nil, true, "", ""},
		{"default fallback", true, false, orasErr, false, "falling back to legacy", ""},
		{"no fallback refuses", true, true, orasErr, false, "", "forbids legacy output"},
		{"explicit legacy", false, false, nil, false, "", ""},
		{"explicit legacy conflict", false, true, nil, false, "", "--oci=false"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			effective, warning, err := resolvePackageOCIMode(tc.oci, tc.noFallback, tc.orasErr)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if effective != tc.wantOCI {
				t.Fatalf("effective = %v, want %v", effective, tc.wantOCI)
			}
			if tc.wantWarn != "" && !strings.Contains(warning, tc.wantWarn) {
				t.Fatalf("warning = %q, want substring %q", warning, tc.wantWarn)
			}
			if tc.wantWarn == "" && warning != "" {
				t.Fatalf("unexpected warning %q", warning)
			}
		})
	}
}

func TestPackageOCIFlagsRegistered(t *testing.T) {
	ociFlag := packageCmd.Flags().Lookup("oci")
	if ociFlag == nil || ociFlag.DefValue != "true" {
		t.Fatalf("expected --oci default true, got %#v", ociFlag)
	}
	fallbackFlag := packageCmd.Flags().Lookup("no-docker-fallback")
	if fallbackFlag == nil || fallbackFlag.DefValue != "false" {
		t.Fatalf("expected --no-docker-fallback default false, got %#v", fallbackFlag)
	}
	if packageCmd.Flags().Lookup("registry-config") == nil {
		t.Fatal("expected --registry-config on package")
	}
	if populateCmd.Flags().Lookup("no-docker-fallback") == nil {
		t.Fatal("expected --no-docker-fallback on populate")
	}
}

func TestUploadPackageChartsToOCI(t *testing.T) {
	binDir := t.TempDir()
	helmLog := filepath.Join(t.TempDir(), "helm.log")
	installFakeCommand(t, binDir, "helm", fakeChartOCIHelmScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("HELM_LOG", helmLog)

	tmpFolder := t.TempDir()
	writeCmdTestFile(t, filepath.Join(tmpFolder, "charts", "chart-1.0.0", "Chart.yaml"), "apiVersion: v2\nname: chart\nversion: 1.0.0\n")
	writeCmdTestFile(t, filepath.Join(tmpFolder, "charts", "chart-1.0.0", "values.yaml"), "replicaCount: 1\n")
	pkg := testChartOCIPackage()
	doc, err := uploadPackageChartsToOCI(tmpFolder, pkg, "registry.example.test", internal.DefaultHelmChartProject)
	if err != nil {
		t.Fatalf("uploadPackageChartsToOCI failed: %v", err)
	}
	if doc == nil || len(doc.Charts) != 1 {
		t.Fatalf("unexpected chart metadata: %#v", doc)
	}
	chart := doc.Charts[0]
	if chart.Ref != "oci://registry.example.test/kod/charts/chart" || chart.Version != "1.0.0" || chart.Key != "chart-1.0.0" {
		t.Fatalf("unexpected chart metadata entry: %#v", chart)
	}
	if chart.ArchiveSHA256 == "" || len(chart.ArchiveSHA256) != 64 {
		t.Fatalf("missing archive sha256: %#v", chart)
	}
	if err := internal.ValidateKodOCiCharts(doc, pkg); err != nil {
		t.Fatalf("generated chart metadata invalid: %v", err)
	}
	logged, _ := os.ReadFile(helmLog)
	if !strings.Contains(string(logged), "package") || !strings.Contains(string(logged), "push") {
		t.Fatalf("expected helm package and push calls, got: %s", logged)
	}
	customDoc, err := uploadPackageChartsToOCI(tmpFolder, pkg, "registry.example.test", "team/charts")
	if err != nil {
		t.Fatalf("uploadPackageChartsToOCI custom project failed: %v", err)
	}
	if customDoc == nil || len(customDoc.Charts) != 1 || customDoc.Charts[0].Ref != "oci://registry.example.test/team/charts/chart" || customDoc.Registry.HelmProject != "team/charts" {
		t.Fatalf("unexpected custom project chart metadata: %#v", customDoc)
	}
}

func TestUploadPackageChartsOCIUnsupportedClassification(t *testing.T) {
	cases := []struct {
		name      string
		script    string
		supported bool
	}{
		{"no archive", "#!/bin/sh\nexit 0\n", false},
		{"push unsupported", "#!/bin/sh\nif [ \"$1\" = package ]; then dir=\"$2\"; dest=\"\"; shift 2; while [ $# -gt 0 ]; do if [ \"$1\" = --destination ]; then dest=\"$2\"; shift 2; else shift; fi; done; mkdir -p \"$dest\"; tar -czf \"$dest/$(awk '/^name:/{print $2}' \"$dir/Chart.yaml\")-$(awk '/^version:/{print $2}' \"$dir/Chart.yaml\").tgz\" -C \"$(dirname \"$dir\")\" \"$(basename \"$dir\")\"; exit 0; fi; if [ \"$1\" = pull ]; then exit 1; fi; echo 'unsupported media type' >&2; exit 1\n", false},
		{"push auth failure", "#!/bin/sh\nif [ \"$1\" = package ]; then dir=\"$2\"; dest=\"\"; shift 2; while [ $# -gt 0 ]; do if [ \"$1\" = --destination ]; then dest=\"$2\"; shift 2; else shift; fi; done; mkdir -p \"$dest\"; tar -czf \"$dest/$(awk '/^name:/{print $2}' \"$dir/Chart.yaml\")-$(awk '/^version:/{print $2}' \"$dir/Chart.yaml\").tgz\" -C \"$(dirname \"$dir\")\" \"$(basename \"$dir\")\"; exit 0; fi; if [ \"$1\" = pull ]; then exit 1; fi; echo '401 unauthorized' >&2; exit 1\n", true},
		{"push not found", "#!/bin/sh\nif [ \"$1\" = package ]; then dir=\"$2\"; dest=\"\"; shift 2; while [ $# -gt 0 ]; do if [ \"$1\" = --destination ]; then dest=\"$2\"; shift 2; else shift; fi; done; mkdir -p \"$dest\"; tar -czf \"$dest/$(awk '/^name:/{print $2}' \"$dir/Chart.yaml\")-$(awk '/^version:/{print $2}' \"$dir/Chart.yaml\").tgz\" -C \"$(dirname \"$dir\")\" \"$(basename \"$dir\")\"; exit 0; fi; if [ \"$1\" = pull ]; then exit 1; fi; echo '404 not found' >&2; exit 1\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binDir := t.TempDir()
			installFakeCommand(t, binDir, "helm", tc.script)
			t.Setenv("PATH", binDir+":/usr/bin:/bin")
			tmpFolder := t.TempDir()
			writeCmdTestFile(t, filepath.Join(tmpFolder, "charts", "chart-1.0.0", "Chart.yaml"), "apiVersion: v2\nname: chart\nversion: 1.0.0\n")
			_, err := uploadPackageChartsToOCI(tmpFolder, testChartOCIPackage(), "registry.example.test", internal.DefaultHelmChartProject)
			if tc.supported {
				if err == nil || (!strings.Contains(err.Error(), "unauthorized") && !strings.Contains(err.Error(), "404 not found")) {
					t.Fatalf("expected auth/not-found failure, got %v", err)
				}
				if IsChartOCIUnsupported(err) {
					t.Fatalf("auth failure must not be classified as unsupported: %v", err)
				}
				return
			}
			if err == nil || !IsChartOCIUnsupported(err) {
				t.Fatalf("expected unsupported chart OCI error, got %v", err)
			}
		})
	}
}

func TestOfflineHelmfileUsesOCIRefsWhenProvided(t *testing.T) {
	tmpFolder := t.TempDir()
	writeCmdTestFile(t, filepath.Join(tmpFolder, "helmfile", "helmfile.yaml"), "releases:\n  - name: first\n    namespace: ns\n    chart: ./chart\n    version: 1.0.0\n")
	pkg := testChartOCIPackage()
	statePath, err := writeOfflineHelmfileWithChartRefs(tmpFolder, *pkg, map[string]string{}, map[string]types.KodOCiChart{
		"chart-1.0.0": {Key: "chart-1.0.0", Name: "chart", Version: "1.0.0", Ref: "oci://registry.example.test/kod/charts/chart"},
	})
	if err != nil {
		t.Fatalf("writeOfflineHelmfileWithChartRefs failed: %v", err)
	}
	stateBytes, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	state := string(stateBytes)
	if !strings.Contains(state, "chart: oci://registry.example.test/kod/charts/chart") {
		t.Fatalf("expected OCI chart ref in offline state:\n%s", state)
	}
	if !strings.Contains(state, "version: 1.0.0") {
		t.Fatalf("expected chart version in offline state:\n%s", state)
	}
	if strings.Contains(state, "charts/chart-1.0.0") {
		t.Fatalf("oci ref state should not reference local chart path:\n%s", state)
	}
}

func TestPopulateNoDockerFallbackFlagValidation(t *testing.T) {
	old := populateNoDockerFallback
	defer func() { populateNoDockerFallback = old }()
	populateNoDockerFallback = true
	populateOutputCommandsOnly = true
	defer func() { populateOutputCommandsOnly = false }()
	if err := validatePopulateOutputMode(populateOutputCommandsOnly, populateNoDockerFallback); err == nil || !strings.Contains(err.Error(), "--output-commands-only") {
		t.Fatalf("expected output-commands-only conflict error, got %v", err)
	}
}

func TestPopulateWritesKodOCiChartsMetadata(t *testing.T) {
	requireOpenSSL(t)
	binDir := t.TempDir()
	helmLog := filepath.Join(t.TempDir(), "helm.log")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	installFakeCommand(t, binDir, "helm", fakeChartOCIHelmScript)
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("HELM_LOG", helmLog)
	t.Setenv("SKOPEO_LOG", skopeoLog)
	t.Setenv("TMPDIR", t.TempDir())
	pkgPath := makeCmdTestKodpkg(t, t.TempDir())
	outBase := filepath.Join(t.TempDir(), "demo.kodapp")
	restore := savePopulateGlobals()
	defer restore()
	oldNoFallback := populateNoDockerFallback
	oldOutputOnly := populateOutputCommandsOnly
	defer func() {
		populateNoDockerFallback = oldNoFallback
		populateOutputCommandsOnly = oldOutputOnly
	}()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example.test"
	populateProjectFolder = "kod/containers"
	populateOutputPath = outBase
	populateNoDigests = false
	populateAllowLatestTag = false
	populateOutputCommandsOnly = false
	populateNoDockerFallback = false
	populateCmd.Run(populateCmd, nil)
	appPath := internal.ArchiveFilenameForPlatform(outBase, runtime.GOOS, "amd64")
	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extracting populated .kodapp failed: %v", err)
	}
	metaPath := filepath.Join(extracted.RootFolder, types.KodOCiChartsFileName)
	doc, err := internal.ParseKodOCiCharts(metaPath, &extracted.Package)
	if err != nil {
		t.Fatalf("parsing kod-oci-charts.yaml failed: %v", err)
	}
	if doc == nil || len(doc.Charts) != 1 || doc.Charts[0].Ref != "oci://registry.example.test/kod/charts/demo" {
		t.Fatalf("unexpected chart OCI metadata: %#v", doc)
	}
	// Bundled charts remain inside .kodapp for compatibility and fallback.
	if _, err := os.Stat(filepath.Join(extracted.RootFolder, "charts", "demo-1.0.0", "Chart.yaml")); err != nil {
		t.Fatalf("bundled chart missing from .kodapp: %v", err)
	}
}
