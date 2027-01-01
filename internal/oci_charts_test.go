/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/types"
)

func testHelmfilePackageForCharts() *types.Package {
	return &types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          "amd64",
		Type:          "helmfile",
		Name:          "demo",
		Version:       "1.0.0",
		Helmfile: &types.HelmfilePackage{
			File: "helmfile/helmfile.yaml",
			Charts: []types.HelmfileChart{
				{Key: "app-1.0.0", Name: "app", Version: "1.0.0"},
				{Key: "sidecar-2.0.0", Name: "sidecar", Version: "2.0.0"},
			},
			Releases: []types.HelmfileRelease{{Name: "app", ChartKey: "app-1.0.0", ChartVersion: "1.0.0"}},
		},
	}
}

func validKodOCiChartsDoc() *types.KodOCiCharts {
	return &types.KodOCiCharts{
		Format:        types.KodOCiChartsFormat,
		FormatVersion: types.KodOCiChartsFormatVersion,
		Registry:      types.KodOCiChartsRegistry{Host: "registry.example.com", HelmProject: "kod/charts"},
		Charts: []types.KodOCiChart{
			{Key: "app-1.0.0", Name: "app", Version: "1.0.0", Ref: "oci://registry.example.com/kod/charts/app", ManifestDigest: "sha256:" + strings.Repeat("a", 64), ArchiveSHA256: strings.Repeat("b", 64)},
			{Key: "sidecar-2.0.0", Name: "sidecar", Version: "2.0.0", Ref: "oci://registry.example.com/kod/charts/sidecar"},
		},
	}
}

func TestValidateKodOCiCharts(t *testing.T) {
	pkg := testHelmfilePackageForCharts()
	if err := ValidateKodOCiCharts(validKodOCiChartsDoc(), pkg); err != nil {
		t.Fatalf("valid chart metadata rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*types.KodOCiCharts)
		want   string
	}{
		{"bad format", func(d *types.KodOCiCharts) { d.Format = "other" }, "format"},
		{"bad version", func(d *types.KodOCiCharts) { d.FormatVersion = "2" }, "formatVersion"},
		{"bad host", func(d *types.KodOCiCharts) { d.Registry.Host = "https://registry.example.com" }, "registry.host"},
		{"bad project", func(d *types.KodOCiCharts) { d.Registry.HelmProject = "../charts" }, "helmProject"},
		{"duplicate key", func(d *types.KodOCiCharts) { d.Charts = append(d.Charts, d.Charts[0]) }, "duplicate chart key"},
		{"unknown key", func(d *types.KodOCiCharts) { d.Charts[0].Key = "missing-1.0.0" }, "not present"},
		{"name mismatch", func(d *types.KodOCiCharts) { d.Charts[0].Name = "other" }, "name/version"},
		{"bad ref scheme", func(d *types.KodOCiCharts) { d.Charts[0].Ref = "https://registry.example.com/kod/charts/app" }, "oci://"},
		{"bad ref path", func(d *types.KodOCiCharts) { d.Charts[0].Ref = "oci://registry.example.com/other/app" }, "must be oci://"},
		{"bad manifest digest", func(d *types.KodOCiCharts) { d.Charts[0].ManifestDigest = "sha256:abc" }, "manifestDigest"},
		{"bad archive sha", func(d *types.KodOCiCharts) { d.Charts[0].ArchiveSHA256 = "xyz" }, "archiveSHA256"},
		{"missing chart", func(d *types.KodOCiCharts) { d.Charts = d.Charts[:1] }, "missing chart key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := validKodOCiChartsDoc()
			tc.mutate(doc)
			err := ValidateKodOCiCharts(doc, pkg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestParseKodOCiChartsRejectsUnknownFieldsAndSupportsMissing(t *testing.T) {
	pkg := testHelmfilePackageForCharts()
	missing, err := ParseKodOCiCharts(filepath.Join(t.TempDir(), "kod-oci-charts.yaml"), pkg)
	if err != nil || missing != nil {
		t.Fatalf("missing metadata should return nil,nil: %#v, %v", missing, err)
	}
	path := filepath.Join(t.TempDir(), "kod-oci-charts.yaml")
	data := []byte("format: kod-oci-charts\nformatVersion: \"1\"\nregistry:\n  host: registry.example.com\n  helmProject: kod/charts\ncharts:\n  - key: app-1.0.0\n    name: app\n    version: 1.0.0\n    ref: oci://registry.example.com/kod/charts/app\n  - key: sidecar-2.0.0\n    name: sidecar\n    version: 2.0.0\n    ref: oci://registry.example.com/kod/charts/sidecar\nunknown: true\n")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKodOCiCharts(path, pkg); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown field rejection, got %v", err)
	}
}

func TestSingleChartKeyAndMetadata(t *testing.T) {
	pkg := &types.Package{Format: types.KodpkgFormat, FormatVersion: types.KodpkgFormatVersion, Arch: "amd64", Type: "helm", Name: "demo", Version: "1.2.3"}
	if SingleChartKey(pkg) != "demo-1.2.3" {
		t.Fatalf("unexpected single chart key %q", SingleChartKey(pkg))
	}
	doc := &types.KodOCiCharts{
		Format:        types.KodOCiChartsFormat,
		FormatVersion: types.KodOCiChartsFormatVersion,
		Registry:      types.KodOCiChartsRegistry{Host: "registry.example.com", HelmProject: "kod/charts"},
		Charts: []types.KodOCiChart{{
			Key:     "demo-1.2.3",
			Name:    "demo",
			Version: "1.2.3",
			Ref:     "oci://registry.example.com/kod/charts/demo",
		}},
	}
	if err := ValidateKodOCiCharts(doc, pkg); err != nil {
		t.Fatalf("valid single chart metadata rejected: %v", err)
	}
}
