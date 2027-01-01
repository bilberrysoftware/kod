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

	"gopkg.in/yaml.v3"
)

func TestTraefikDeploymentImagePullSecretsHint(t *testing.T) {
	result := processFixtureChart(t, "traefik-pullsecrets")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	assertImageSetEqual(t, containerList.Containers, []types.ContainerImage{img("docker.io", "traefik", "v3.8.3")}, "traefik image")
	gotSecrets := []string{}
	for _, secretHint := range result.HintsFile.ImagePullSecrets {
		gotSecrets = append(gotSecrets, secretHint.SecretArrayPath)
	}
	wantSecrets := []string{"global.imagePullSecrets", "imagePullSecrets", "deployment.imagePullSecrets"}
	if !reflect.DeepEqual(gotSecrets, wantSecrets) {
		t.Fatalf("pull secret paths = %#v, want %#v", gotSecrets, wantSecrets)
	}
}

func TestAppendImagePullSecretsHintVariants(t *testing.T) {
	hints := &types.HintsFile{}
	AppendImagePullSecretsHint([]interface{}{"first", map[string]interface{}{"name": "second"}}, "deployment.imagePullSecrets", hints)
	if len(hints.ImagePullSecrets) != 1 || hints.ImagePullSecrets[0].SecretArrayPath != "deployment.imagePullSecrets" {
		t.Fatalf("unexpected array secret hint: %#v", hints.ImagePullSecrets)
	}
	wantRefs := []types.SecretReference{{Name: "first"}, {Name: "second"}}
	if !reflect.DeepEqual(hints.ImagePullSecrets[0].PackagedSecrets, wantRefs) {
		t.Fatalf("array secret refs = %#v, want %#v", hints.ImagePullSecrets[0].PackagedSecrets, wantRefs)
	}
	AppendImagePullSecretsHint(map[string]interface{}{"name": "enabled-secret", "enabled": true}, "image.imagePullSecrets", hints)
	if len(hints.ImagePullSecrets) != 2 || hints.ImagePullSecrets[1].SecretNamePath != "image.imagePullSecrets.name" || hints.ImagePullSecrets[1].EnabledFlagPath != "image.imagePullSecrets.enabled" {
		t.Fatalf("unexpected map secret hint: %#v", hints.ImagePullSecrets)
	}
}

func TestRedisOperatorImageNameTagAndInitContainerDetection(t *testing.T) {
	result := processFixtureChart(t, "redis-operator")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	expected := []types.ContainerImage{
		img("quay.io", "opstree/redis-operator", "0.28.1"),
		img("quay.io", "opstree/redis-operator", "v0.28.1"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "redis operator images")
	if len(result.HintsFile.Images) != 2 {
		t.Fatalf("expected operator and init-container hints, got %#v", result.HintsFile.Images)
	}
	hintsByTagPath := map[string]types.ContainerImageHint{}
	for _, hint := range result.HintsFile.Images {
		if hint.ParentPath != "redisOperator" || hint.RegistryPath != "imageName./" || hint.RepositoryPath != "imageName" {
			t.Fatalf("unexpected redis hint paths: %#v", hint)
		}
		hintsByTagPath[hint.TagPath] = hint
	}
	if hintsByTagPath["imageTag"].PackagedImage.Tag != "0.28.1" || hintsByTagPath["initContainerImageTag"].PackagedImage.Tag != "v0.28.1" {
		t.Fatalf("unexpected redis operator tags: %#v", hintsByTagPath)
	}
	if len(result.HintsFile.ImagePullSecrets) != 1 || result.HintsFile.ImagePullSecrets[0].SecretArrayPath != "redisOperator.imagePullSecrets" {
		t.Fatalf("expected redisOperator.imagePullSecrets hint, got %#v", result.HintsFile.ImagePullSecrets)
	}
}

func TestRedisOperatorMissingTagsDefaultToAppVersion(t *testing.T) {
	chartDef := types.HelmChart{Name: "redis-operator", Version: "1.0.0", AppVersion: "1.2.3"}
	valuesMap := map[string]interface{}{
		"redisOperator": map[string]interface{}{
			"imageName":             "quay.io/opstree/redis-operator",
			"initContainerImageTag": "",
		},
	}
	containers := []types.ContainerImage{}
	hints := types.HintsFile{}
	if err := FindContainerImagesByImageNameAndTag(chartDef, "", &valuesMap, &containers, &hints); err != nil {
		t.Fatalf("unexpected detection error: %v", err)
	}
	if len(hints.Images) != 2 {
		t.Fatalf("expected two image hints, got %#v", hints.Images)
	}
	for _, hint := range hints.Images {
		if hint.PackagedImage.Tag != "1.2.3" {
			t.Fatalf("expected appVersion default tag 1.2.3, got %#v", hint)
		}
	}
}

func TestKeycloakxNumericImageTagDoesNotPanic(t *testing.T) {
	result := processFixtureChart(t, "keycloakx")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	expected := []types.ContainerImage{
		img("docker.io", "busybox", "1.37"),
		img("docker.io", "selenium/standalone-chromium", "147.0"),
		img("quay.io", "keycloak/keycloak", "26.8.3"),
	}
	assertImageSetEqual(t, containerList.Containers, expected, "keycloakx images with numeric image tag")
}

func TestLokiNullGlobalImageRegistryDetection(t *testing.T) {
	valuesBytes, err := os.ReadFile(filepath.Join("testdata", "baseline", "loki", "values.yaml"))
	if err != nil {
		t.Fatalf("failed to read loki fixture values: %v", err)
	}
	valuesMap := map[string]interface{}{}
	if err := yaml.Unmarshal(valuesBytes, &valuesMap); err != nil {
		t.Fatalf("failed to parse loki fixture values: %v", err)
	}
	if override := FindGlobalImageRegistryOverride(valuesMap); override != "" {
		t.Fatalf("expected null loki global.imageRegistry to be ignored, got %q", override)
	}
	result := processBaselineChart(t, "loki")
	containerList := types.ContainerImageList{}
	PopulateContainerList(&containerList, &result)
	if len(containerList.Containers) != 5 {
		t.Fatalf("expected 5 loki images with null global.imageRegistry, got %d", len(containerList.Containers))
	}
	foundLoki := false
	foundMinio := false
	for _, container := range containerList.Containers {
		if container.Registry == "docker.io" && container.Repository == "grafana/loki" && container.Tag == "3.6.11" {
			foundLoki = true
		}
		if container.Registry == "quay.io" && container.Repository == "minio/minio" {
			foundMinio = true
		}
	}
	if !foundLoki || !foundMinio {
		t.Fatalf("loki/minio images misdetected with null global.imageRegistry: %#v", containerList.Containers)
	}
}
