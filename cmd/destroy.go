/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"kod/internal"
	"kod/types"

	"github.com/spf13/cobra"
)

var destroyPackagePath string
var destroyDeploymentName string
var destroyNamespace string
var destroyValuesFiles []string
var destroyOutputCommandsOnly bool

var destroyCmd = &cobra.Command{
	Use:   "destroy",
	Short: "Destroys Kod deployments and their Kod-created namespaces",
	Args:  cobra.NoArgs,
	Long: `Destroys releases for a .kodpkg, .kodoci or .kodapp deployment and then removes
only namespaces carrying the full Kod ownership labels for that package and deployment.

Chart packages take -p/-d/-n and run helm uninstall for the named release in the target
namespace. Helmfile packages take -p and the same -f/--values state-values overrides used
at deploy; Kod rebuilds the offline Helmfile state and runs helmfile destroy with
--skip-deps --skip-refresh, preserving the Helmfile's reverse release order and hooks.
-d and explicit -n are rejected for Helmfile packages.

Release removal happens first; a failed teardown aborts before any namespace is deleted,
while a missing chart release is treated as already removed. Kod then lists namespaces
matching app.kubernetes.io/managed-by=kod, app.kubernetes.io/name=<package> and
app.kubernetes.io/instance=<deployment identity> and deletes only those. It never falls
back to the package's kod-namespaces.yaml list, so pre-existing or unlabelled namespaces
are preserved.

With --output-commands-only, stdout contains only the mutating helm/helmfile
uninstall or destroy command and the single kubectl delete namespace command
using the full Kod ownership selector; no read-only listing or cluster mutation
is performed.`,
	Example: `  kod destroy -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg -d demo -n demo
  kod destroy -p /tmp/kod-demo-1.0.0-linux-amd64.kodapp -d demo -n demo
  kod destroy -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg
  kod destroy -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg -f helmfile-state-values.yaml`,
	Run: func(cmd *cobra.Command, args []string) {
		if helmModeErr := configureHelmMode(destroyHelm4); helmModeErr != nil {
			internal.Errorln("Error:", helmModeErr)
			os.Exit(1)
		}
		if destroyOutputCommandsOnly {
			if err := runDestroyEmit(destroyInputs{
				PackagePath:    destroyPackagePath,
				DeploymentName: destroyDeploymentName,
				Namespace:      destroyNamespace,
				NamespaceSet:   cmd.Flags().Changed("namespace"),
				ValuesFiles:    destroyValuesFiles,
			}); err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				os.Exit(1)
			}
			return
		}
		if err := validateDestroyInputs(destroyInputs{
			PackagePath:    destroyPackagePath,
			DeploymentName: destroyDeploymentName,
			Namespace:      destroyNamespace,
			NamespaceSet:   cmd.Flags().Changed("namespace"),
			ValuesFiles:    destroyValuesFiles,
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := verifyPackageForCommand(destroyPackagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}
		for _, tool := range []string{"kubectl"} {
			if !internal.CommandExists(tool) {
				fmt.Println(tool, "not installed. Cannot proceed. Exiting.")
				os.Exit(1)
			}
		}
		if _, helmPathErr := exec.LookPath(helmBinary()); helmPathErr != nil {
			fmt.Println("helm not installed (or requested --helm4 binary unavailable). Cannot proceed. Exiting.")
			os.Exit(1)
		}
		tmpFolder, kodPackage, cleanup, err := unpackDestroyInput(destroyPackagePath)
		if cleanup != nil {
			defer cleanup()
		}
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := destroyPackage(tmpFolder, kodPackage, destroyDeploymentName, destroyNamespace, cmd.Flags().Changed("namespace"), destroyValuesFiles); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		internal.Successln("Done.")
	},
}

func unpackDestroyInput(packagePath string) (string, types.Package, func(), error) {
	lower := strings.ToLower(strings.TrimSpace(packagePath))
	if strings.HasSuffix(lower, ".kodapp") {
		appTempDir, err := os.MkdirTemp("", "kod-destroy-app-*")
		if err != nil {
			return "", types.Package{}, nil, fmt.Errorf("failed creating temporary .kodapp directory: %w", err)
		}
		cleanup := func() { _ = os.RemoveAll(appTempDir) }
		appResult, err := internal.ExtractKodApp(packagePath, appTempDir)
		if err != nil {
			return "", types.Package{}, cleanup, fmt.Errorf("error preparing .kodapp input: %w", err)
		}
		kodPackage, _, err := loadPackageAndHints(appResult.RootFolder)
		if err != nil {
			return "", types.Package{}, cleanup, err
		}
		if err := internal.ValidateKodAppMetadataAgainstPackage(&appResult.Metadata, &kodPackage); err != nil {
			return "", types.Package{}, cleanup, fmt.Errorf("error validating .kodapp metadata against package: %w", err)
		}
		if err := internal.ValidateKodPackageLocalAgainstPackage(&appResult.Local, &kodPackage); err != nil {
			return "", types.Package{}, cleanup, fmt.Errorf("error validating .kodapp local overlay against package: %w", err)
		}
		return appResult.RootFolder, kodPackage, cleanup, nil
	}
	resolvedPackagePath, cleanupInput, err := resolveKodpkgInput(packagePath)
	if err != nil {
		return "", types.Package{}, nil, fmt.Errorf("error preparing package input: %w", err)
	}
	defer cleanupInput()
	tmpFolder, err := internal.DoUnpack(context.Background(), resolvedPackagePath, true)
	if err != nil {
		return "", types.Package{}, nil, fmt.Errorf("error performing unpack: %w", err)
	}
	cleanupInput()
	kodPackage, _, err := loadPackageAndHints(tmpFolder)
	if err != nil {
		return "", types.Package{}, nil, err
	}
	return tmpFolder, kodPackage, nil, nil
}

func uninstallChartRelease(deploymentName, namespace string) error {
	cmd := exec.Command(helmBinary(), "uninstall", deploymentName, "--namespace", namespace, "--ignore-not-found")
	internal.ConfigureCommand(cmd)
	fmt.Println("Executing", cmd.String())
	var output internal.SaveOutput
	var stderr strings.Builder
	cmd.Stdout = &output
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(output.String() + " " + stderr.String())
		return fmt.Errorf("helm uninstall failed for release %q in namespace %q: %v: %s", deploymentName, namespace, err, detail)
	}
	return nil
}

func runHelmfileDestroy(statePath string, deployValuesFiles []string) error {
	args := []string{"destroy", "--file", statePath, "--skip-deps", "--skip-refresh", "--concurrency", "1"}
	if activeHelm4 {
		args = append(args, "--helm-binary", helmBinary())
	}
	for _, valuesFile := range deployValuesFiles {
		args = append(args, "--state-values-file", valuesFile)
	}
	cmd := exec.Command("helmfile", args...)
	internal.ConfigureCommand(cmd)
	fmt.Println("Executing", cmd.String())
	var output internal.SaveOutput
	var stderr strings.Builder
	cmd.Stdout = &output
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(output.String() + " " + stderr.String())
		return fmt.Errorf("helmfile destroy failed: %v: %s", err, detail)
	}
	return nil
}

func destroyPackage(tmpFolder string, kodPackage types.Package, deploymentName, namespace string, namespaceSet bool, stateValuesFiles []string) error {
	if kodPackage.Type == "helmfile" {
		if err := validateHelmfileDeployFlags(namespaceSet, deploymentName); err != nil {
			return err
		}
		if err := internal.CheckHelmfileVersion(); err != nil {
			return err
		}
		statePath, err := writeOfflineHelmfile(tmpFolder, kodPackage, nil)
		if err != nil {
			return err
		}
		if err := runHelmfileDestroy(statePath, stateValuesFiles); err != nil {
			return err
		}
	} else {
		if strings.TrimSpace(deploymentName) == "" {
			return errors.New("-d/--deployment is required for helm packages")
		}
		if err := uninstallChartRelease(deploymentName, namespace); err != nil {
			return err
		}
	}
	identity := packageDeploymentIdentity(kodPackage, deploymentName)
	if err := internal.DeleteOwnedNamespaces(internal.NamespaceOwnership{
		PackageName:        kodPackage.Name,
		PackageVersion:     kodPackage.Version,
		DeploymentIdentity: identity,
	}); err != nil {
		return err
	}
	return nil
}

func init() {
	rootCmd.AddCommand(destroyCmd)
	destroyCmd.Flags().StringVarP(&destroyPackagePath, "package", "p", "", ".kodpkg, .kodoci or .kodapp file to destroy")
	destroyCmd.Flags().StringVarP(&destroyDeploymentName, "deployment", "d", "", "Deployment release name for a single Helm chart (rejected for Helmfile packages)")
	destroyCmd.Flags().StringVarP(&destroyNamespace, "namespace", "n", "default", "Target Kubernetes namespace for a chart package (rejected when explicitly set for Helmfile packages)")
	destroyCmd.Flags().BoolVar(&destroyOutputCommandsOnly, "output-commands-only", false, "Print only the mutating shell commands Kod would execute; do not execute them")
	destroyCmd.Flags().StringArrayVarP(&destroyValuesFiles, "values", "f", []string{}, "Helmfile state-values override file(s), matching those used at deploy")
	destroyCmd.Flags().BoolVar(&destroyHelm4, "helm4", false, "Use a separate Helm v4 executable (KOD_HELM4_BIN or helm4 on PATH) instead of the default Helm 3")
}
