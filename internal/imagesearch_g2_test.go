/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"testing"

	"kod/types"
)

func TestStrimziDefaultImageConventionDetection(t *testing.T) {
	result := processFixtureChart(t, "strimzi-kafka-operator")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)

	expected := []types.ContainerImage{
		img("quay.io", "strimzi/buildah", "1.4.0"),
		img("quay.io", "strimzi/kafka", "1.4.0"),
		img("quay.io", "strimzi/kafka-bridge", "1.3.0"),
		img("quay.io", "strimzi/maven-builder", "1.4.0"),
		img("quay.io", "strimzi/operator", "1.4.0"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "Strimzi defaultImage* component images")
	if len(result.HintsFile.Images) != 13 {
		t.Fatalf("expected 13 Strimzi component hints, got %d", len(result.HintsFile.Images))
	}
	for _, hint := range result.HintsFile.Images {
		if hint.RegistryPath != "defaultImageRegistry" || len(hint.RepositoryPath) < len("defaultImageRepository/") || hint.RepositoryPath[:len("defaultImageRepository/")] != "defaultImageRepository/" {
			t.Fatalf("expected Strimzi defaultImage* hint paths, got %#v", hint)
		}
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FindGlobalImageRegistryOverride(tc.valuesMap); got != tc.want {
				t.Fatalf("FindGlobalImageRegistryOverride() = %q, want %q", got, tc.want)
			}
		})
	}
}
