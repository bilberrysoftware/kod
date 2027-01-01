/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package types

const (
	KodOCiChartsFormat        = "kod-oci-charts"
	KodOCiChartsFormatVersion = "1"
	KodOCiChartsFileName      = "kod-oci-charts.yaml"
)

// KodOCiCharts records the optional Helm chart OCI references stored in the
// target registry by kod populate. The file is optional inside .kodapp
// archives; old Kod versions ignore it and continue using bundled charts.
type KodOCiCharts struct {
	Format        string               `yaml:"format"`
	FormatVersion string               `yaml:"formatVersion"`
	Registry      KodOCiChartsRegistry `yaml:"registry"`
	Charts        []KodOCiChart        `yaml:"charts"`
}

type KodOCiChartsRegistry struct {
	Host        string `yaml:"host"`
	HelmProject string `yaml:"helmProject"`
}

type KodOCiChart struct {
	Key            string `yaml:"key"`
	Name           string `yaml:"name"`
	Version        string `yaml:"version"`
	Ref            string `yaml:"ref"`
	ManifestDigest string `yaml:"manifestDigest,omitempty"`
	ArchiveSHA256  string `yaml:"archiveSHA256,omitempty"`
}
