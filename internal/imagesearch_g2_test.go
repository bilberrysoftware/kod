/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"path/filepath"
	"testing"

	"kod/types"
)

func TestStrimziDefaultImageConventionDetection(t *testing.T) {
	result := processFixtureChart(t, "strimzi-kafka-operator")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)

	expected := []types.ContainerImage{
		img("quay.io", "strimzi/buildah", "1.4.0"),
		img("quay.io", "strimzi/kafka-bridge", "1.3.0"),
		img("quay.io", "strimzi/maven-builder", "1.4.0"),
		img("quay.io", "strimzi/operator", "1.4.0"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "Strimzi defaultImage* component images")
	if len(result.HintsFile.Images) != 4 {
		t.Fatalf("expected 4 Strimzi component hints, got %d", len(result.HintsFile.Images))
	}
	for _, hint := range result.HintsFile.Images {
		if hint.RegistryPath != "defaultImageRegistry" || len(hint.RepositoryPath) < len("defaultImageRepository/") || hint.RepositoryPath[:len("defaultImageRepository/")] != "defaultImageRepository/" {
			t.Fatalf("expected Strimzi defaultImage* hint paths, got %#v", hint)
		}
	}
	if len(result.HintsFile.ImagePullSecrets) != 1 || result.HintsFile.ImagePullSecrets[0].SecretArrayPath != "image.imagePullSecrets" {
		t.Fatalf("expected image.imagePullSecrets object-list hint, got %#v", result.HintsFile.ImagePullSecrets)
	}
	secrets := result.HintsFile.ImagePullSecrets[0].PackagedSecrets
	if len(secrets) != 1 || secrets[0].Name != "kod-zot-pull" {
		t.Fatalf("expected kod-zot-pull in imagePullSecrets hint, got %#v", secrets)
	}
}

func TestGlobalImageRegistryOverrideDetection(t *testing.T) {
	result := processFixtureChart(t, "global-image-registry")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)

	expected := []types.ContainerImage{
		img("registry.example.internal", "example/component-a", "1.0.0"),
		img("registry.example.internal", "example/component-b", "2.0.0"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "global.imageRegistry override images")
	for _, hint := range result.HintsFile.Images {
		if hint.PackagedImage.Registry != "registry.example.internal" {
			t.Fatalf("expected global.imageRegistry override in hint, got %#v", hint)
		}
	}
}

func TestFindGlobalImageRegistryOverrideIgnoresBlankAndNullValues(t *testing.T) {
	cases := []struct {
		name      string
		valuesMap map[string]interface{}
		want      string
	}{
		{name: "missing", valuesMap: map[string]interface{}{}, want: ""},
		{name: "blank", valuesMap: map[string]interface{}{"global": map[string]interface{}{"imageRegistry": ""}}, want: ""},
		{name: "null", valuesMap: map[string]interface{}{"global": map[string]interface{}{"imageRegistry": nil}}, want: ""},
		{name: "non-string", valuesMap: map[string]interface{}{"global": map[string]interface{}{"imageRegistry": 42}}, want: ""},
		{name: "trimmed", valuesMap: map[string]interface{}{"global": map[string]interface{}{"imageRegistry": " registry.example.internal "}}, want: "registry.example.internal"},
		{name: "nested", valuesMap: map[string]interface{}{"global": map[string]interface{}{"image": map[string]interface{}{"registry": "ghcr.io"}}}, want: "ghcr.io"},
		{name: "nested blank", valuesMap: map[string]interface{}{"global": map[string]interface{}{"image": map[string]interface{}{"registry": " "}}}, want: ""},
		{name: "nested null", valuesMap: map[string]interface{}{"global": map[string]interface{}{"image": map[string]interface{}{"registry": nil}}}, want: ""},
		{name: "nested image block is not global", valuesMap: map[string]interface{}{"global": map[string]interface{}{"image": map[string]interface{}{"registry": "quay.io", "repository": "example/argocd", "tag": "v3.3.7"}}}, want: ""},
		{name: "camel takes precedence", valuesMap: map[string]interface{}{"global": map[string]interface{}{"imageRegistry": "quay.io", "image": map[string]interface{}{"registry": "ghcr.io"}}}, want: "quay.io"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FindGlobalImageRegistryOverride(tc.valuesMap); got != tc.want {
				t.Fatalf("FindGlobalImageRegistryOverride() = %q, want %q", got, tc.want)
			}
		})
	}
}

func processFixtureChartWithDetectionValues(t *testing.T, chartName string, detectionMaps []map[string]interface{}) types.HelmChartProcessingResult {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", chartName))
	if err != nil {
		t.Fatalf("failed to resolve fixture chart path: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	_, _, err = ProcessChartFolderWithDetectionValues(nil, nil, detectionMaps, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process fixture chart %s: %v", chartName, err)
	}
	return result
}

func TestKyvernoDefaultRegistryDetection(t *testing.T) {
	result := processFixtureChart(t, "kyverno-default-registry")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)

	expected := []types.ContainerImage{
		img("reg.kyverno.io", "kyverno/kyverno", "v1.20.0"),
		img("ghcr.io", "kyverno/readiness-checker", "v1.20.0"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "Kyverno defaultRegistry images")

	kyvernoHints := hintsForParent(t, result.HintsFile.Images, "admissionController.container.image")
	if len(kyvernoHints) != 1 || kyvernoHints[0].RegistryPath != "defaultRegistry" {
		t.Fatalf("expected defaultRegistry hint path, got %#v", kyvernoHints)
	}
	testHints := hintsForParent(t, result.HintsFile.Images, "test.image")
	if len(testHints) != 1 || testHints[0].RegistryPath != "registry" {
		t.Fatalf("expected registry hint path for explicit registry, got %#v", testHints)
	}
}

func TestKyvernoNestedGlobalImageRegistryOverrideDetection(t *testing.T) {
	result := processFixtureChartWithDetectionValues(t, "kyverno-default-registry", []map[string]interface{}{
		{
			"global": map[string]interface{}{
				"image": map[string]interface{}{
					"registry": "ghcr.io",
				},
			},
		},
	})
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)

	expected := []types.ContainerImage{
		img("ghcr.io", "kyverno/kyverno", "v1.20.0"),
		img("ghcr.io", "kyverno/readiness-checker", "v1.20.0"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "Kyverno global.image.registry override images")
	for _, hint := range result.HintsFile.Images {
		if hint.RegistryPath != "registry" {
			t.Fatalf("expected per-image registry hint path after nested global override, got %#v", hint)
		}
		if hint.PackagedImage.Registry != "ghcr.io" {
			t.Fatalf("expected ghcr.io in hint after nested global override, got %#v", hint)
		}
	}
}
