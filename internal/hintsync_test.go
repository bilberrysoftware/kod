/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func TestDeduplicateContainerImagesKeepsDigest(t *testing.T) {
	containers := []types.ContainerImage{
		img("quay.io", "example/operator", "v1.0.0"),
		img("quay.io", "example/operator", "v1.0.0"),
		{Registry: "quay.io", Repository: "example/operator", Tag: "v1.0.0", Digest: "sha256:abc"},
	}
	got := DeduplicateContainerImages(containers)
	if len(got) != 1 || got[0].Digest != "sha256:abc" {
		t.Fatalf("unexpected deduplicated containers: %#v", got)
	}
}

func TestSynchroniseHintsWithContainersUpdatesCorrectedTagsAndDigests(t *testing.T) {
	chartsDir := t.TempDir()
	hintsPath := filepath.Join(chartsDir, "operator-1.0.0-hints.yaml")
	hints := types.HintsFile{
		ChartRef: types.HelmChartReference{Name: "operator", Version: "1.0.0"},
		Images: []types.ContainerImageHint{
			{ParentPath: "redisOperator", RegistryPath: "imageName./", RepositoryPath: "imageName", TagPath: "imageTag", PackagedImage: img("quay.io", "example/operator", "1.0.0")},
			{ParentPath: "redisOperator", RegistryPath: "imageName./", RepositoryPath: "imageName", TagPath: "initContainerImageTag", PackagedImage: img("quay.io", "example/operator", "v1.0.0")},
			{ParentPath: "multi.image", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", PackagedImage: img("quay.io", "example/multi", "unknown")},
		},
	}
	data, _ := yaml.Marshal(hints)
	if err := os.WriteFile(hintsPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	containers := []types.ContainerImage{
		{Registry: "quay.io", Repository: "example/operator", Tag: "v1.0.0", Digest: "sha256:abc"},
		{Registry: "quay.io", Repository: "example/multi", Tag: "1.0.0"},
		{Registry: "quay.io", Repository: "example/multi", Tag: "2.0.0"},
	}
	if err := SynchroniseHintsWithContainers(chartsDir, containers); err != nil {
		t.Fatalf("unexpected sync error: %v", err)
	}
	updatedBytes, _ := os.ReadFile(hintsPath)
	updated := types.HintsFile{}
	if err := yaml.Unmarshal(updatedBytes, &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Images[0].PackagedImage.Tag != "v1.0.0" || updated.Images[0].PackagedImage.Digest != "sha256:abc" {
		t.Fatalf("corrected unique-repo hint not synced: %#v", updated.Images[0])
	}
	if updated.Images[1].PackagedImage.Tag != "v1.0.0" || updated.Images[1].PackagedImage.Digest != "sha256:abc" {
		t.Fatalf("matching hint did not receive digest: %#v", updated.Images[1])
	}
	if updated.Images[2].PackagedImage.Tag != "unknown" {
		t.Fatalf("ambiguous multi-tag repo hint should be left unchanged: %#v", updated.Images[2])
	}
}
