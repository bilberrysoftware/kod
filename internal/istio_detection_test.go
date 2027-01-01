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

func processS03Fixture(t *testing.T, chartName string, detectionValueFiles []string, detectionValueMaps []map[string]interface{}) types.HelmChartProcessingResult {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", chartName))
	if err != nil {
		t.Fatalf("failed to resolve fixture path: %v", err)
	}
	result := types.HelmChartProcessingResult{}
	_, _, err = ProcessChartFolderWithDetectionValues(nil, detectionValueFiles, detectionValueMaps, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatalf("failed to process fixture %s: %v", chartName, err)
	}
	return result
}

func TestIstioHubTagScalarImageDetection(t *testing.T) {
	result := processS03Fixture(t, "istio-scalar-images", nil, nil)
	containers := types.ContainerImageList{}
	PopulateContainerList(&containers, &result)
	assertImageSetEqual(t, containers.Containers, []types.ContainerImage{
		img("docker.io", "istio/pilot", "1.32.2"),
		img("docker.io", "istio/proxyv2", "1.32.2"),
	}, "Istio scalar image detection")

	if len(result.HintsFile.Images) != 3 {
		t.Fatalf("expected 3 Istio scalar image hints, got %d: %#v", len(result.HintsFile.Images), result.HintsFile.Images)
	}
	expected := map[string]string{
		"":                  "pilot",
		"global.proxy":      "proxyv2",
		"global.proxy_init": "proxyv2",
	}
	for hintParent, imageName := range expected {
		found := false
		for _, hint := range result.HintsFile.Images {
			if hint.ParentPath == hintParent && hint.RepositoryPath == "image" {
				found = true
				if hint.RegistryPath != "image./" || hint.TagPath != "image.:" || hint.DigestPath != "" {
					t.Fatalf("unexpected scalar hint paths for %q: %#v", hintParent, hint)
				}
				if hint.PackagedImage.Registry != "docker.io" || hint.PackagedImage.Repository != "istio/"+imageName || hint.PackagedImage.Tag != "1.32.2" {
					t.Fatalf("unexpected scalar hint image for %q: %#v", hintParent, hint.PackagedImage)
				}
			}
		}
		if !found {
			t.Fatalf("missing scalar hint for parent %q: %#v", hintParent, result.HintsFile.Images)
		}
	}
	if len(result.HintsFile.ImagePullSecrets) != 1 || result.HintsFile.ImagePullSecrets[0].SecretArrayPath != "global.imagePullSecrets" || result.HintsFile.ImagePullSecrets[0].SecretArrayFormat != types.SecretArrayFormatStrings {
		t.Fatalf("expected template-inferred string global.imagePullSecrets hint, got %#v", result.HintsFile.ImagePullSecrets)
	}
}

func TestGatewayDetectionValuesSuppliedByReleaseValues(t *testing.T) {
	defaultResult := processS03Fixture(t, "gateway-release-values", nil, nil)
	if len(defaultResult.HintsFile.Images) != 0 {
		t.Fatalf("gateway chart defaults should not contain detectable images: %#v", defaultResult.HintsFile.Images)
	}

	releaseValues, err := filepath.Abs(filepath.Join("testdata", "charts", "gateway-release-values", "release-values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	result := processS03Fixture(t, "gateway-release-values", []string{releaseValues}, nil)
	containers := types.ContainerImageList{}
	PopulateContainerList(&containers, &result)
	assertImageSetEqual(t, containers.Containers, []types.ContainerImage{
		img("docker.io", "istio/proxyv2", "1.32.2"),
	}, "gateway release values detection")
	if len(result.HintsFile.Images) != 1 {
		t.Fatalf("expected one gateway proxy hint, got %#v", result.HintsFile.Images)
	}
	hint := result.HintsFile.Images[0]
	if hint.ParentPath != "global.proxy" || hint.RepositoryPath != "image" || hint.RegistryPath != "image./" || hint.TagPath != "image.:" {
		t.Fatalf("unexpected gateway proxy hint: %#v", hint)
	}
}

func TestKialiSnakeCaseImageAndPullSecretDetection(t *testing.T) {
	result := processS03Fixture(t, "kiali-snake-images", nil, nil)
	containers := types.ContainerImageList{}
	PopulateContainerList(&containers, &result)
	assertImageSetEqual(t, containers.Containers, []types.ContainerImage{
		img("quay.io", "kiali/kiali", "v2.36.1"),
	}, "Kiali snake_case image detection")

	if len(result.HintsFile.Images) != 1 {
		t.Fatalf("expected one Kiali image hint, got %#v", result.HintsFile.Images)
	}
	hint := result.HintsFile.Images[0]
	if hint.ParentPath != "deployment" || hint.RegistryPath != "image_name./" || hint.RepositoryPath != "image_name" || hint.TagPath != "image_version" || hint.DigestPath != "" {
		t.Fatalf("unexpected Kiali image hint: %#v", hint)
	}
	if len(result.HintsFile.ImagePullSecrets) != 1 {
		t.Fatalf("expected one Kiali pull-secret hint, got %#v", result.HintsFile.ImagePullSecrets)
	}
	secretHint := result.HintsFile.ImagePullSecrets[0]
	if secretHint.SecretArrayPath != "deployment.image_pull_secrets" || secretHint.SecretArrayFormat != types.SecretArrayFormatStrings {
		t.Fatalf("unexpected Kiali pull-secret hint: %#v", secretHint)
	}
}

func TestAppendStringImagePullSecretsHintParsesStringList(t *testing.T) {
	hints := types.HintsFile{}
	AppendStringImagePullSecretsHint([]interface{}{"first-secret", map[string]interface{}{"name": "second-secret"}}, "deployment.image_pull_secrets", &hints)
	if len(hints.ImagePullSecrets) != 1 {
		t.Fatalf("expected one pull-secret hint, got %#v", hints.ImagePullSecrets)
	}
	hint := hints.ImagePullSecrets[0]
	if hint.SecretArrayFormat != types.SecretArrayFormatStrings || len(hint.PackagedSecrets) != 2 || hint.PackagedSecrets[0].Name != "first-secret" || hint.PackagedSecrets[1].Name != "second-secret" {
		t.Fatalf("unexpected string pull-secret parsing: %#v", hint)
	}
}
