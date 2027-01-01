/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"strings"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func TestGeneratedPackageAndComplianceMetadataFormats(t *testing.T) {
	pkg := newPackageDefinition(types.HelmChart{Name: "demo", Version: "1.0.0"}, []types.ContainerImage{}, "arm64")
	pkgBytes, err := yaml.Marshal(pkg)
	if err != nil {
		t.Fatal(err)
	}
	pkgYAML := string(pkgBytes)
	if !strings.Contains(pkgYAML, "format: kod-package") || !strings.Contains(pkgYAML, `formatVersion: "1"`) && !strings.Contains(pkgYAML, "formatVersion: 1") {
		t.Fatalf("kod-package metadata missing format fields:\n%s", pkgYAML)
	}
	if !strings.Contains(pkgYAML, "arch: arm64") {
		t.Fatalf("kod-package metadata missing target arch:\n%s", pkgYAML)
	}
	report := newComplianceReport("2026-12-29T16:00:00Z", nil)
	reportBytes, err := yaml.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	reportYAML := string(reportBytes)
	if !strings.Contains(reportYAML, "format: kod-compliance-report") || !strings.Contains(reportYAML, "formatVersion: \"1\"") && !strings.Contains(reportYAML, "formatVersion: 1") {
		t.Fatalf("compliance metadata missing format fields:\n%s", reportYAML)
	}
}
