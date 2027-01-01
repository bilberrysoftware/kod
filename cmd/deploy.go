/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"fmt"
	"kod/internal"
	"kod/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/spf13/cobra"
)

var skipInstall = false
var deployOutputCommandsOnly = false
var cleanup = false
var insecureNoVerify = false
var helmWait = false
var createSecret = false
var noDigests = false
var deployAllowLatestTag = false
var deployTargetOS string
var deployTargetArch string
var deploymentName = ""
var targetNamespace = ""
var registryUrl = ""
var projectFolder = ""
var deployHelmProject string
var valuesFiles []string
var additionalImagePullSecrets []string

// deployCmd represents the deploy command
var deployCmd = &cobra.Command{
	Use:   "deploy",
	Short: "Deploys a kod package to Kubernetes",
	Args:  cobra.NoArgs,
	Long: `Deploys a kod package or .kodapp deployment record to Kubernetes.

For .kodpkg and .kodoci inputs the command first uses skopeo to install all containers
into your local container registry, then performs a helm upgrade --install on the package.
.kodoci wrappers are validated and their exact inner .kodpkg is extracted temporarily.
For .kodapp inputs created by 'kod populate' the images are already in the registry, so
no registry write credentials or skopeo login are required; Helm deploys using the
.kodapp values file and preserved chart/hints.

Container images using the 'latest' tag (or an absent tag resolving to latest) are
rejected by default for .kodpkg/.kodoci copies and .kodapp local overlays; pass
--allow-latest-tag to allow them explicitly. .kodpkg/.kodoci copies also refuse to
overwrite an existing destination tag with a different digest. The package target
platform defaults to the local CLI platform; use --os/--arch to validate against
another deployment target, and mismatches fail clearly. Kod checks skopeo login,
package container archives and namespace existence/create permission before copying
or installing.

Single Helmfile packages (type helmfile) are deployed offline with the external
Helmfile CLI 1.0.0 or later on PATH using helmfile sync against packaged local charts
and values (no repository access during deploy). Release names and namespaces come
from the Helmfile; -n and -d are rejected for Helmfile packages, and -f is the
Helmfile state-values overrides file. Helmfile packages must contain a valid
strict-ordered deploy.list matching the preserved Helmfile releases; dependency
subcharts are never deployed as independent releases.

With --output-commands-only, stdout contains only the mutating shell command
lines Kod would execute (skopeo copy, namespace/secret, Helm or Helmfile) in
order; no registry/cluster mutation or read-only preflight is performed. A
local ./.kod-commands/<package>-<version>-<os>-<arch>/ staging tree is created
for archives, generated values and Helmfile offline state; operators remove it
after use. Existing namespaces require the operator to skip the create block,
matching normal deploy.

Examples:
  kod deploy -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080 -d mycnpg -s zot                 # Unpack, copy to registry, deploy to the default namespace, and use existing registry secret called 'zot'
  kod deploy -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080 -d mycnpg -s zot -j public_copy  # As above, but use the /public_copy/ project folder for containers instead of /kod/containers/
  kod deploy -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080 -n mynamespace -d mycnpg         # Unpack, copy to registry, deploy to mynamespace
  kod deploy -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080 --no-install -d mycnpg           # Unpack, copy to registry only (populates helm values files with new container locations)
  kod deploy -p /tmp/kod-cloudnative-pg-0.28.0.kodoci -r https://myregistry:8080 -d mycnpg                         # Also accepts .kodoci wrappers (extracts the exact .kodpkg internally)
  kod deploy -p /tmp/kod-cloudnative-pg-0.28.0.kodapp -d mycnpg -s zot                                             # Deploy-only: uses populated images without registry write access
`,
	Run: func(cmd *cobra.Command, args []string) {
		//fmt.Println("deploy called")
		if helmModeErr := configureHelmMode(deployHelm4); helmModeErr != nil {
			internal.Errorln("Error:", helmModeErr)
			os.Exit(1)
		}

		if deployOutputCommandsOnly {
			if err := runDeployEmit(deployInputs{
				PackagePath:                packagePath,
				DeploymentName:             deploymentName,
				Namespace:                  targetNamespace,
				RegistryURL:                registryUrl,
				ProjectFolder:              projectFolder,
				HelmProject:                deployHelmProject,
				HelmProjectChanged:         cmd.Flags().Changed("helm-project"),
				ValuesFiles:                valuesFiles,
				AdditionalImagePullSecrets: additionalImagePullSecrets,
				TargetOS:                   deployTargetOS,
				TargetOSSet:                cmd.Flags().Changed("os"),
				TargetArch:                 deployTargetArch,
				TargetArchSet:              cmd.Flags().Changed("arch"),
			}, deployEmitOptions{
				NoDigests:        noDigests,
				AllowLatestTag:   deployAllowLatestTag,
				CreateSecret:     createSecret,
				SkipInstall:      skipInstall,
				HelmWait:         helmWait,
				Cleanup:          cleanup,
				NamespaceChanged: cmd.Flags().Changed("namespace"),
				RegistryChanged:  cmd.Flags().Changed("registry"),
				ProjectChanged:   cmd.Flags().Changed("project"),
			}); err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				os.Exit(1)
			}
			return
		}
		if err := validateDeployInputs(deployInputs{
			PackagePath:                packagePath,
			DeploymentName:             deploymentName,
			Namespace:                  targetNamespace,
			RegistryURL:                registryUrl,
			ProjectFolder:              projectFolder,
			HelmProject:                deployHelmProject,
			HelmProjectChanged:         cmd.Flags().Changed("helm-project"),
			ValuesFiles:                valuesFiles,
			AdditionalImagePullSecrets: additionalImagePullSecrets,
			TargetOS:                   deployTargetOS,
			TargetOSSet:                cmd.Flags().Changed("os"),
			TargetArch:                 deployTargetArch,
			TargetArchSet:              cmd.Flags().Changed("arch"),
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		targetOS, targetArch, targetErr := internal.ResolveTargetPlatform(deployTargetOS, deployTargetArch, cmd.Flags().Changed("os"), cmd.Flags().Changed("arch"))
		if targetErr != nil {
			internal.Errorln("Error:", targetErr)
			os.Exit(1)
		}

		if err := verifyPackageForCommand(packagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}

		isKodappInput := strings.HasSuffix(strings.ToLower(strings.TrimSpace(packagePath)), ".kodapp")

		// sanity check that our dependent commands exist
		if !isKodappInput && !internal.CommandExists("skopeo") {
			fmt.Println("skopeo not installed. Cannot proceed. Exiting.")
			os.Exit(1)
		}
		if _, helmPathErr := exec.LookPath(helmBinary()); helmPathErr != nil {
			fmt.Println("helm not installed (or requested --helm4 binary unavailable). Cannot proceed. Exiting.")
			os.Exit(1)
		}

		var err error
		if !isKodappInput {
			if strings.HasSuffix(registryUrl, "/") {
				registryUrl = registryUrl[:len(registryUrl)-1]
			}
			loginUser, loginErr := checkSkopeoLogin(registryUrl)
			if loginErr != nil {
				internal.Errorln("Error:", loginErr)
				os.Exit(1)
			}
			if loginUser != "" {
				fmt.Println("Skopeo login successful as user:", loginUser, "to registry:", registryUrl)
			} else {
				fmt.Println("Skopeo login check passed for registry:", registryUrl)
			}
		}
		if !skipInstall {
			if nsErr := internal.EnsureNamespaceExistsOrCreatable(targetNamespace); nsErr != nil {
				internal.Errorln("Error:", nsErr)
				os.Exit(1)
			}
		}

		var tmpFolder string
		var kodPackage types.Package
		var hints types.HintsFile
		var valuesPath string
		var singleChartOCI *types.KodOCiChart
		var appInputCleanup func()
		defer func() {
			if appInputCleanup != nil {
				appInputCleanup()
			}
		}()

		if isKodappInput {
			fmt.Println("Unpacking kod app...")
			appTempDir, tempErr := os.MkdirTemp("", "kod-app-input-*")
			if tempErr != nil {
				fmt.Println("Error creating temporary .kodapp directory:", tempErr)
				os.Exit(1)
			}
			appInputCleanup = func() { _ = os.RemoveAll(appTempDir) }
			appResult, extractErr := internal.ExtractKodApp(packagePath, appTempDir)
			if extractErr != nil {
				fmt.Println("Error preparing .kodapp input:", extractErr)
				os.Exit(1)
			}
			tmpFolder = appResult.RootFolder
			if flagErr := validateKodAppDeployFlags(appResult.Metadata, cmd.Flags().Changed("registry"), registryUrl, cmd.Flags().Changed("project"), projectFolder, noDigests); flagErr != nil {
				internal.Errorln("Error:", flagErr)
				os.Exit(1)
			}
			kodPackage, hints, err = loadPackageAndHints(tmpFolder)
			if err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if kodPackage.Type != "helmfile" && strings.TrimSpace(deploymentName) == "" {
				internal.Errorln("Error: -d/--deployment is required for helm packages")
				os.Exit(1)
			}
			if err := internal.ValidateKodAppMetadataAgainstPackage(&appResult.Metadata, &kodPackage); err != nil {
				fmt.Println("Error validating .kodapp metadata against package:", err)
				os.Exit(1)
			}
			if err := internal.ValidateKodPackageLocalAgainstPackage(&appResult.Local, &kodPackage); err != nil {
				fmt.Println("Error validating .kodapp local overlay against package:", err)
				os.Exit(1)
			}
			if err := validateDeployHelmProject(deployHelmProject, cmd.Flags().Changed("helm-project"), true, tmpFolder, &kodPackage); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := verifyKodappTargetDigests(appResult.Local); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := internal.ValidateDeployPlatform(kodPackage.Arch, packagePath, targetOS, targetArch); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := internal.ValidateDeployPlatform(kodPackage.Arch, appResult.Metadata.Package.Filename, targetOS, targetArch); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := validateLocalOverlayContainerTags(appResult.Local, !noDigests, deployAllowLatestTag); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if kodPackage.Type == "helmfile" {
				if err := validateHelmfileDeployFlags(cmd.Flags().Changed("namespace"), deploymentName); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
				if err := internal.CheckHelmfileVersion(); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
				if !skipInstall {
					if err := applyDeployNamespaces(tmpFolder, kodPackage, deploymentName); err != nil {
						internal.Errorln("Error:", err)
						os.Exit(1)
					}
				}
				if err := deployHelmfileFromKodapp(tmpFolder, kodPackage, filepath.Join(tmpFolder, appResult.Metadata.Values.File), additionalImagePullSecrets, valuesFiles, createSecret, skipInstall, cleanup, cmd.Flags().Changed("namespace"), deploymentName); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
				internal.Successln("Done.")
				return
			}
			if !skipInstall {
				if err := applyDeployNamespaces(tmpFolder, kodPackage, deploymentName); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
			}
			valuesFile, loadErr := loadValuesFile(filepath.Join(tmpFolder, appResult.Metadata.Values.File))
			if loadErr != nil {
				fmt.Println("Error reading .kodapp values file:", loadErr)
				os.Exit(1)
			}
			applyPullSecretOverrides(valuesFile, hints, additionalImagePullSecrets)
			valuesPath = filepath.Join(tmpFolder, "charts", kodPackage.Name+"-"+kodPackage.Version+"-values.yaml")
			if err := writeValuesFile(valuesPath, valuesFile); err != nil {
				fmt.Println("Error writing .kodapp deployment values file:", err)
				os.Exit(1)
			}
			fmt.Println("Using .kodapp deployment values for", kodPackage.Name, kodPackage.Version)
			chartRefs, chartRefsErr := internal.ParseKodOCiChartsMap(filepath.Join(tmpFolder, types.KodOCiChartsFileName), &kodPackage)
			if chartRefsErr != nil {
				internal.Errorln("Error reading .kodapp OCI chart references:", chartRefsErr)
				os.Exit(1)
			}
			if ref, ok := chartRefs[internal.SingleChartKey(&kodPackage)]; ok {
				refCopy := ref
				singleChartOCI = &refCopy
			}
		} else {
			if err := validateDeployHelmProject(deployHelmProject, cmd.Flags().Changed("helm-project"), false, "", nil); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			// unpack archive to a temporary folder (accepting .kodpkg or optional .kodoci)
			fmt.Println("Unpacking kod package...")
			resolvedPackagePath, cleanupInput, resolveErr := resolveKodpkgInput(packagePath)
			if resolveErr != nil {
				fmt.Println("Error preparing package input:", resolveErr)
				os.Exit(1)
			}
			defer cleanupInput()
			tmpFolder, err = internal.DoUnpack(context.Background(), resolvedPackagePath, false)
			if err != nil {
				fmt.Println("Error performing unpack", err)
				os.Exit(1)
			}
			cleanupInput()

			kodPackage, hints, err = loadPackageAndHints(tmpFolder)
			if err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if kodPackage.Type != "helmfile" && strings.TrimSpace(deploymentName) == "" {
				internal.Errorln("Error: -d/--deployment is required for helm packages")
				os.Exit(1)
			}
			if err := internal.ValidateDeployPlatform(kodPackage.Arch, packagePath, targetOS, targetArch); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := internal.ValidateDeployPlatform(kodPackage.Arch, resolvedPackagePath, targetOS, targetArch); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := validateContainerTagList(kodPackage.Containers, !noDigests, deployAllowLatestTag); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if err := validateRequiredContainerArchives(tmpFolder, kodPackage.Containers); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if kodPackage.Type == "helmfile" {
				if err := validateHelmfileDeployFlags(cmd.Flags().Changed("namespace"), deploymentName); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
				if err := internal.CheckHelmfileVersion(); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
			}
			if !skipInstall {
				if err := applyDeployNamespaces(tmpFolder, kodPackage, deploymentName); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
			}
			populateResult, populateErr := populateContainersIntoRegistryDetailed(tmpFolder, kodPackage, &hints, registryUrl, projectFolder, false)
			if populateErr != nil {
				fmt.Println("Error populating containers:", populateErr)
				os.Exit(1)
			}
			containerFileMap := populateResult.ContainerFileMap
			fallbackTagPaths := populateResult.FallbackTagPaths
			if verifyErr := verifyPopulatedTargets(populateResult, kodPackage); verifyErr != nil {
				internal.Errorln("Error:", verifyErr)
				os.Exit(1)
			}
			if kodPackage.Type == "helmfile" {
				if err := deployHelmfileFromPackage(tmpFolder, kodPackage, hints, containerFileMap, fallbackTagPaths, additionalImagePullSecrets, valuesFiles, noDigests, createSecret, skipInstall, cleanup, cmd.Flags().Changed("namespace"), deploymentName); err != nil {
					internal.Errorln("Error:", err)
					os.Exit(1)
				}
				internal.Successln("Done.")
				return
			}
			valuesFile := generateDeploymentValues(hints, containerFileMap, fallbackTagPaths, additionalImagePullSecrets, noDigests)
			valuesPath = filepath.Join(tmpFolder, "charts", kodPackage.Name+"-"+kodPackage.Version+"-values.yaml")
			if err := writeValuesFile(valuesPath, valuesFile); err != nil {
				fmt.Println("Error writing values file:", err)
				os.Exit(1)
			}
		}

		// END CHART VALUES GENERATION

		// Conditionally perform helm install
		if skipInstall {
			fmt.Println("Skipping final helm chart deployment due to command line flag --no-install")
			if cleanup {
				fmt.Println("Cleaning up temporary folder", tmpFolder)
				err = os.RemoveAll(tmpFolder)
				if err != nil {
					internal.Warnln("WARNING: Error deleting temporary folder for deployment. Folder:", tmpFolder, "Error:", err)
					//os.Exit(1)
				}
			}
			if appInputCleanup != nil {
				appInputCleanup()
				appInputCleanup = nil
			}
			internal.Successln("Done.")
			os.Exit(0)
		}

		var wg sync.WaitGroup
		// TASK 1
		// perform actual helm install
		fmt.Println("Executing helm...")
		wg.Add(1)
		go func() {
			defer wg.Done()
			chartPath := filepath.Join(tmpFolder, "charts", kodPackage.Name+"-"+kodPackage.Version)

			cmdArgs := []string{"upgrade", "--install", deploymentName}
			if singleChartOCI != nil {
				cmdArgs = append(cmdArgs, singleChartOCI.Ref, "--version", singleChartOCI.Version)
			} else {
				cmdArgs = append(cmdArgs, chartPath)
			}
			cmdArgs = append(cmdArgs, "-n", targetNamespace, "--create-namespace")
			// Package-time CHARTNAME-CHARTVER-values-00x.yaml files are applied first so
			// the generated image-location values always override their image references.
			count := 1
			vfName := filepath.Join(tmpFolder, "charts", fmt.Sprintf("%s-%s-values-%03d.yaml", kodPackage.Name, kodPackage.Version, count))
			_, err := os.Stat(vfName)
			found := err == nil
			for found {
				// apply this file
				cmdArgs = append(cmdArgs, "-f")
				cmdArgs = append(cmdArgs, vfName)
				// Now check for the next file
				count += 1
				vfName = filepath.Join(tmpFolder, "charts", fmt.Sprintf("%s-%s-values-%03d.yaml", kodPackage.Name, kodPackage.Version, count))
				_, err = os.Stat(vfName)
				found = err == nil
			}
			cmdArgs = append(cmdArgs, "-f", valuesPath)
			// Deploy-time -f values are applied last so the operator can override everything.
			for _, vf := range valuesFiles {
				cmdArgs = append(cmdArgs, "-f")
				cmdArgs = append(cmdArgs, vf)
			}
			if helmWait {
				cmdArgs = append(cmdArgs, "--wait")
			}
			if helmWait {
				fmt.Println("Waiting for Kubernetes resources to become ready (helm upgrade --install --wait) ...")
			}
			helmExec := exec.Command(helmBinary(), cmdArgs...)
			fmt.Println("Executing", helmExec.String())
			var helmOutput internal.SaveOutput
			helmOutput.Prefix = internal.DecoratedEmojiPrefix("  ", "🌐", " ")
			helmExec.Stdin = os.Stdin
			helmExec.Stdout = &helmOutput
			helmExec.Stderr = os.Stderr
			internal.ConfigureCommand(helmExec)

			// Execute the command
			err = helmExec.Run()
			// Execute the command
			if err != nil {
				err = internal.WrapCIError(err, "preconfigure KUBECONFIG and non-interactive cluster credentials before running with --ci")
				fmt.Println("Error running helm upgrade --install.", err, "details:", helmOutput.String())
				os.Exit(1)
			}
		}()

		// TASK 2
		if createSecret {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if 0 == len(additionalImagePullSecrets) {
					internal.Warnln("WARNING: Skipping secret creation as no -s secret option was provided as the name")
				} else {
					// Wait for namespace to exist
					exists, err := internal.WaitForNamespaceToExist(targetNamespace, 5, 12)
					if err != nil {
						internal.Warnln("WARNING: Error checking if namespace exists. Assuming it exists anyway...")
					}
					if !exists {
						internal.Warnln("WARNING: Timeout exceeded waiting for namespace to exist (60 seconds). Secret creation may fail. Namespace:", targetNamespace)
					}
					err = internal.CreateSecretFromDockerJsonInHomeLocation(targetNamespace, additionalImagePullSecrets[0])
					if err != nil {
						fmt.Println("Error creating secret from Docker logged in Json secret in home location:", err)
						os.Exit(1)
					}
				}
			}()
		}

		wg.Wait()

		if cleanup {
			fmt.Println("Cleaning up temporary folder", tmpFolder)
			err = os.RemoveAll(tmpFolder)
			if err != nil {
				internal.Warnln("WARNING: Error deleting temporary folder for deployment. Folder:", tmpFolder, "Error:", err)
				//os.Exit(1)
			}
		}
		internal.Successln("Done.")
	},
}

func init() {
	rootCmd.AddCommand(deployCmd)

	// Here you will define your flags and configuration settings.

	// Cobra supports Persistent Flags which will work for this command
	// and all subcommands, e.g.:
	// deployCmd.PersistentFlags().String("foo", "", "A help for foo")

	// Cobra supports local flags which will only run when this command
	// is called directly, e.g.:
	deployCmd.Flags().BoolVar(&deployOutputCommandsOnly, "output-commands-only", false, "Print only the mutating shell commands Kod would execute; do not execute them")
	deployCmd.Flags().BoolVar(&skipInstall, "no-install", false, "Performs everything but the final helm upgrade --install command")
	deployCmd.Flags().BoolVar(&cleanup, "cleanup", false, "Remove temporary folder after successful command execution")
	deployCmd.Flags().BoolVar(&insecureNoVerify, "insecure-no-verify", false, "Do not verify server TLS certs in the Registry or Kubernetes")
	deployCmd.Flags().BoolVar(&helmWait, "wait", false, "Wait for deployed resources to become ready (helm upgrade --install --wait for chart packages; helmfile sync --wait for Helmfile packages)")
	deployCmd.Flags().BoolVar(&createSecret, "create-secret", false, "Create the registry secret from the docker logged in info. Uses the first secret named in the -s option as the name")
	deployCmd.Flags().BoolVar(&noDigests, "no-digests", false, "Use only the tag value and not the SHA256 Digest when generating helm chart values files on deployment")
	deployCmd.Flags().BoolVar(&deployAllowLatestTag, "allow-latest-tag", false, "Allow container images using the 'latest' tag (or an absent tag resolving to latest) instead of rejecting them by default")
	deployCmd.Flags().StringVar(&deployTargetOS, "os", runtime.GOOS, "Deployment target operating system to validate against the package platform (defaults to the local CLI platform)")
	deployCmd.Flags().StringVar(&deployTargetArch, "arch", runtime.GOARCH, "Deployment target architecture to validate against the package arch (defaults to the local CLI platform)")
	deployCmd.Flags().StringVarP(&packagePath, "package", "p", "", ".kodpkg, .kodoci or .kodapp file to deploy")
	deployCmd.Flags().StringVarP(&deploymentName, "deployment", "d", "", "Deployment name for a single Helm chart (rejected for Helmfile packages, whose release names come from the Helmfile)")
	deployCmd.Flags().StringVarP(&targetNamespace, "namespace", "n", "default", "Target Kubernetes Namespace for Helm chart packages (rejected when explicitly set for Helmfile packages)")
	deployCmd.Flags().StringVarP(&registryUrl, "registry", "r", "", "The base URL for the container registry to use")
	deployCmd.Flags().StringVarP(&projectFolder, "project", "j", "kod/containers", "The project path within the container registry to use as the base folder")
	deployCmd.Flags().StringVar(&deployHelmProject, "helm-project", internal.DefaultHelmChartProject, "Registry project/folder recorded for OCI Helm chart references in .kodapp (default kod/charts); when set must match the .kodapp metadata")
	deployCmd.Flags().BoolVar(&deployHelm4, "helm4", false, "Use a separate Helm v4 executable (KOD_HELM4_BIN or helm4 on PATH) instead of the default Helm 3")
	deployCmd.Flags().StringArrayVarP(&valuesFiles, "values", "f", []string{}, "Helm values file(s) for chart packages, or Helmfile state-values override file(s) for Helmfile packages")
	deployCmd.Flags().StringArrayVarP(&additionalImagePullSecrets, "imagePullSecrets", "s", []string{}, "Any additional imagePullSecrets in the target namespace to use")

	// TODO oci/helm artifact project path of -a (defaults to kod/charts
	// TODO oci registry URL --oci (defaults to same as registryUrl)
}
