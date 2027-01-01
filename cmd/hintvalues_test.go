/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import "testing"

func TestHintLeafContentMapMergesExistingKeys(t *testing.T) {
	valuesFile := map[string]interface{}{}
	first := hintLeafContentMap(valuesFile, "redisOperator")
	first["imageName"] = "registry.example/opstree/redis-operator"
	first["imageTag"] = "v1.2.3"
	valuesFile["redisOperator"] = first

	second := hintLeafContentMap(valuesFile, "redisOperator")
	second["initContainerImageTag"] = "v1.2.4"
	valuesFile["redisOperator"] = second

	merged, ok := valuesFile["redisOperator"].(map[string]string)
	if !ok {
		t.Fatalf("expected map[string]string leaf content, got %T", valuesFile["redisOperator"])
	}
	if merged["imageName"] != "registry.example/opstree/redis-operator" || merged["imageTag"] != "v1.2.3" || merged["initContainerImageTag"] != "v1.2.4" {
		t.Fatalf("merged leaf content lost keys: %#v", merged)
	}
}

func TestHintNestedMapConvertsExistingStringMap(t *testing.T) {
	valuesFile := map[string]interface{}{}
	leaf := hintLeafContentMap(valuesFile, "redisOperator")
	leaf["imageName"] = "registry.example/opstree/redis-operator"
	leaf["imageTag"] = "v1.2.3"
	valuesFile["redisOperator"] = leaf

	nested, ok := hintNestedMap(valuesFile, "redisOperator")
	if !ok {
		t.Fatal("expected string map to be converted for nested imagePullSecrets")
	}
	nested["imagePullSecrets"] = []string{"secret"}
	converted, ok := valuesFile["redisOperator"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected map[string]interface{} after conversion, got %T", valuesFile["redisOperator"])
	}
	if converted["imageName"] != "registry.example/opstree/redis-operator" || converted["imageTag"] != "v1.2.3" {
		t.Fatalf("conversion lost image keys: %#v", converted)
	}
}
