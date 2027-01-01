/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"path/filepath"
	"reflect"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func processFixtureChart(t *testing.T, chartName string) types.HelmChartProcessingResult {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", chartName))
	if err != nil {
		t.Fatalf("failed to resolve fixture chart path: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	_, _, err = ProcessChartFolder(nil, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process fixture chart %s: %v", chartName, err)
	}
	return result
}

func hintsForParent(t *testing.T, hints []types.ContainerImageHint, parentPath string) []types.ContainerImageHint {
	t.Helper()
	matches := []types.ContainerImageHint{}
	for _, hint := range hints {
		if hint.ParentPath == parentPath {
			matches = append(matches, hint)
		}
	}
	return matches
}

func TestPostgresImageHintDeduplicated(t *testing.T) {
	result := processFixtureChart(t, "postgres")
	matches := hintsForParent(t, result.HintsFile.Images, "image")
	if len(matches) != 1 {
		out, _ := yaml.Marshal(result.HintsFile.Images)
		t.Fatalf("expected 1 root hint for postgres image, got %d:\n%s", len(matches), out)
	}
}

func TestKubePrometheusStackGrafanaImageHintDeduplicated(t *testing.T) {
	result := processFixtureChart(t, "kube-prometheus-stack")
	matches := hintsForParent(t, result.HintsFile.Images, "grafana.image")
	if len(matches) != 1 {
		out, _ := yaml.Marshal(result.HintsFile.Images)
		t.Fatalf("expected 1 root hint for grafana.image, got %d:\n%s", len(matches), out)
	}
}

func TestDeduplicateContainerImageHintsPreservesDistinctImages(t *testing.T) {
	base := types.ContainerImageHint{
		ParentPath:     "image",
		RegistryPath:   "registry",
		RepositoryPath: "repository",
		TagPath:        "tag",
		DigestPath:     "digest",
		PackagedImage: types.ContainerImage{
			Registry:   "quay.io",
			Repository: "example/app",
			Tag:        "1.0.0",
			Digest:     "sha256:aaa",
		},
	}
	differentTag := base
	differentTag.PackagedImage.Tag = "2.0.0"
	differentDigest := base
	differentDigest.PackagedImage.Digest = "sha256:bbb"
	differentRegistry := base
	differentRegistry.PackagedImage.Registry = "docker.io"
	differentRepository := base
	differentRepository.PackagedImage.Repository = "example/other"

	input := []types.ContainerImageHint{base, base, differentTag, differentDigest, differentRegistry, differentRepository, differentTag}
	got := DeduplicateContainerImageHints(input)

	want := []types.ContainerImageHint{base, differentTag, differentDigest, differentRegistry, differentRepository}
	if len(got) != len(want) {
		t.Fatalf("expected %d hints, got %d: %#v", len(want), len(got), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("hint %d did not preserve expected order/value: got %#v, want %#v", i, got[i], want[i])
		}
	}
}
