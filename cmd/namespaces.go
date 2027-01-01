/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"
	"strings"

	"kod/internal"
	"kod/types"
)

func packageDeploymentIdentity(kodPackage types.Package, deploymentName string) string {
	if kodPackage.Type == "helmfile" {
		return kodPackage.Name
	}
	return strings.TrimSpace(deploymentName)
}

func applyDeployNamespaces(tmpFolder string, kodPackage types.Package, deploymentName string) error {
	namespaces, err := internal.LoadNamespacesFromPackageDir(tmpFolder)
	if err != nil {
		return err
	}
	if namespaces == nil {
		return nil
	}
	identity := packageDeploymentIdentity(kodPackage, deploymentName)
	fmt.Println("Applying namespace configuration before Helm/Helmfile execution")
	return internal.ApplyNamespaceConfiguration(namespaces.Namespaces, internal.NamespaceOwnership{
		PackageName:        kodPackage.Name,
		PackageVersion:     kodPackage.Version,
		DeploymentIdentity: identity,
	})
}
