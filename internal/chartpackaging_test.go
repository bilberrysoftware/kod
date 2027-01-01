/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"kod/types"
)

func processPackagingFixture(t *testing.T, fixturePath string) (types.HelmChartProcessingResult, string) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(fixturePath)
	if err != nil {
		t.Fatalf("failed to resolve fixture path: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	rootPackageFolder, _, err := ProcessChartFolder(nil, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process fixture chart: %v", err)
	}
	return result, rootPackageFolder
}

func TestAliasAndWildcardSubchartFolderAndValuesMapping(t *testing.T) {
	result, rootPackageFolder := processPackagingFixture(t, filepath.Join("testdata", "charts", "alias-parent"))

	expectedFolder := filepath.Join(rootPackageFolder, "charts", "cluster-1.2.3")
	if _, err := os.Stat(filepath.Join(expectedFolder, "Chart.yaml")); err != nil {
		t.Fatalf("expected exact-version alias folder %s: %v", expectedFolder, err)
	}
	symlinkPath := filepath.Join(rootPackageFolder, "charts", "alias-parent-1.0.0", "charts", "cluster")
	target, err := os.Readlink(symlinkPath)
	if err != nil {
		t.Fatalf("expected dependency symlink at %s: %v", symlinkPath, err)
	}
	if target != "../../cluster-1.2.3" {
		t.Fatalf("dependency symlink target = %q, want %q", target, "../../cluster-1.2.3")
	}
	if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", "cluster-1.2.3-hints.yaml")); err != nil {
		t.Fatalf("expected child hints file named with exact version: %v", err)
	}

	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	assertImageSetEqual(t, containerList.Containers, []types.ContainerImage{img("quay.io", "example/cluster", "1.2.3")}, "alias subchart container")
	if len(result.HintsFile.Images) != 1 {
		t.Fatalf("expected one flattened alias subchart hint, got %#v", result.HintsFile.Images)
	}
	hint := result.HintsFile.Images[0]
	if hint.ParentPath != "monitoring.image" {
		t.Fatalf("flattened alias hint parent path = %q, want %q", hint.ParentPath, "monitoring.image")
	}
	if hint.PackagedImage.Registry != "quay.io" || hint.PackagedImage.Repository != "example/cluster" {
		t.Fatalf("unexpected flattened alias hint image: %#v", hint.PackagedImage)
	}
}

func TestCloudNativePGDependencyUsesExactVersionAndNameFolder(t *testing.T) {
	_, rootPackageFolder := processPackagingFixture(t, filepath.Join("testdata", "baseline", "cloudnative-pg"))
	if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", "cluster-0.0.5", "Chart.yaml")); err != nil {
		t.Fatalf("expected cloudnative-pg exact version folder cluster-0.0.5: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", "cluster-0.0")); err == nil {
		t.Fatal("unexpected unresolved wildcard/mismatched folder cluster-0.0 in package layout")
	}
	symlinkPath := filepath.Join(rootPackageFolder, "charts", "cloudnative-pg-0.28.0", "charts", "cluster")
	target, err := os.Readlink(symlinkPath)
	if err != nil {
		t.Fatalf("expected cloudnative-pg dependency symlink: %v", err)
	}
	if target != "../../cluster-0.0.5" {
		t.Fatalf("cloudnative-pg dependency symlink target = %q", target)
	}
	if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", "cluster-0.0.5-hints.yaml")); err != nil {
		t.Fatalf("expected cloudnative-pg child hints file cluster-0.0.5-hints.yaml: %v", err)
	}
}

func TestPrometheusWildcardSubchartsUseExactVersions(t *testing.T) {
	_, rootPackageFolder := processPackagingFixture(t, filepath.Join("testdata", "baseline", "prometheus"))
	expectedVersions := map[string]string{
		"alertmanager":             "1.35.1",
		"kube-state-metrics":       "7.3.0",
		"prometheus-node-exporter": "4.54.0",
		"prometheus-pushgateway":   "3.6.0",
	}
	for name, version := range expectedVersions {
		folder := filepath.Join(rootPackageFolder, "charts", name+"-"+version)
		if _, err := os.Stat(filepath.Join(folder, "Chart.yaml")); err != nil {
			t.Fatalf("expected exact-version subchart folder %s: %v", folder, err)
		}
		symlinkPath := filepath.Join(rootPackageFolder, "charts", "prometheus-29.4.0", "charts", name)
		target, err := os.Readlink(symlinkPath)
		if err != nil {
			t.Fatalf("expected subchart symlink %s: %v", symlinkPath, err)
		}
		wantTarget := "../../" + name + "-" + version
		if target != wantTarget {
			t.Fatalf("symlink target for %s = %q, want %q", name, target, wantTarget)
		}
		if _, err := os.Stat(filepath.Join(rootPackageFolder, "charts", name+"-"+version+"-hints.yaml")); err != nil {
			t.Fatalf("expected exact-version hints file for %s: %v", name, err)
		}
	}
}

func TestGlobalSettingsPropagateAndRemoveDuplicateDependencyGlobals(t *testing.T) {
	result, _ := processPackagingFixture(t, filepath.Join("testdata", "charts", "global-settings"))
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	assertImageSetEqual(t, containerList.Containers, []types.ContainerImage{img("registry.example.internal", "example/subchart", "2.0.0")}, "global imageRegistry propagation")
	if len(result.HintsFile.Images) != 1 {
		t.Fatalf("expected one child image hint, got %#v", result.HintsFile.Images)
	}
	hint := result.HintsFile.Images[0]
	if hint.ParentPath != "subchart.image" || hint.PackagedImage.Registry != "registry.example.internal" {
		t.Fatalf("unexpected propagated child hint: %#v", hint)
	}

	secretPaths := []string{}
	for _, secretHint := range result.HintsFile.ImagePullSecrets {
		if secretHint.SecretArrayPath != "" {
			secretPaths = append(secretPaths, secretHint.SecretArrayPath)
		}
	}
	wantSecretPaths := []string{"global.imagePullSecrets", "subchart.imagePullSecrets"}
	if !reflect.DeepEqual(secretPaths, wantSecretPaths) {
		t.Fatalf("flattened secret hint paths = %#v, want %#v", secretPaths, wantSecretPaths)
	}
}

func TestBaselineFlattenedPullSecretHintsAreNormalised(t *testing.T) {
	cases := []struct {
		fixture     string
		wantSecrets []string
	}{
		{fixture: "kube-prometheus-stack", wantSecrets: []string{
			"global.imagePullSecrets",
			"kube-state-metrics.imagePullSecrets",
			"prometheus-node-exporter.imagePullSecrets",
			"prometheus-windows-exporter.imagePullSecrets",
		}},
		{fixture: "prometheus", wantSecrets: []string{
			"imagePullSecrets",
			"alertmanager.imagePullSecrets",
			"kube-state-metrics.global.imagePullSecrets",
			"kube-state-metrics.imagePullSecrets",
			"prometheus-node-exporter.global.imagePullSecrets",
			"prometheus-node-exporter.imagePullSecrets",
			"prometheus-pushgateway.global.imagePullSecrets",
			"prometheus-pushgateway.imagePullSecrets",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			result, _ := processPackagingFixture(t, filepath.Join("testdata", "baseline", tc.fixture))
			got := []string{}
			for _, secretHint := range result.HintsFile.ImagePullSecrets {
				if secretHint.SecretArrayPath != "" {
					got = append(got, secretHint.SecretArrayPath)
				}
			}
			if !reflect.DeepEqual(got, tc.wantSecrets) {
				t.Fatalf("flattened pull-secret hint paths = %#v, want %#v", got, tc.wantSecrets)
			}
		})
	}
}
