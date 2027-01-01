/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"testing"

	"kod/types"
)

func testKodAppManifestForCmd() types.KodAppMetadata {
	return types.KodAppMetadata{
		Registry: types.KodAppRegistry{Host: "registry.example", Project: "kod/containers"},
		Values:   types.KodAppValues{File: "kod-values.yaml", NoDigests: false},
	}
}

func TestValidateKodAppDeployFlags(t *testing.T) {
	manifest := testKodAppManifestForCmd()
	if err := validateKodAppDeployFlags(manifest, false, "", false, "", false); err != nil {
		t.Fatalf("default flags should be accepted: %v", err)
	}
	if err := validateKodAppDeployFlags(manifest, true, "https://registry.example/", true, "/kod/containers/", false); err != nil {
		t.Fatalf("matching registry/project flags should be accepted: %v", err)
	}
	if err := validateKodAppDeployFlags(manifest, true, "https://other.example", false, "", false); err == nil {
		t.Fatal("expected mismatched registry flag rejection")
	}
	if err := validateKodAppDeployFlags(manifest, false, "", true, "other/project", false); err == nil {
		t.Fatal("expected mismatched project flag rejection")
	}
	if err := validateKodAppDeployFlags(manifest, false, "", false, "", true); err == nil {
		t.Fatal("expected conflicting --no-digests rejection")
	}
	manifest.Values.NoDigests = true
	if err := validateKodAppDeployFlags(manifest, false, "", false, "", true); err != nil {
		t.Fatalf("matching --no-digests should be accepted: %v", err)
	}
}
