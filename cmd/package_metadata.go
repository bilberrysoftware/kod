package cmd

import (
	"runtime"

	"kod/types"
)

func newPackageDefinition(chartDef types.HelmChart, containers []types.ContainerImage) types.Package {
	return types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          runtime.GOARCH,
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
