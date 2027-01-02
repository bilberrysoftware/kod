/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"kod/internal"
	"kod/internal/supplychain"
	"kod/types"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var chartPath string
var chartRegistry string
var chartVersion string
var hideRegistries []string
var packageNamespacesFile string
var packageOCI bool
var packageNoDockerFallback bool
var packageRegistryConfig string
var packageImageFormat string
var packageHelmfileSelector []string
var packageHelmfileEnvironment string
var packageAllowLatestTag bool
var packageResolveLatestTag bool
var packageNoResolveLatestTag bool
var packageCleanup bool
var packageSanitise bool
var packageTargetOS string
var packageTargetArch string
var packageWrongArchWarnOnly bool
var packageSignatureAlgorithm string

func resolvePackageOCIMode(ociRequested, noDockerFallback bool, orasErr error) (bool, string, error) {
	if noDockerFallback && !ociRequested {
		return false, "", fmt.Errorf("--no-docker-fallback cannot be combined with --oci=false")
	}
	if !ociRequested {
		return false, "", nil
	}
	if orasErr != nil {
		if noDockerFallback {
			return false, "", fmt.Errorf("OCI wrapper creation requires ORAS v1.5.0+ and --no-docker-fallback forbids legacy output: %w", orasErr)
		}
		return false, "WARNING: ORAS v1.5.0+ is unavailable (" + orasErr.Error() + "); falling back to legacy .kodpkg-only output without .kodoci (install ORAS v1.5.0+ or pass --oci=false; pass --no-docker-fallback to fail instead)", nil
	}
	return true, "", nil
}

// packageCmd represents the package command
var packageCmd = &cobra.Command{
	Use:   "package",
	Short: "Packages an individual Helm chart or single Helmfile",
	Args:  cobra.NoArgs,
	Long: `Creates a deployable package archive consisting of a Helm chart or a single
Helmfile and all of their constituent container images.

For a local Helmfile, pass the file path with -c (for example
  kod package -c ./helmfile.yaml). Helmfile inputs may be static YAML or
  .yaml.gotmpl, and may use local bases, environments, release templates,
  restricted templating and local sub-Helmfiles; charts are resolved from its
  repositories or local chart paths, release order/namespaces/values/composition
  are preserved, and every unique chart/image is packaged once. The external
  Helmfile CLI 1.10.0 or later must be on PATH (no automatic download).
--selector (repeatable) and --environment select Helmfile releases/environment
for Helmfile inputs only; the selector hash is included in the package filename.
Top-level hooks, remote Helmfile sources and unsafe template functions are rejected.
-r/--registry and --chart-version are not used for Helmfile input. -f/--values on
package refers to Helmfile state-values files, not per-chart Helm values.
Helmfile packages record an explicit deploy.list (name, namespace, chart, version)
for the Helmfile's installable releases; bundled dependency subcharts stay available
to Helm and are packaged but are not listed or deployed as independent releases.

Container images using the 'latest' tag (or an absent tag resolving to latest) are
resolved to a verified non-latest alias tag by default, and a warning is printed for
each resolved image. --resolve-latest-tag is enabled by default and remains available
for explicit use; --no-resolve-latest-tag disables the default and restores rejection
of latest-tag images unless --allow-latest-tag is also set. --allow-latest-tag keeps
the tag as latest while resolving and recording the selected manifest digest (using
it where the chart supports a digest). Resolution looks up verified non-latest alias
tags pointing at the same selected manifest digest and uses the preferred alias
(longest tag, then lexicographically ascending); it fails if no alias exists unless
--allow-latest-tag is also set, in which case images without aliases remain latest.
--allow-latest-tag and --resolve-latest-tag resolve the digest and may be combined.
Using --resolve-latest-tag together with --no-resolve-latest-tag is an error. If a
package uses multiple tags or digests of the same container image repository, Kod
prints a warning and continues.

Target OS/architecture default to the local CLI platform; use --arch/--os to package for one
other target platform. Generated .kodpkg/.kodoci filenames include -<os>-<arch>.
Images without the target architecture fail by default; --wrong-arch-warn-only downgrades
that to a warning.

--cleanup removes the temporary package working folder(s) created by this run after
successful package creation. --sanitise neutralises non-empty container registry
hostnames in packaged chart text, hints, archive paths, metadata and SBOM with
Kod-generated placeholder names before signing; it cannot be combined with
-H/--hide-registries.

OCI-first packaging: the canonical .kodpkg is produced as before and, by default,
a .kodoci OCI wrapper is also written beside it when the external ORAS CLI v1.5.0+
is available. If ORAS is missing or too old, Kod warns and falls back to legacy
.kodpkg-only output unless --no-docker-fallback is set (which fails before output).
--oci=false explicitly requests legacy .kodpkg-only output and cannot be combined
with --no-docker-fallback. Auth, validation, digest and signing errors never fall
back. --image-format selects the container image archive stored inside .kodpkg:
docker-archive (default, Skopeo) or oci-archive (ORAS OCI image layout tar archive).
Per-container imageFormat metadata records the format and mixed packages are
supported. .kodoci is only an OCI wrapper around the exact .kodpkg bytes and
places no restriction on the container image formats inside the package.
--registry-config sets an ORAS/Docker-style auth config for oci:// .kodinfo inputs.

Examples:
  kod package -c ./charts/my-local-chart-folder                                     # Packages from a local unzipped Helm chart folder
  kod package -c ./charts/my-local-chart.tgz                                        # Packages from a local Helm chart archive tgz file
  kod package -r https://ot-container-kit.github.io/helm-charts/ -c redis-operator  # Packages from a remote HTTPS based Helm chart repository
  kod package -r oci://ghcr.io/konpyutaika/helm-charts -c nifikop                   # Packages from a remote OCI based registry
  kod package -c ./charts/my-local-chart                                            # Writes .kodpkg and (default) .kodoci when ORAS is available
  kod package -c ./charts/my-local-chart --oci=false                                # Legacy .kodpkg-only output
  kod package -c ./charts/my-local-chart --image-format oci-archive                  # Store container images as ORAS OCI layout archives
  kod package -c oci://registry.example/kod/kodinfo/kyverno:3.10.0                  # Package from a .kodinfo OCI artefact
  kod package -c ./charts/my-local-chart -H 'myinternalregistry.local'              # Hide matching registry hostname in packaged output
  kod package -c ./charts/my-local-chart -H 'internal.local' -H '.*'                 # Repeatable regex entries; .* hides all registries
  kod package -r oci://ghcr.io/prometheus-community/charts/prometheus --chart-version 29.4.0  # Pin a chart version from an OCI repository
  kod package -c ./charts/my-local-chart --chart-version 1.2.3                       # Validate the version of a local chart
  kod package -c ./charts/my-local-chart --os linux --arch arm64                     # Package for one target platform (linux-arm64)
  kod package -c ./charts/my-local-chart --arch arm64 --wrong-arch-warn-only         # Warn instead of failing on unavailable image architecture
  kod package -c ./charts/my-local-chart --namespaces ./kod-namespaces.yaml          # Embed validated namespace configuration unchanged
  kod package -c ./charts/my-local-chart --cleanup                                  # Remove the temporary working folder after success
  kod package -c ./charts/my-local-chart --sanitise                                 # Neutralise container registry hostnames in the package
  kod package -c ./charts/my-local-chart --no-resolve-latest-tag                    # Reject latest tags instead of resolving aliases
`,
	Run: func(cmd *cobra.Command, args []string) {
		if flagErr := applyPackageLatestTagFlags(cmd); flagErr != nil {
			internal.Errorln("Error:", flagErr)
			os.Exit(1)
		}
		if sanitiseErr := validatePackageSanitiseFlags(packageSanitise, hideRegistries); sanitiseErr != nil {
			internal.Errorln("Error:", sanitiseErr)
			os.Exit(1)
		}
		if registryConfigErr := internal.ValidateRegistryConfigPath(packageRegistryConfig); registryConfigErr != nil {
			internal.Errorln("Error:", registryConfigErr)
			os.Exit(1)
		}
		normalisedImageFormat, imageFormatErr := internal.NormalizeContainerImageFormat(packageImageFormat)
		if imageFormatErr != nil {
			internal.Errorln("Error:", imageFormatErr)
			os.Exit(1)
		}
		packageImageFormat = normalisedImageFormat
		if helmModeErr := configureHelmMode(packageHelm4); helmModeErr != nil {
			internal.Errorln("Error:", helmModeErr)
			os.Exit(1)
		}
		var orasCheckErr error
		if packageOCI || packageImageFormat == types.ContainerImageFormatOCIArchive {
			orasCheckErr = internal.CheckOrasVersion()
		}
		if packageImageFormat == types.ContainerImageFormatOCIArchive && orasCheckErr != nil {
			internal.Errorln("Error: --image-format oci-archive requires ORAS v1.5.0+:", orasCheckErr)
			os.Exit(1)
		}
		effectivePackageOCI, ociWarning, ociModeErr := resolvePackageOCIMode(packageOCI, packageNoDockerFallback, orasCheckErr)
		if ociModeErr != nil {
			internal.Errorln("Error:", ociModeErr)
			os.Exit(1)
		}
		if ociWarning != "" {
			internal.Warnln(ociWarning)
		}
		var helmfileChartKodinfos []resolvedChartKodinfo
		var extraChartHintFiles []string
		var kodinfoChartDigest string
		var kodinfoCleanupPaths []string
		if isKodinfoPackageInput(chartPath) {
			if strings.TrimSpace(chartRegistry) != "" {
				internal.Errorln("Error: -r/--registry is not used with a .kodinfo input; the chart source comes from the .kodinfo")
				os.Exit(1)
			}
			if cmd.Flags().Changed("chart-version") || strings.TrimSpace(chartVersion) != "" {
				internal.Errorln("Error: --chart-version is not used with a .kodinfo input; the chart version comes from the .kodinfo")
				os.Exit(1)
			}
			resolved, kodErr := resolveKodinfoPackageInputWithRegistryConfig(chartPath, valuesFiles, packageRegistryConfig)
			if kodErr != nil {
				internal.Errorln("Error:", kodErr)
				os.Exit(1)
			}
			kodinfoCleanupPaths = resolved.CleanupPaths
			if resolved.IsHelmfile {
				chartPath = resolved.HelmfilePath
				valuesFiles = resolved.ValuesFiles
				helmfileChartKodinfos = resolved.HelmfileChartKodinfos
			} else {
				chartPath = resolved.ChartPath
				chartRegistry = resolved.ChartRegistry
				chartVersion = resolved.ChartVersion
				valuesFiles = resolved.ValuesFiles
				extraChartHintFiles = resolved.ExtraHintFiles
				kodinfoChartDigest = resolved.ChartDigest
			}
		}
		if err := validatePackageInputs(packageInputs{
			ChartPath:         chartPath,
			ChartRegistry:     chartRegistry,
			ChartVersion:      chartVersion,
			ChartVersionSet:   cmd.Flags().Changed("chart-version"),
			ValuesFiles:       valuesFiles,
			NamespacesFile:    packageNamespacesFile,
			HideRegistries:    hideRegistries,
			PackageOCI:        packageOCI,
			TargetOS:          packageTargetOS,
			TargetOSSet:       cmd.Flags().Changed("os"),
			TargetArch:        packageTargetArch,
			TargetArchSet:     cmd.Flags().Changed("arch"),
			WrongArchWarnOnly: packageWrongArchWarnOnly,
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		targetOS, targetArch, targetErr := internal.ResolveTargetPlatform(packageTargetOS, packageTargetArch, cmd.Flags().Changed("os"), cmd.Flags().Changed("arch"))
		if targetErr != nil {
			internal.Errorln("Error:", targetErr)
			os.Exit(1)
		}
		if isRemoteChartArchiveURL(chartPath) {
			fmt.Println("Downloading remote chart archive:", chartPath)
			downloaded, downloadErr := downloadRemoteChartArchive(context.Background(), chartPath)
			if downloadErr != nil {
				internal.Errorln("Error:", downloadErr)
				os.Exit(1)
			}
			kodinfoCleanupPaths = append(kodinfoCleanupPaths, downloaded)
			chartPath = downloaded
		}
		signingKeys, signingErr := supplychain.PrepareSigning(packageSignatureAlgorithm)
		if signingErr != nil {
			internal.Errorln("Error:", signingErr)
			os.Exit(1)
		}
		var namespacesBytes []byte
		if strings.TrimSpace(packageNamespacesFile) != "" {
			_, data, namespacesErr := internal.LoadNamespacesFile(packageNamespacesFile)
			if namespacesErr != nil {
				internal.Errorln("Error:", namespacesErr)
				os.Exit(1)
			}
			namespacesBytes = data
		}
		isHelmfileInput := internal.IsHelmfileInput(chartPath)
		if isHelmfileInput {
			if strings.TrimSpace(chartRegistry) != "" {
				internal.Errorln("Error: -r/--registry is not used with a Helmfile input; repositories are defined in the Helmfile")
				os.Exit(1)
			}
			if strings.TrimSpace(chartVersion) != "" {
				internal.Errorln("Error: --chart-version is not used with a Helmfile input; chart versions belong in the Helmfile")
				os.Exit(1)
			}
			if err := internal.CheckHelmfileVersion(); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
		}
		if len(packageHelmfileSelector) > 0 {
			if !isHelmfileInput {
				internal.Errorln("Error: --selector is only used with Helmfile inputs")
				os.Exit(1)
			}
			if err := validateHelmfileSelectors(packageHelmfileSelector); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
		}
		if cmd.Flags().Changed("environment") {
			if !isHelmfileInput {
				internal.Errorln("Error: --environment is only used with Helmfile inputs")
				os.Exit(1)
			}
			if err := validateHelmfileEnvironment(packageHelmfileEnvironment); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
		}

		// sanity check that our dependent commands exist
		if !internal.CommandExists("skopeo") {
			fmt.Println("skopeo not installed. Cannot proceed. Exiting.")
			os.Exit(1)
		}
		if _, helmPathErr := exec.LookPath(helmBinary()); helmPathErr != nil {
			fmt.Println("helm not installed (or requested --helm4 binary unavailable). Cannot proceed. Exiting.")
			os.Exit(1)
		}
		registryRegexp, hideRegistryErrors := compileHideRegistryRegexps(hideRegistries)
		for _, msg := range hideRegistryErrors {
			fmt.Println(msg)
		}
		if len(hideRegistryErrors) > 0 {
			os.Exit(1)
		}

		if isHelmfileInput {
			result, err := packageHelmfileWithSigningOptions(chartPath, valuesFiles, namespacesBytes, targetOS, targetArch, registryRegexp, effectivePackageOCI, signingKeys.Scheme, signingKeys, helmfileChartKodinfos, helmfilePackageOptions{
				Selector:       append([]string(nil), packageHelmfileSelector...),
				Environment:    packageHelmfileEnvironment,
				EnvironmentSet: cmd.Flags().Changed("environment"),
			})
			if err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			fmt.Println("Helmfile package:", result.PackageName, result.Version, "charts:", len(result.Charts), "releases:", len(result.Releases))
			if packageCleanup {
				cleanupTempPaths(kodinfoCleanupPaths)
			}
			internal.Successln("Done.")
			os.Exit(0)
		}

		// Default chartFolder to chartPath
		chartFolder := chartPath

		warnings := []types.ComplianceWarning{}
		cleanupPaths := append([]string{}, kodinfoCleanupPaths...)

		//fmt.Println("chart registry:", chartRegistry)
		// If chart is remote, fetch using helm repo add/update and helm save, then unpack the tar (Don't repack it later - just copy and rename)
		if "" != chartRegistry {
			fmt.Println("Using chart registry:", chartRegistry)
			// create helm local repo name from last part of URL
			// Known examples:-
			// - Redis Operator
			//   - helm repo add ot-helm https://ot-container-kit.github.io/helm-charts/
			//   - helm install redis-operator ot-helm/redis-operator --namespace ot-operators --set featureGates.GenerateConfigInInitContainer=true
			// - cert-manager
			//   - helm repo add jetstack https://charts.jetstack.io
			//   - helm install cert-manager --namespace cert-manager --version v1.17.2 jetstack/cert-manager
			// - Nifikop Operator (OCI Artifact URL)
			//   - helm install nifikop oci://ghcr.io/konpyutaika/helm-charts/nifikop --namespace=nifi --version 0.13.0 ...

			// Generate temporary file name
			predNameString := chartDownloadKey(chartRegistry, chartPath, chartVersion)
			h := sha256.New()
			h.Write([]byte(predNameString))
			predictableNameHash := h.Sum(nil)
			predictableName := hex.EncodeToString(predictableNameHash)
			//tempChartArchive := filepath.Join(os.TempDir(), "kod-"+predictableName+".tgz")
			tmpSubFolderName := "kod-package-" + predictableName
			chartFolder = filepath.Join(os.TempDir(), tmpSubFolderName)
			chartFolderFromArchive := false

			//chartName := ""
			//chartVersion := ""

			// Fetch chart
			if strings.HasPrefix(chartRegistry, "https://") {
				// We have a https helm3 registry URL. Name of the chart is in the -c option
				// Now fetch the chart from a HTTPS URL (Public with no auth)

				//chartFolder = filepath.Join(chartFolder, chartPath)
				_, err := os.Stat(chartFolder)
				if err == nil && kodinfoChartDigest == "" {
					fmt.Println("Helm chart download folder already exists. Skipping.", chartFolder)
				} else {

					helmRepoAddExec := exec.Command(helmBinary(), "repo", "add", predictableName, chartRegistry, "--force-update")
					fmt.Println("Executing", helmRepoAddExec.String())
					internal.ConfigureCommand(helmRepoAddExec)
					helmRepoAddOutput, err := helmRepoAddExec.CombinedOutput()
					if err != nil {
						internal.Errorln("Error:", wrapHelmFetchError("repo add", chartRegistry, err, string(helmRepoAddOutput)))
						os.Exit(1)
					}

					helmRepoUpdateExec := exec.Command(helmBinary(), "repo", "update")
					fmt.Println("Executing", helmRepoUpdateExec.String())
					internal.ConfigureCommand(helmRepoUpdateExec)
					helmRepoUpdateOutput, err := helmRepoUpdateExec.CombinedOutput()
					if err != nil {
						internal.Errorln("Error:", wrapHelmFetchError("repo update", chartRegistry, err, string(helmRepoUpdateOutput)))
						os.Exit(1)
					}

					// use helm search to find our target chart
					//helmRepoSearchExec := exec.Command("helm", "repo", "search", "-oyaml")
					//fmt.Println("Executing", helmRepoSearchExec.String())
					//searchOutput, err := helmRepoSearchExec.Output()
					//if err != nil {
					//	fmt.Println("Error executing helm repo search:", err)
					//	os.Exit(1)
					//}
					//// Now get the output from this command and parse it
					//searchResults := types.HelmSearchResults{}
					//err = yaml.Unmarshal(searchOutput, &searchResults)
					//if err != nil {
					//	fmt.Println("Error unmarshalling helm search results:", err)
					//	os.Exit(1)
					//}
					//// Now find the chart we've got in chartPath, but don't forget our prefix
					//shortRef := predictableName + "/" + chartPath
					//searchResult := types.HelmSearchResult{}
					//found := false
					//for _, sr := range searchResults {
					//	if sr.Name == shortRef {
					//		found = true
					//		searchResult = sr
					//	}
					//}
					//if found {
					//	fmt.Println(fmt.Sprintf("Found Helm chart %s in %s (Registry: %s)", chartPath, shortRef, chartRegistry))
					//	chartName = chartPath
					//	chartVersion = searchResult.Version
					//}

					if kodinfoChartDigest != "" {
						resolvedFolder, pullErr := helmPullArchiveAndVerifyChart(predictableName+"/"+chartPath, chartVersion, chartFolder, kodinfoChartDigest)
						if pullErr != nil {
							internal.Errorln("Error:", pullErr)
							os.Exit(1)
						}
						chartFolder = resolvedFolder
						chartFolderFromArchive = true
						cleanupPaths = append(cleanupPaths, filepath.Join(os.TempDir(), tmpSubFolderName), filepath.Join(os.TempDir(), tmpSubFolderName)+".archive")
					} else {
						// Now save the chart to our temporary archive
						helmPullExec := exec.Command(helmBinary(), helmPullArgs(predictableName+"/"+chartPath, chartFolder, chartVersion)...)
						fmt.Println("Executing", helmPullExec.String())
						var helmPullOutput internal.SaveOutput
						helmPullOutput.Prefix = internal.DecoratedEmojiPrefix("", "🌐", " ")
						helmPullExec.Stdin = nil
						helmPullExec.Stdout = &helmPullOutput
						helmPullExec.Stderr = &helmPullOutput
						internal.ConfigureCommand(helmPullExec)

						// Execute the command
						err = helmPullExec.Run()
						if err != nil {
							internal.Errorln("Error:", wrapHelmFetchError("pull", chartRegistry, err, helmPullOutput.String()))
							os.Exit(1)
						}
						cleanupPaths = append(cleanupPaths, chartFolder)
					}

				}

				// Note that helm pull uses the chart name as a subfolder
				if !chartFolderFromArchive {
					chartFolder = filepath.Join(chartFolder, chartPath)
				}
				fmt.Println("Saved helm chart to " + chartFolder)

				fmt.Println(fmt.Sprintf("Chart '%s' from registry '%s' unpacked to temporary folder '%s'", chartPath, chartRegistry, chartFolder))

			} else {
				if strings.HasPrefix(chartRegistry, "oci://") {
					// We have an OCI registry url, which INCLUDES the -c path. So if -c is included, warn but append to URL
					if "" != chartPath && "." != chartPath {
						if newOciUrl, rewritten := ociChartReferenceWithPath(chartRegistry, chartPath); rewritten {
							fmt.Println(fmt.Sprintf("WARNING: You are using an OCI Registry (-r) URL with a chart path (-c). Normally, you just use the full OCI URL with the -r option. We've rewritten your OCI URL to: %s", newOciUrl))
							chartPath = ""
							chartRegistry = newOciUrl
						}
					}

					// Try direct download using helm pull with OCI format URL

					_, err := os.Stat(chartFolder)
					if nil == err && kodinfoChartDigest == "" {
						fmt.Println("Chart folder already exists. Skipping download. Folder:", chartFolder)
					} else {
						if kodinfoChartDigest != "" {
							resolvedFolder, pullErr := helmPullArchiveAndVerifyChart(chartRegistry, chartVersion, chartFolder, kodinfoChartDigest)
							if pullErr != nil {
								internal.Errorln("Error:", pullErr)
								os.Exit(1)
							}
							chartFolder = resolvedFolder
							chartFolderFromArchive = true
							cleanupPaths = append(cleanupPaths, filepath.Join(os.TempDir(), tmpSubFolderName), filepath.Join(os.TempDir(), tmpSubFolderName)+".archive")
						} else {
							helmPullExec := exec.Command(helmBinary(), helmPullArgs(chartRegistry, chartFolder, chartVersion)...)
							fmt.Println("Executing", helmPullExec.String())
							internal.ConfigureCommand(helmPullExec)
							helmPullOutput, err := helmPullExec.CombinedOutput()
							if err != nil {
								internal.Errorln("Error:", wrapHelmFetchError("pull", chartRegistry, err, string(helmPullOutput)))
								os.Exit(1)
							}
							cleanupPaths = append(cleanupPaths, chartFolder)
						}
					}

					// Note that helm pull uses the chart name as a subfolder
					// Take the last part of the OCI URL as the chart folder name
					idx := strings.LastIndex(chartRegistry, "/")
					if -1 == idx {
						fmt.Println("Error extracting chart name from OCI URL:", chartRegistry, err)
						os.Exit(1)
					}
					chartPath = chartRegistry[idx+1:]
					if !chartFolderFromArchive {
						chartFolder = filepath.Join(chartFolder, chartPath)
					}
					fmt.Println("Saved helm chart to " + chartFolder)

				} else {
					fmt.Println("Unsupported helm registry URL scheme (We support https:// and oci://):", chartRegistry)
				}
			}

			// Unpack to a temporary folder
			// set chartFolder appropriately
		} else {
			// Source is a tgz file
			if strings.HasSuffix(chartPath, ".tgz") || strings.HasSuffix(chartPath, ".tar.gz") {
				fmt.Println("Using local Helm chart archive tgz file", chartPath)

				predNameString := chartPath
				h := sha256.New()
				h.Write([]byte(predNameString))
				predictableNameHash := h.Sum(nil)
				predictableName := hex.EncodeToString(predictableNameHash)

				tmpSubFolderName := "kod-package-" + predictableName
				tmpFolderPath := filepath.Join(os.TempDir(), tmpSubFolderName)
				_, preExtractErr := os.Stat(tmpFolderPath)
				fmt.Println("Unpacking to temporary chart folder", tmpFolderPath)
				err := os.MkdirAll(tmpFolderPath, os.ModePerm)
				if err != nil {
					fmt.Println("Error creating temporary chart unarchive folder", err)
					os.Exit(1)
				}
				if os.IsNotExist(preExtractErr) {
					cleanupPaths = append(cleanupPaths, tmpFolderPath)
				}

				// Extract the archive into a private staging folder so we can introspect it.
				tmpFolder, err := internal.ExtractTarArchive(context.Background(), chartPath, tmpFolderPath)
				if err != nil {
					fmt.Println("Error unarchiving source chart", err)
					os.Exit(1)
				}

				// Now find the first (and only) subfolder within this folder, as that's the source chart name
				subfolder, err := internal.GetFirstSubfolder(context.Background(), tmpFolder)
				if err != nil {
					fmt.Println("Error getting subfolder of unpackaged Chart tgz", err, "Malformed tgz file?")
					os.Exit(1)
				}
				chartFolder = filepath.Join(tmpFolder, subfolder)
				chartPath = subfolder
			}
			// source is a local unpacked chart folder (which may or may not have just been created from a packaged tgz file)
			fmt.Println("Using local unpacked chart folder:", chartPath)
		} // END if remote else local chart reference and copy and unpack

		//var containers []types.ContainerImage
		absChartFolder, err := filepath.Abs(chartFolder)
		if err != nil {
			fmt.Println("Error getting absolute chart folder:", chartFolder, "error:", err)
			os.Exit(1)
		}
		topLevelResult := types.HelmChartProcessingResult{}
		folderName, chartDef, err := internal.ProcessChartFolderWithOptions(valuesFiles, nil, nil, extraChartHintFiles, "", true, absChartFolder, true, &topLevelResult)
		if versionErr := validatePackageChartVersion(chartVersion, chartDef); versionErr != nil {
			internal.Errorln("Error:", versionErr)
			os.Exit(1)
		}

		containerList := types.ContainerImageList{}
		internal.PopulateContainerList(&containerList, &topLevelResult)

		//tempPath := filepath.Join(os.TempDir(), folderName)
		tempPath := folderName // already created for us by above call
		cleanupPaths = append(cleanupPaths, tempPath)

		hideMatchedRegistriesInContainers(containerList.Containers, registryRegexp)
		if err := rewriteHintsFilesForHiddenRegistries(filepath.Join(tempPath, "charts"), registryRegexp); err != nil {
			fmt.Println("Error rewriting hints files for hidden registries:", err)
			os.Exit(1)
		}

		// TODO ensure we only mention each container image once in containers
		// Some things like Kafka, kube-prometheus-stack use the same container image with different runtime settings, and refer to it multiple times in the same chart

		// Copy container images using Skopeo, unless they already exist
		fmt.Println("Fetching any container images required...")
		// TODO Check somehow whether it's a DockerV2 or OCI image repo, and run the appropriate command for this
		ctrFolder := filepath.Join(tempPath, "containers")
		err = os.MkdirAll(ctrFolder, os.ModePerm)
		if err != nil {
			fmt.Println("Error creating containers folder:", ctrFolder, "error:", err)
			os.Exit(1)
		}
		sourceRegistries := make([]string, len(containerList.Containers))
		for ctrIdx, ctr := range containerList.Containers {
			if ctr.RequestedTag == "" && ctr.LatestResolution == "" {
				ctr.RequestedTag = ctr.Tag
			}
			declaredDigest := strings.TrimSpace(ctr.Digest)
			// Correct missing ctr.Registry first

			// try to inspect the container image now to list available tags
			// WARNING: Not specifying a version actually looks for a 'latest' tag, you MUST specify a version if known
			if "" == ctr.Registry {
				slashIdx := strings.Index(ctr.Repository, "/")
				needsFqdn := -1 == slashIdx
				fmt.Println(fmt.Sprintf("DEBUG: slash Index: '%d'", slashIdx))
				if !needsFqdn {
					strToCompare := ctr.Repository[:slashIdx]
					//var fqdnRE = regexp.MustCompile("(?=^.{4,253}$)(^((?!-)[a-zA-Z0-9-]{1,63}(?<!-)\\.)+[a-zA-Z]{2,63}$)") // FAILS TO COMPILE IN GOLANG REGEXP
					var fqdnRE = regexp.MustCompile("^[a-zA-Z0-9._-]+[a-zA-Z0-9](\\.[a-zA-Z0-9._-]+[a-zA-Z0-9])+$")
					needsFqdn = !fqdnRE.MatchString(strToCompare)
					fmt.Println(fmt.Sprintf("DEBUG: strToCompare: '%s' matched? %t", strToCompare, needsFqdn))
				}
				if needsFqdn {
					fmt.Println(fmt.Sprintf("WARNING: Container registry blank for %s. Defaulting to docker.io", ctr.Repository))
					ctr.Registry = "docker.io"
				}
			}

			sourceRegistry := ctr.Registry
			sourceRegistries[ctrIdx] = sourceRegistry
			ctr.ImageFormat = packageImageFormat
			if registryMatchesHideRegexps(ctr.Registry, registryRegexp) {
				ctr.Registry = "" // hide registry hostname from package YAML and archive path
			}
			containerList.Containers[ctrIdx] = ctr

			cf := ctrFolder
			if "" != ctr.Registry {
				cf = filepath.Join(ctrFolder, ctr.Registry)
			}
			ctrFile := filepath.Join(cf, ctr.Repository, ctr.Tag+".tar") // changed so that last filename is the tag version, incase container name and version both have hyphens!
			_, err = os.Stat(ctrFile)
			if err == nil {
				if policyErr := internal.ValidateContainerTagPolicyWithOptions(sourceRegistry+"/"+ctr.Repository, ctr.Tag, declaredDigest, "", internal.LatestTagPolicy{AllowLatest: packageAllowLatestTag, ResolveLatest: packageResolveLatestTag}); policyErr != nil {
					internal.Errorln("Error:", policyErr)
					os.Exit(1)
				}
				conflictRef := containerImageReference(types.ContainerImage{Registry: sourceRegistry, Repository: ctr.Repository, Tag: ctr.Tag})
				if ctr.ImageFormat == types.ContainerImageFormatOCIArchive {
					if conflictErr := checkExistingOCIArchiveDigestConflict(ctrFile, ctrFile, conflictRef, declaredDigest); conflictErr != nil {
						internal.Errorln("Error:", conflictErr)
						os.Exit(1)
					}
				} else if conflictErr := checkExistingImageDigestConflict("docker-archive:"+ctrFile, "", ctrFile, conflictRef, declaredDigest); conflictErr != nil {
					internal.Errorln("Error:", conflictErr)
					os.Exit(1)
				}
				fmt.Println("Container file exists, skipping copy to", ctrFile)
			} else {
				parent := filepath.Dir(ctrFile)
				err = os.MkdirAll(parent, os.ModePerm)
				if err != nil {
					fmt.Println("Error creating container file:", ctrFile, "error:", err)
					os.Exit(1)
				}

				imageUnversionedPath := "docker://" + sourceRegistry + "/" + ctr.Repository
				imagePath := imageUnversionedPath
				requestedTag := ctr.Tag
				inspectedTag := ctr.Tag
				if ctr.Tag != "" {
					imagePath += ":" + ctr.Tag
				}
				skopeoInspectExec := exec.Command("skopeo", skopeoInspectPlatformArgs(imagePath, targetOS, targetArch)...)
				fmt.Println("Executing", skopeoInspectExec.String())
				var skopeoInspectOutput internal.SaveOutput
				skopeoInspectOutput.NoEchoToStdOut = true
				skopeoInspectExec.Stdin = os.Stdin
				skopeoInspectExec.Stdout = &skopeoInspectOutput
				skopeoInspectExec.Stderr = &skopeoInspectOutput
				internal.ConfigureCommand(skopeoInspectExec)
				err = skopeoInspectExec.Run()
				// if this fails, try version prepended with 'v' (Thank kube-state-metrics for this workaround)
				if err != nil {
					fmt.Println("Error inspecting skopeo image:", ctrFile, "at url:", imagePath, "error:", err, "details:", skopeoInspectOutput.String())
					if strings.HasPrefix(ctr.Tag, "v") {
						fmt.Println("Attempting workaround of removing prepended 'v'...")
						imagePath = imageUnversionedPath + ":" + ctr.Tag[1:]
					} else {
						fmt.Println("Attempting workaround of prepending version with 'v'...")
						imagePath = imageUnversionedPath + ":v" + ctr.Tag
					}
					skopeoInspectOutput.Clear()
					skopeoInspectExec = exec.Command("skopeo", skopeoInspectPlatformArgs(imagePath, targetOS, targetArch)...)
					skopeoInspectExec.Stdin = os.Stdin
					skopeoInspectExec.Stdout = &skopeoInspectOutput
					skopeoInspectExec.Stderr = &skopeoInspectOutput
					internal.ConfigureCommand(skopeoInspectExec)
					err = skopeoInspectExec.Run()
					if err == nil {
						msg := ""
						if strings.HasPrefix(ctr.Tag, "v") {
							msg = fmt.Sprintf("You are incorrectly using a container tag version for '%s' of '%s' when it should be '%s'. Please fix this.",
								ctr.Repository, ctr.Tag, ctr.Tag[1:])
							ctr.Tag = ctr.Tag[1:]
						} else {
							msg = fmt.Sprintf("You are incorrectly using a container tag version for '%s' of '%s' when it should be '%s'. Please fix this.",
								ctr.Repository, ctr.Tag, "v"+ctr.Tag)
							ctr.Tag = "v" + ctr.Tag
						}
						inspectedTag = ctr.Tag
						warnings = append(warnings, types.ComplianceWarning{
							Type:      types.ReferencedTypeHelmChart,
							Reference: chartDef.Name + ":" + chartDef.Version,
							Message:   msg,
							Detail:    skopeoInspectOutput.String(),
						})
						ctrFile = filepath.Join(cf, ctr.Repository, ctr.Tag+".tar")
					}
				}
				// if this fails, try 'latest' (Thank Bitnami for this workaround)
				if err != nil {
					fmt.Println("Error inspecting skopeo image:", ctrFile, "at url:", imagePath, "error:", err, "details:", skopeoInspectOutput.String())
					fmt.Println("Attempting workaround of using 'latest' version...")
					skopeoInspectOutput.Clear()
					imagePath = imageUnversionedPath + ":latest"
					skopeoInspectExec = exec.Command("skopeo", skopeoInspectPlatformArgs(imagePath, targetOS, targetArch)...)
					skopeoInspectExec.Stdin = os.Stdin
					skopeoInspectExec.Stdout = &skopeoInspectOutput
					skopeoInspectExec.Stderr = &skopeoInspectOutput
					internal.ConfigureCommand(skopeoInspectExec)
					err = skopeoInspectExec.Run()
					if err == nil {
						warnings = append(warnings, types.ComplianceWarning{
							Type:      types.ReferencedTypeHelmChart,
							Reference: chartDef.Name + ":" + chartDef.Version,
							Message: fmt.Sprintf("You are incorrectly using a container tag version for '%s' of '%s' when it should be '%s'. Please fix this",
								ctr.Repository, ctr.Tag, "latest"),
							Detail: skopeoInspectOutput.String(),
						})
						ctr.Tag = "latest"
						inspectedTag = "latest"
						ctrFile = filepath.Join(cf, ctr.Repository, ctr.Tag+".tar")
					}
				}
				// if this fails, try 'master' (Thank prometheus-community windows-exporter for this workaround)
				if err != nil {
					fmt.Println("Error inspecting skopeo image:", ctrFile, "at url:", imagePath, "error:", err, "details:", skopeoInspectOutput.String())
					fmt.Println("Attempting workaround of using 'master' version...")
					skopeoInspectOutput.Clear()
					imagePath = imageUnversionedPath + ":master"
					skopeoInspectExec = exec.Command("skopeo", skopeoInspectPlatformArgs(imagePath, targetOS, targetArch)...)
					skopeoInspectExec.Stdin = os.Stdin
					skopeoInspectExec.Stdout = &skopeoInspectOutput
					skopeoInspectExec.Stderr = &skopeoInspectOutput
					internal.ConfigureCommand(skopeoInspectExec)
					err = skopeoInspectExec.Run()
					if err == nil {
						warnings = append(warnings, types.ComplianceWarning{
							Type:      types.ReferencedTypeHelmChart,
							Reference: chartDef.Name + ":" + chartDef.Version,
							Message: fmt.Sprintf("You are incorrectly using a container tag version for '%s' of '%s' when it should be '%s'. Please fix this.",
								ctr.Repository, ctr.Tag, "master"),
							Detail: skopeoInspectOutput.String(),
						})
						ctr.Tag = "master"
						inspectedTag = "master"
						ctrFile = filepath.Join(cf, ctr.Repository, ctr.Tag+".tar")
					}
				}
				// If this fails, give up
				var inspectWorked = true
				if err != nil {
					if packageInspectFailureIsFatal(skopeoInspectOutput.String()) {
						internal.Errorln("Error: unable to inspect container image", imagePath, ":", err, strings.TrimSpace(skopeoInspectOutput.String()))
						os.Exit(1)
					}
					imageRef := sourceRegistry + "/" + ctr.Repository
					if ctr.Tag != "" {
						imageRef += ":" + ctr.Tag
					}
					archErr := fmt.Sprintf("container image %q does not support target platform %s/%s", imageRef, targetOS, targetArch)
					internal.Warnln("WARNING:", archErr, "(deferring platform decision to workload scheduling constraints / --wrong-arch-warn-only)")
					fmt.Println("Error inspecting skopeo image:", ctrFile, "at url:", imagePath, "error:", err, "details:", skopeoInspectOutput.String())
					warnings = append(warnings, types.ComplianceWarning{
						Type:      types.ReferencedTypeHelmChart,
						Reference: chartDef.Name + ":" + chartDef.Version,
						Message: fmt.Sprintf("You are incorrectly using a container tag version for '%s' of '%s' when it should be '%s'. Please fix this.",
							ctr.Repository, ctr.Tag, "master"),
					})
					internal.Warnln("WARNING: We are continuing package creation without this container because it does not support the target platform. Your deployments may fail as a result, depending upon the helm chart's internal logic.")
					inspectWorked = false
				}
				if inspectWorked {
					// Now parse output and set Digest to this value
					var inspectData = types.SkopeoInspectResult{}
					err = yaml.Unmarshal(skopeoInspectOutput.SavedOutput, &inspectData)
					if err != nil {
						fmt.Println("Error unmarshaling inspect result:", ctrFile, "error:", err)
						os.Exit(1)
					}
					// Choose the requested version, latest, or first listed (most recent) tag
					// from the registry's RepoTags, then inspect that tag for its digest before copy.
					selectedTag := internal.SelectContainerTagFromInspect(requestedTag, inspectData)
					if selectedTag != "" && selectedTag != inspectedTag {
						selectedImagePath := imageUnversionedPath + ":" + selectedTag
						selectedInspectOutput := internal.SaveOutput{NoEchoToStdOut: true}
						selectedInspectExec := exec.Command("skopeo", skopeoInspectPlatformArgs(selectedImagePath, targetOS, targetArch)...)
						fmt.Println("Executing", selectedInspectExec.String())
						selectedInspectExec.Stdin = os.Stdin
						selectedInspectExec.Stdout = &selectedInspectOutput
						selectedInspectExec.Stderr = &selectedInspectOutput
						internal.ConfigureCommand(selectedInspectExec)
						if selectedErr := selectedInspectExec.Run(); selectedErr != nil {
							internal.Warnln("WARNING: Could not inspect selected tag", selectedTag, "at url:", selectedImagePath, "error:", selectedErr, "details:", selectedInspectOutput.String())
						} else {
							selectedInspectData := types.SkopeoInspectResult{}
							if selectedErr := yaml.Unmarshal(selectedInspectOutput.SavedOutput, &selectedInspectData); selectedErr != nil {
								internal.Warnln("WARNING: Could not unmarshal inspect result for selected tag", selectedTag, "error:", selectedErr)
							} else {
								if requestedTag != "" && selectedTag != requestedTag {
									warnings = append(warnings, types.ComplianceWarning{
										Type:      types.ReferencedTypeHelmChart,
										Reference: chartDef.Name + ":" + chartDef.Version,
										Message: fmt.Sprintf("You are incorrectly using a container tag version for '%s' of '%s' when it should be '%s'. Please fix this.",
											ctr.Repository, requestedTag, selectedTag),
										Detail: selectedInspectOutput.String(),
									})
								}
								inspectData = selectedInspectData
								ctr.Tag = selectedTag
								inspectedTag = selectedTag
							}
						}
					}
					imageRefForArch := sourceRegistry + "/" + ctr.Repository
					if ctr.Tag != "" {
						imageRefForArch += ":" + ctr.Tag
					}
					if archErr := internal.ValidateTargetImageArchitecture(imageRefForArch, inspectData.OS, inspectData.Architecture, targetOS, targetArch); archErr != nil {
						internal.Warnln("WARNING:", archErr.Error(), "(deferring platform decision to workload scheduling constraints / --wrong-arch-warn-only)")
						continue
					}
					suggestedTag := internal.SuggestedPinnedContainerTagFromInspect(requestedTag, inspectData)
					if policyErr := internal.ValidateContainerTagPolicyWithOptions(sourceRegistry+"/"+ctr.Repository, ctr.Tag, declaredDigest, suggestedTag, internal.LatestTagPolicy{AllowLatest: packageAllowLatestTag, ResolveLatest: packageResolveLatestTag}); policyErr != nil {
						internal.Errorln("Error:", policyErr)
						os.Exit(1)
					}
					// If Digest already set, validate the digest is the SAME
					if "" != ctr.Digest && "" != inspectData.Digest {
						if inspectData.Digest != ctr.Digest {
							warnings = append(warnings, types.ComplianceWarning{
								Type:      types.ReferencedTypeContainerImage,
								Reference: ctr.Repository + ":" + ctr.Tag + "@" + ctr.Digest,
								Message: fmt.Sprintf("You are incorrectly using a container digest for '%s' of '%s' when it should be '%s'. Please fix this.",
									ctr.Repository, ctr.Digest, inspectData.Digest),
							})
							internal.Warnln("WARNING: Declared digest for container in helm and in registry are different. Helm digest:", ctr.Digest, "registry digest:", inspectData.Digest, "Continuing anyway. Overwriting Digest value.")
						}
					}
					// Set container digest
					ctr.Digest = inspectData.Digest
					containerList.Containers[ctrIdx] = ctr // sets the value

					// Update incase the change in Tag means ctrFile needs changing
					// Recheck ctrFile incase the corrected version already exists
					ctrFile = filepath.Join(cf, ctr.Repository, ctr.Tag+".tar") // changed so that last filename is the tag version, incase container name and version both have hyphens!
					_, err = os.Stat(ctrFile)
					if err == nil {
						fmt.Println("Container folder exists, skipping copy to", ctrFile)
					} else {
						srcPath := "docker://" + sourceRegistry + "/" + ctr.Repository + ":" + ctr.Tag
						if ctr.Digest != "" {
							srcPath = "docker://" + sourceRegistry + "/" + ctr.Repository + "@" + ctr.Digest
						}
						copyOutput, copyErr := copyContainerImageToArchive(srcPath, ctrFile, ctr.ImageFormat, targetOS, targetArch, packageRegistryConfig)
						if copyErr != nil {
							fmt.Println("Error running container image copy:", copyErr, "details:", copyOutput)
							if internal.IsWrongArchitectureMessage(copyOutput) {
								imageRef := sourceRegistry + "/" + ctr.Repository
								if ctr.Tag != "" {
									imageRef += ":" + ctr.Tag
								}
								archErr := fmt.Sprintf("container image %q does not support target platform %s/%s", imageRef, targetOS, targetArch)
								internal.Warnln("WARNING:", archErr, "(deferring platform decision to workload scheduling constraints / --wrong-arch-warn-only)")
								continue
							}
							if !packageAllowLatestTag && !packageResolveLatestTag && declaredDigest == "" {
								imageRef := sourceRegistry + "/" + ctr.Repository
								suggestedTag := internal.SuggestedPinnedContainerTagFromInspect(requestedTag, inspectData)
								msg := fmt.Sprintf("container image %q copy failed and fallback to the 'latest' tag is disabled", imageRef)
								if suggestedTag != "" {
									msg += fmt.Sprintf("; pin a specific tag (for example %q)", suggestedTag)
								} else {
									msg += "; pin a specific version tag or digest"
								}
								msg += ", or pass --allow-latest-tag to allow it, or --resolve-latest-tag to use a verified alias"
								internal.Errorln("Error:", msg)
								os.Exit(1)
							}
							fmt.Println("Trying backup approach of using tag 'latest' (Needed for many Bitnami container images)")
							srcPath = "docker://" + sourceRegistry + "/" + ctr.Repository + ":latest"
							copyOutput, copyErr = copyContainerImageToArchive(srcPath, ctrFile, ctr.ImageFormat, targetOS, targetArch, packageRegistryConfig)
							if copyErr != nil {
								fmt.Println("Error running container image copy using latest tag:", copyErr, "details:", copyOutput)
								warnings = append(warnings, types.ComplianceWarning{
									Type:      types.ReferencedTypeContainerImage,
									Reference: ctr.Repository + ":" + ctr.Tag + "@" + ctr.Digest,
									Message: fmt.Sprintf("Your container manifest uses a tag for '%s' of '%s', with no fallback version detected (E.g. latest). Please fix this.",
										ctr.Repository, ctr.Tag),
									Detail: copyOutput,
								})
								internal.Errorln("Error: container image", srcPath, "could not be copied:", copyErr, strings.TrimSpace(copyOutput))
								os.Exit(1)
							} else {
								warnings = append(warnings, types.ComplianceWarning{
									Type:      types.ReferencedTypeContainerImage,
									Reference: ctr.Repository + ":" + ctr.Tag + "@" + ctr.Digest,
									Message: fmt.Sprintf("Your container manifest uses a tag for '%s' of '%s',  but a fallback of '%s'. Please fix this.",
										ctr.Repository, ctr.Tag, "latest"),
								})

								warnings = append(warnings, types.ComplianceWarning{
									Type:      types.ReferencedTypeContainerImage,
									Reference: ctr.Repository + ":" + ctr.Tag + "@" + ctr.Digest,
									Message: fmt.Sprintf("Your container manifest uses the 'latest' tag for '%s' instead of a valid specific version number or digest. Please fix this.",
										ctr.Repository),
								})

								fmt.Println(fmt.Sprintf("WARNING: We are continuing package creation with this container at the '%s' version, but marked with tag '%s'. Your deployments may fail as a result, depending upon the helm chart's internal logic.",
									"latest", ctr.Tag))
							}
						}
						// TODO verify sha, if it exists and we didn't download using the SHA itself
					}
				}
			}
			// TODO if there's an error, delete the folder so it downloads on the next execution
		}

		rootChartDir := filepath.Join(tempPath, "charts", chartDef.Name+"-"+chartDef.Version)
		finalContainers, skippedContainers, finaliseErr := finaliseContainerDigestsWithOptions(tempPath, containerList.Containers, sourceRegistries, targetOS, targetArch, ContainerDigestOptions{WarnOnly: packageWrongArchWarnOnly, AllowLatest: packageAllowLatestTag, ResolveLatest: packageResolveLatestTag}, filepath.Join(tempPath, "charts"), rootChartDir, valuesFiles)
		if finaliseErr != nil {
			internal.Errorln("Error:", finaliseErr)
			os.Exit(1)
		}
		containerList.Containers = finalContainers

		for _, versionWarning := range internal.DetectContainerVersionWarnings(containerList.Containers) {
			fmt.Println(versionWarning.Message())
		}
		containerList.Containers = internal.DeduplicateContainerImages(containerList.Containers)
		if err := internal.SynchroniseHintsWithContainers(filepath.Join(tempPath, "charts"), containerList.Containers); err != nil {
			fmt.Println("Error synchronising hints files with packaged containers:", err)
			os.Exit(1)
		}

		var sanitiseMap map[string]string
		if packageSanitise {
			sanitiseMap = buildSanitiseRegistryMap(collectSanitiseRegistries(containerList.Containers, skippedContainers))
			containerList.Containers = neutraliseContainerRegistries(containerList.Containers, sanitiseMap)
			skippedContainers = neutraliseSkippedRegistries(skippedContainers, sanitiseMap)
		}

		// Now write our summary file - done here so container digests are known
		fmt.Println("Writing kod package file...")
		pkgDef := newPackageDefinition(chartDef, containerList.Containers, targetArch)
		pkgDef.SkippedContainers = skippedContainers
		pkgDef.SignatureAlgorithm = signingKeys.Scheme
		pkgBytes, err := yaml.Marshal(pkgDef)
		if err != nil {
			fmt.Println("Error marshalling kod-package.yaml", err)
			os.Exit(1)
		}
		packageFilePath := filepath.Join(tempPath, "kod-package.yaml")
		err = os.WriteFile(packageFilePath, pkgBytes, os.ModePerm)
		if err != nil {
			fmt.Println("Error writing kod-package.yaml", err)
			os.Exit(1)
		}
		fmt.Println("Written package definition to temporary file", packageFilePath)

		fmt.Println("Writing compliance report file...")
		warnBytes, err := yaml.Marshal(newComplianceReport(time.Now().Format(time.RFC3339), warnings))
		if err != nil {
			fmt.Println("Error marshalling kod-compliance-report.yaml", err)
			os.Exit(1)
		}
		warnFilePath := filepath.Join(tempPath, "kod-compliance-report.yaml")
		err = os.WriteFile(warnFilePath, warnBytes, os.ModePerm)
		if err != nil {
			fmt.Println("Error writing kod-compliance-report.yaml", err)
			os.Exit(1)
		}
		fmt.Println("Written compliance report to temporary file", warnFilePath)

		if len(namespacesBytes) > 0 {
			namespacesPath := filepath.Join(tempPath, types.KodNamespacesFileName)
			if err := os.WriteFile(namespacesPath, namespacesBytes, 0o644); err != nil {
				fmt.Println("Error writing embedded namespaces file:", err)
				os.Exit(1)
			}
			fmt.Println("Embedded namespaces configuration from", packageNamespacesFile)
		}

		if err := internal.DereferenceSymlinks(tempPath); err != nil {
			fmt.Println("Error materialising package symlinks:", err)
			os.Exit(1)
		}
		if packageSanitise {
			if err := applySanitiseToPackage(tempPath, sanitiseMap); err != nil {
				fmt.Println("Error sanitising package registries:", err)
				os.Exit(1)
			}
			internal.Infoln(fmt.Sprintf("Sanitised %d container registry name(s) in the package.", len(sanitiseMap)))
		}
		sbomComponents := []supplychain.SBOMComponent{{Kind: "chart", Name: chartDef.Name, Version: chartDef.Version, PURL: "pkg:helm/" + chartDef.Name + "@" + chartDef.Version, Comment: "knownUnknown=supplier,licence"}}
		sbomComponents = append(sbomComponents, sbomComponentsForContainers(pkgDef.Containers)...)
		sbomPath, sbomBytes, sbomErr := writePackageSBOM(tempPath, chartDef.Name, chartDef.Version, "helm", targetOS+"-"+targetArch, "package", signingKeys.Scheme, sbomComponents, []string{"supplier", "licence"})
		if sbomErr != nil {
			fmt.Println("Error writing SBOM:", sbomErr)
			os.Exit(1)
		}
		if _, sumErr := supplychain.WriteSumfile(tempPath); sumErr != nil {
			fmt.Println("Error writing package sumfile:", sumErr)
			os.Exit(1)
		}

		internal.EmojiLineln("📦", "Creating final package archive (.kodpkg) ...")

		//firstFolder := filepath.Base(folderName)
		firstFolder := "kod-" + chartDef.Name + "-" + chartDef.Version
		packagePath := internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), "kod-"+chartDef.Name+"-"+chartDef.Version+".kodpkg"), targetOS, targetArch)

		// Using tar command as a much faster option than the archives module
		// Also added progress dots as per DoUnpack command use of tar
		// Note: The below escaping doesn't work when passing directly to exec, you need to use bash's escaping
		if err := createPackageArchive(context.Background(), tempPath, packagePath, firstFolder); err != nil {
			fmt.Println("Error writing kod package archive", err)
			os.Exit(1)
		}
		fmt.Println("Package archive created with external tar:", packagePath)

		// Now package the temp folder as a tar.xz but with the kodpkg extension
		//	tempPath: firstFolder,
		//})
		//if err != nil {
		//	fmt.Println("Error specifying kod package archive", err)
		//	os.Exit(1)
		//}

		// create the output file we'll write to
		//out, err := os.Create(packagePath)
		//if err != nil {
		//	fmt.Println("Error creating kod package archive", err)
		//	os.Exit(1)
		//}
		//defer out.Close()

		// we can use the CompressedArchive type to gzip a tarball
		// (since we're writing, we only set Archival, but if you're
		// going to read, set Extraction)
		//}
		//
		//// create the archive
		//err = format.Archive(context.Background(), out, files)
		if err := signPackageArtifacts(packagePath, sbomPath, sbomBytes, signingKeys); err != nil {
			fmt.Println("Error signing package:", err)
			os.Exit(1)
		}

		if len(warnings) > 0 {
			internal.Warnln("WARNING: Kod package archive was created with compliance warnings. See this file for details:",
				warnFilePath)
		}

		internal.Successln("Package written to", packagePath)
		if effectivePackageOCI {
			fmt.Println("Creating OCI wrapper (.kodoci) ...")
			ociResult, ociErr := createSignedOCIWrapper(packagePath, strings.TrimSuffix(packagePath, ".kodpkg")+".kodoci", targetArch, signingKeys, sbomPath, sbomBytes)
			if ociErr != nil {
				fmt.Println("Error creating OCI wrapper:", ociErr)
				os.Exit(1)
			}
			fmt.Println("OCI wrapper written to", ociResult.OutputPath)
			fmt.Println("OCI manifest digest:", ociResult.ManifestDigest)
		}
		if packageCleanup {
			cleanupTempPaths(cleanupPaths)
		}
		internal.Successln("Done.")
	},
}

func init() {
	rootCmd.AddCommand(packageCmd)

	// Here you will define your flags and configuration settings.

	// Cobra supports Persistent Flags which will work for this command
	// and all subcommands, e.g.:
	// packageCmd.PersistentFlags().String("foo", "", "A help for foo")

	// Cobra supports local flags which will only run when this command
	// is called directly, e.g.:
	// packageCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")
	packageCmd.Flags().StringVarP(&chartPath, "chart", "c", ".", "Folder path containing the local Helm chart to package, local Helmfile YAML path, or the repository path if a remote chart (See -r)")
	packageCmd.Flags().StringVarP(&chartRegistry, "registry", "r", "", "Registry URL of helm or OCI repo if the chart is remote")
	packageCmd.Flags().StringVarP(&chartVersion, "chart-version", "v", "", "Helm chart version to package (for HTTPS/OCI repositories and to validate a pinned local chart version)")
	packageCmd.Flags().StringArrayVarP(&valuesFiles, "values", "f", []string{}, "Helm values file(s) for chart packages, or Helmfile state-values override file(s) for Helmfile packages")
	packageCmd.Flags().StringVar(&packageNamespacesFile, "namespaces", "", "Path to a kod-namespaces.yaml namespace configuration file to validate and embed unchanged in the package")
	packageCmd.Flags().StringArrayVarP(&hideRegistries, "hide-registries", "H", []string{}, "Regex for container registries to hide in packaged output (repeat -H/--hide-registries for multiple patterns; .* hides all registries)")
	packageCmd.Flags().BoolVar(&packageOCI, "oci", true, "Create an OCI wrapper (.kodoci) beside the .kodpkg when ORAS v1.5.0+ is available (default true; use --oci=false for legacy .kodpkg-only output)")
	packageCmd.Flags().BoolVar(&packageNoDockerFallback, "no-docker-fallback", false, "Fail instead of falling back to legacy .kodpkg-only output when ORAS is unavailable")
	packageCmd.Flags().StringVar(&packageRegistryConfig, "registry-config", "", "Path to an ORAS/Docker-style registry authentication config file for oci:// .kodinfo inputs and ORAS OCI container image archive copies")
	packageCmd.Flags().StringVar(&packageImageFormat, "image-format", types.ContainerImageFormatDockerArchive, "Container image archive format stored in the .kodpkg: docker-archive (Skopeo, default) or oci-archive (ORAS OCI layout archive)")
	packageCmd.Flags().BoolVar(&packageHelm4, "helm4", false, "Use a separate Helm v4 executable (KOD_HELM4_BIN or helm4 on PATH) instead of the default Helm 3")
	packageCmd.Flags().StringArrayVar(&packageHelmfileSelector, "selector", []string{}, "Helmfile release selector (repeatable, Helmfile syntax; Helmfile inputs only)")
	packageCmd.Flags().StringVar(&packageHelmfileEnvironment, "environment", "default", "Helmfile environment name (Helmfile inputs only)")
	packageCmd.Flags().BoolVar(&packageAllowLatestTag, "allow-latest-tag", false, "Allow container images using the 'latest' tag (or an absent tag resolving to latest), keeping the tag as latest while resolving and using the digest where supported instead of rejecting them when no verified non-latest alias is available; combinable with --resolve-latest-tag")
	packageCmd.Flags().BoolVar(&packageResolveLatestTag, "resolve-latest-tag", true, "Resolve latest-tag images to a verified non-latest alias tag pointing at the same selected manifest digest (longest tag, then lexicographic tie-break); enabled by default; combinable with --allow-latest-tag")
	packageCmd.Flags().BoolVar(&packageNoResolveLatestTag, "no-resolve-latest-tag", false, "Disable the default resolution of latest-tag images to verified non-latest alias tags; latest tags are rejected unless --allow-latest-tag is also set")
	packageCmd.Flags().BoolVar(&packageCleanup, "cleanup", false, "Remove temporary working folder after successful package creation")
	packageCmd.Flags().BoolVar(&packageSanitise, "sanitise", false, "Neutralise container registry hostnames in the packaged chart, hints, metadata and SBOM with Kod-generated placeholder names")
	packageCmd.Flags().StringVar(&packageTargetOS, "os", runtime.GOOS, "Target operating system for the package and generated filename suffix (one platform per invocation)")
	packageCmd.Flags().StringVar(&packageTargetArch, "arch", runtime.GOARCH, "Target architecture for the package and generated filename suffix (one architecture per invocation; --arch=all is not supported)")
	packageCmd.Flags().BoolVar(&packageWrongArchWarnOnly, "wrong-arch-warn-only", false, "Warn instead of failing when a requested container image does not support the target platform")
	packageCmd.Flags().StringVar(&packageSignatureAlgorithm, "signature-algorithm", supplychain.DefaultSignatureAlgorithm, "Package signature algorithm: p521+ml-dsa87 (default), p521, p384 or p384+ml-dsa87")
}

func chartDownloadKey(registry, chartPath, version string) string {
	key := registry + chartPath
	if version = strings.TrimSpace(version); version != "" {
		key += "@" + version
	}
	return key
}

// packageInspectFailureIsFatal reports whether a failed Skopeo inspection
// must abort package creation. Only a documented wrong-architecture mismatch
// is allowed to continue without the container.
func packageInspectFailureIsFatal(output string) bool {
	return !internal.IsWrongArchitectureMessage(output)
}

// ociChartReferenceWithPath appends a chart path to an OCI registry URL when
// the URL does not already end with that chart path. A .kodinfo chart
// repository is documented as the full OCI chart URL, while CLI -r values are
// often repository bases requiring -c to complete the reference.
func ociChartReferenceWithPath(registry, chartPath string) (string, bool) {
	chartPath = strings.TrimSpace(chartPath)
	if chartPath == "" || chartPath == "." {
		return registry, false
	}
	trimmed := strings.TrimSuffix(strings.TrimSpace(registry), "/")
	if strings.HasSuffix(trimmed, "/"+chartPath) {
		return registry, false
	}
	return trimmed + "/" + chartPath, true
}

// effectiveResolveLatestTag resolves the --resolve-latest-tag / --no-resolve-latest-tag
// flag combination. Resolution is enabled by default; --no-resolve-latest-tag (or
// --resolve-latest-tag=false) disables it; explicitly enabling both flags is an error.
func effectiveResolveLatestTag(resolveChanged, resolveValue, noResolveChanged, noResolveValue bool) (bool, error) {
	if resolveChanged && noResolveChanged && resolveValue && noResolveValue {
		return false, fmt.Errorf("--resolve-latest-tag and --no-resolve-latest-tag cannot be used together")
	}
	if noResolveChanged && noResolveValue {
		return false, nil
	}
	if resolveChanged {
		return resolveValue, nil
	}
	return true, nil
}

func applyPackageLatestTagFlags(cmd *cobra.Command) error {
	effective, err := effectiveResolveLatestTag(
		cmd.Flags().Changed("resolve-latest-tag"), packageResolveLatestTag,
		cmd.Flags().Changed("no-resolve-latest-tag"), packageNoResolveLatestTag)
	if err != nil {
		return err
	}
	packageResolveLatestTag = effective
	return nil
}

func validatePackageSanitiseFlags(sanitise bool, hide []string) error {
	if sanitise && len(hide) > 0 {
		return fmt.Errorf("--sanitise cannot be combined with -H/--hide-registries; use --sanitise to neutralise all registries or -H to hide selected registries")
	}
	return nil
}

func appendChartVersionArgs(args []string, version string) []string {
	if version = strings.TrimSpace(version); version != "" {
		args = append(args, "--version", version)
	}
	return args
}

func helmPullArgs(chartRef, chartFolder, version string) []string {
	args := []string{"pull", chartRef}
	args = appendChartVersionArgs(args, version)
	return append(args, "--untar", "--untardir", chartFolder)
}

func validatePackageChartVersion(requestedVersion string, chartDef types.HelmChart) error {
	requestedVersion = strings.TrimSpace(requestedVersion)
	if requestedVersion == "" {
		return nil
	}
	if chartDef.Version != requestedVersion {
		return fmt.Errorf("chart %q version is %q but --chart-version requested %q", chartDef.Name, chartDef.Version, requestedVersion)
	}
	return nil
}

// compileHideRegistryRegexps validates and compiles the --hide-registries patterns.
func compileHideRegistryRegexps(registries []string) ([]*regexp.Regexp, []string) {
	var registryRegexp []*regexp.Regexp
	var errs []string
	for _, reg := range registries {
		if strings.TrimSpace(reg) == "" {
			errs = append(errs, "ERROR: --hide-registries REGISTRY must not be empty")
			continue
		}
		if strings.HasPrefix(reg, "https://") || strings.HasPrefix(reg, "http://") || strings.HasPrefix(reg, "oci://") {
			errs = append(errs, "ERROR: --hide-registries REGISTRY must not start with https:// or http:// or oci://")
			continue
		}
		re, err := regexp.Compile("^" + reg + "$")
		if err != nil {
			errs = append(errs, "Error compiling hide-registries regexp, registry: "+reg+", error: "+err.Error())
			continue
		}
		registryRegexp = append(registryRegexp, re)
	}
	return registryRegexp, errs
}
