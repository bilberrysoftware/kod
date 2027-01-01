/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"
	"path/filepath"

	"kod/internal"
	"kod/types"
)

// validateDeployHelmProject validates the optional deploy --helm-project
// override against .kodapp OCI chart metadata. The recorded helm project is
// always used when the flag is not explicitly set.
func validateDeployHelmProject(flagValue string, changed bool, isKodapp bool, rootFolder string, pkg *types.Package) error {
	if !changed {
		return nil
	}
	if err := validateProjectPathValue(flagValue, "--helm-project"); err != nil {
		return err
	}
	if !isKodapp {
		return fmt.Errorf("--helm-project is only used with .kodapp packages that record OCI Helm chart references")
	}
	doc, err := internal.ParseKodOCiCharts(filepath.Join(rootFolder, types.KodOCiChartsFileName), pkg)
	if err != nil {
		return err
	}
	if doc == nil {
		return fmt.Errorf("--helm-project requires .kodapp OCI Helm chart references (%s); populate must store charts in OCI", types.KodOCiChartsFileName)
	}
	if normaliseProjectPath(flagValue) != doc.Registry.HelmProject {
		return fmt.Errorf("--helm-project %q does not match .kodapp helm project %q", flagValue, doc.Registry.HelmProject)
	}
	return nil
}
