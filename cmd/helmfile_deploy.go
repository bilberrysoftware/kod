/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"os"
	"strings"

	"kod/internal"
	"kod/types"
)

func executeHelmfileDeployment(tmpFolder string, kodPackage types.Package, chartHints []helmfileChartHints, generatedValues map[string]string, deployValuesFiles []string, additionalImagePullSecrets []string, createSecret bool, skipInstall bool, cleanup bool, namespaceChanged bool, deploymentName string) error {
	if err := validateHelmfileDeployFlags(namespaceChanged, deploymentName); err != nil {
		return err
	}
	if err := internal.CheckHelmfileVersion(); err != nil {
		return err
	}
	statePath, err := writeOfflineHelmfile(tmpFolder, kodPackage, generatedValues)
	if err != nil {
		return err
	}
	if skipInstall {
		fmt.Println("Skipping final helmfile deployment due to command line flag --no-install")
		if cleanup {
			_ = os.RemoveAll(tmpFolder)
		}
		return nil
	}
	if createSecret {
		if len(additionalImagePullSecrets) == 0 {
			fmt.Println("WARNING: Skipping secret creation as no -s secret option was provided as the name")
		} else if err := createHelmfileNamespacesAndSecrets(kodPackage, additionalImagePullSecrets); err != nil {
			return err
		}
	}
	fmt.Println("Executing helmfile sync for Helmfile package", kodPackage.Name, kodPackage.Version)
	if err := runHelmfileSync(statePath, deployValuesFiles); err != nil {
		return err
	}
	if cleanup {
		fmt.Println("Cleaning up temporary folder", tmpFolder)
		if err := os.RemoveAll(tmpFolder); err != nil {
			fmt.Println("WARNING: Error deleting temporary folder for deployment. Folder:", tmpFolder, "Error:", err)
		}
	}
	return nil
}

func deployHelmfileFromKodapp(tmpFolder string, kodPackage types.Package, valuesFile string, additionalImagePullSecrets []string, deployValuesFiles []string, createSecret bool, skipInstall bool, cleanup bool, namespaceChanged bool, deploymentName string) error {
	chartHints, err := loadHelmfileChartHints(tmpFolder, kodPackage)
	if err != nil {
		return err
	}
	valuesDoc, err := loadValuesFile(valuesFile)
	if err != nil {
		return fmt.Errorf("error reading .kodapp helmfile values file: %w", err)
	}
	generatedValues, err := writeHelmfileChartValuesFromMapping(tmpFolder, chartHints, valuesDoc, additionalImagePullSecrets)
	if err != nil {
		return err
	}
	return executeHelmfileDeployment(tmpFolder, kodPackage, chartHints, generatedValues, deployValuesFiles, additionalImagePullSecrets, createSecret, skipInstall, cleanup, namespaceChanged, deploymentName)
}

func deployHelmfileFromPackage(tmpFolder string, kodPackage types.Package, combinedHints types.HintsFile, containerFileMap, fallbackTagPaths map[string]string, additionalImagePullSecrets []string, deployValuesFiles []string, noDigests bool, createSecret bool, skipInstall bool, cleanup bool, namespaceChanged bool, deploymentName string) error {
	chartHints, err := splitHelmfileHints(tmpFolder, kodPackage, combinedHints)
	if err != nil {
		return err
	}
	generatedValues, _, err := writeHelmfileChartValuesFromHints(tmpFolder, chartHints, containerFileMap, fallbackTagPaths, additionalImagePullSecrets, noDigests)
	if err != nil {
		return err
	}
	return executeHelmfileDeployment(tmpFolder, kodPackage, chartHints, generatedValues, deployValuesFiles, additionalImagePullSecrets, createSecret, skipInstall, cleanup, namespaceChanged, deploymentName)
}

func helmfileDeployValuesSummary(kodPackage types.Package) string {
	if kodPackage.Helmfile == nil {
		return ""
	}
	names := make([]string, 0, len(kodPackage.Helmfile.Releases))
	for _, release := range kodPackage.Helmfile.Releases {
		names = append(names, release.Name)
	}
	return strings.Join(names, ", ")
}
