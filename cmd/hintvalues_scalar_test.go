/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func TestGenerateDeploymentValuesScalarAndSnakeCaseHints(t *testing.T) {
	hints := types.HintsFile{
		Images: []types.ContainerImageHint{
			{
				ParentPath:     "",
				RegistryPath:   "image./",
				RepositoryPath: "image",
				TagPath:        "image.:",
				PackagedImage:  types.ContainerImage{Registry: "zot.kod.test:5000", Repository: "kod/containers/docker.io/istio/pilot", Tag: "1.32.2"},
			},
			{
				ParentPath:     "global.proxy",
				RegistryPath:   "image./",
				RepositoryPath: "image",
				TagPath:        "image.:",
				PackagedImage:  types.ContainerImage{Registry: "zot.kod.test:5000", Repository: "kod/containers/docker.io/istio/proxyv2", Tag: "1.32.2"},
			},
			{
				ParentPath:     "deployment",
				RegistryPath:   "image_name./",
				RepositoryPath: "image_name",
				TagPath:        "image_version",
				PackagedImage:  types.ContainerImage{Registry: "zot.kod.test:5000", Repository: "kod/containers/quay.io/kiali/kiali", Tag: "v2.36.1"},
			},
		},
		ImagePullSecrets: []types.SecretHint{
			{
				SecretArrayPath:   "deployment.image_pull_secrets",
				SecretArrayFormat: types.SecretArrayFormatStrings,
				PackagedSecrets:   []types.SecretReference{},
			},
		},
	}
	containerFileMap := map[string]string{
		"zot.kod.test:5000/kod/containers/docker.io/istio/pilot:1.32.2":   "pilot.tar",
		"zot.kod.test:5000/kod/containers/docker.io/istio/proxyv2:1.32.2": "proxyv2.tar",
		"zot.kod.test:5000/kod/containers/quay.io/kiali/kiali:v2.36.1":    "kiali.tar",
	}
	generated := generateDeploymentValues(hints, containerFileMap, nil, []string{"kod-zot-pull"}, false)
	data, err := yaml.Marshal(generated)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]interface{}{}
	if err := yaml.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}

	if values["image"] != "zot.kod.test:5000/kod/containers/docker.io/istio/pilot:1.32.2" {
		t.Fatalf("unexpected root scalar image value: %#v", values["image"])
	}
	if _, exists := values[""]; exists {
		t.Fatalf("unexpected empty root key in generated values: %#v", values)
	}
	global := values["global"].(map[string]interface{})
	proxy := global["proxy"].(map[string]interface{})
	if proxy["image"] != "zot.kod.test:5000/kod/containers/docker.io/istio/proxyv2:1.32.2" {
		t.Fatalf("unexpected nested scalar proxy image: %#v", proxy)
	}
	deployment := values["deployment"].(map[string]interface{})
	if deployment["image_name"] != "zot.kod.test:5000/kod/containers/quay.io/kiali/kiali" {
		t.Fatalf("unexpected Kiali image_name: %#v", deployment["image_name"])
	}
	if deployment["image_version"] != "v2.36.1" {
		t.Fatalf("unexpected Kiali image_version: %#v", deployment["image_version"])
	}
	secrets, ok := deployment["image_pull_secrets"].([]interface{})
	if !ok || len(secrets) != 1 || secrets[0] != "kod-zot-pull" {
		t.Fatalf("unexpected Kiali image_pull_secrets: %#v", deployment["image_pull_secrets"])
	}
}

func TestGenerateDeploymentValuesObjectPullSecretsUnchanged(t *testing.T) {
	hints := types.HintsFile{
		ImagePullSecrets: []types.SecretHint{
			{SecretArrayPath: "imagePullSecrets", PackagedSecrets: []types.SecretReference{}},
		},
	}
	generated := generateDeploymentValues(hints, nil, nil, []string{"kod-zot-pull"}, false)
	data, err := yaml.Marshal(generated)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]interface{}{}
	if err := yaml.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	secrets := values["imagePullSecrets"].([]interface{})
	first := secrets[0].(map[string]interface{})
	if len(secrets) != 1 || first["name"] != "kod-zot-pull" {
		t.Fatalf("unexpected object imagePullSecrets format: %#v", values["imagePullSecrets"])
	}
}
