/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"testing"

	"kod/types"
)

func TestFindContainerImagesNestedImageComponents(t *testing.T) {
	values := map[string]interface{}{
		"image": map[string]interface{}{
			"keda": map[string]interface{}{
				"registry":   "ghcr.io",
				"repository": "kedacore/keda",
				"tag":        "",
			},
			"metricsApiServer": map[string]interface{}{
				"registry":   "ghcr.io",
				"repository": "kedacore/keda-metrics-apiserver",
				"tag":        "",
			},
			"webhooks": map[string]interface{}{
				"registry":   "ghcr.io",
				"repository": "kedacore/keda-admission-webhooks",
				"tag":        "",
			},
			"pullPolicy": "Always",
		},
	}
	chart := types.HelmChart{Name: "keda", Version: "2.21.2", AppVersion: "2.21.2"}
	containers := []types.ContainerImage{}
	hints := types.HintsFile{}
	if err := FindContainerImagesByImageTagSearch(chart, "", &values, &containers, &hints); err != nil {
		t.Fatalf("FindContainerImagesByImageTagSearch: %v", err)
	}
	if len(containers) != 3 || len(hints.Images) != 3 {
		t.Fatalf("expected 3 nested images/hints, got containers=%#v hints=%#v", containers, hints.Images)
	}
	want := []struct {
		parent string
		repo   string
	}{
		{"image.keda", "kedacore/keda"},
		{"image.metricsApiServer", "kedacore/keda-metrics-apiserver"},
		{"image.webhooks", "kedacore/keda-admission-webhooks"},
	}
	for idx, w := range want {
		h := hints.Images[idx]
		if h.ParentPath != w.parent || h.RegistryPath != "registry" || h.RepositoryPath != "repository" || h.TagPath != "tag" {
			t.Fatalf("hint %d paths = %#v, want parent %s", idx, h, w.parent)
		}
		if h.PackagedImage.Registry != "ghcr.io" || h.PackagedImage.Repository != w.repo || h.PackagedImage.Tag != "2.21.2" {
			t.Fatalf("hint %d packaged image = %#v, want %s/2.21.2", idx, h.PackagedImage, w.repo)
		}
	}
}
