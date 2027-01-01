/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"kod/types"
)

func newPackageDefinition(chartDef types.HelmChart, containers []types.ContainerImage, arch string) types.Package {
	return types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          arch,
		Name:          chartDef.Name,
		Version:       chartDef.Version,
		Type:          "helm",
		Sources:       chartDef.Sources,
		Containers:    containers,
	}
}

func newComplianceReport(generated string, warnings []types.ComplianceWarning) types.ComplianceReport {
	return types.ComplianceReport{
		Format:             types.KodComplianceReportFormat,
		FormatVersion:      types.KodComplianceReportFormatVersion,
		GeneratedBy:        "kod",
		Generated:          generated,
		ComplianceWarnings: warnings,
	}
}
