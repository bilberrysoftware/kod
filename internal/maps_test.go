/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import "testing"

func TestSetChildValueConvertsStringMapWithoutNestingParent(t *testing.T) {
	valuesFile := map[string]interface{}{
		"image": map[string]string{
			"repository": "registry.example/repo",
			"tag":        "1.0.0",
		},
	}
	SetRelativeMapValue(&valuesFile, "", "image.imagePullSecrets.name", "kod-zot-pull")
	SetRelativeMapValueBoolean(&valuesFile, "", "image.imagePullSecrets.enabled", true)

	image, ok := valuesFile["image"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected image to be map[string]interface{}, got %T", valuesFile["image"])
	}
	if _, nested := image["image"]; nested {
		t.Fatalf("unexpected nested image element: %#v", image)
	}
	if image["repository"] != "registry.example/repo" || image["tag"] != "1.0.0" {
		t.Fatalf("existing image values lost: %#v", image)
	}
	secrets, ok := image["imagePullSecrets"].(map[string]interface{})
	if !ok || secrets["name"] != "kod-zot-pull" || secrets["enabled"] != true {
		t.Fatalf("unexpected imagePullSecrets: %#v", image["imagePullSecrets"])
	}
}
