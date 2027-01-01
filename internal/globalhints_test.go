/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"reflect"
	"testing"

	"kod/types"
)

func TestNormaliseDependencyGlobalHintsRemovesOnlyDependencyGlobals(t *testing.T) {
	hints := &types.HintsFile{
		ImagePullSecrets: []types.SecretHint{
			{SecretArrayPath: "global.imagePullSecrets"},
			{SecretArrayPath: "subchart.global.imagePullSecrets"},
			{SecretArrayPath: "subchart.imagePullSecrets"},
		},
		Images: []types.ContainerImageHint{
			{ParentPath: "", RegistryPath: "global.imageRegistry", PackagedImage: img("registry.example.internal", "example/root", "1.0.0")},
			{ParentPath: "subchart.image", RegistryPath: "global.imageRegistry", PackagedImage: img("registry.example.internal", "example/child", "1.0.0")},
			{ParentPath: "subchart.image", RegistryPath: "registry", PackagedImage: img("registry.example.internal", "example/child", "1.0.0")},
		},
	}
	if !HasRootGlobalImagePullSecretsHint(hints) {
		t.Fatal("expected root global imagePullSecrets hint to be detected")
	}
	NormaliseDependencyGlobalHints(hints, true, true)

	wantSecretPaths := []string{"global.imagePullSecrets", "subchart.imagePullSecrets"}
	gotSecretPaths := []string{}
	for _, hint := range hints.ImagePullSecrets {
		gotSecretPaths = append(gotSecretPaths, hint.SecretArrayPath)
	}
	if !reflect.DeepEqual(gotSecretPaths, wantSecretPaths) {
		t.Fatalf("secret hint paths = %#v, want %#v", gotSecretPaths, wantSecretPaths)
	}
	if len(hints.Images) != 2 {
		t.Fatalf("expected root global hint and normal child hint to remain, got %#v", hints.Images)
	}
	if hints.Images[0].ParentPath != "" || hints.Images[1].RegistryPath != "registry" {
		t.Fatalf("unexpected image hints after normalisation: %#v", hints.Images)
	}
}

func TestHasRootGlobalImagePullSecretsHintIgnoresDependencyOnlyHints(t *testing.T) {
	hints := &types.HintsFile{
		ImagePullSecrets: []types.SecretHint{{SecretArrayPath: "subchart.global.imagePullSecrets"}},
	}
	if HasRootGlobalImagePullSecretsHint(hints) {
		t.Fatal("dependency-only global.imagePullSecrets hint must not count as a root hint")
	}
	hints.ImagePullSecrets = []types.SecretHint{{SecretNamePath: "global.imagePullSecrets.name"}}
	if !HasRootGlobalImagePullSecretsHint(hints) {
		t.Fatal("root global.imagePullSecrets.name hint should be detected")
	}
}
