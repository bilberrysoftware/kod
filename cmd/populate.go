/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"kod/internal"
	"kod/internal/supplychain"
	"kod/types"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var populatePackagePath string
var populateRegistryUrl string
var populateProjectFolder string
var populateOutputPath string
var populateNoDigests bool
var populateAllowLatestTag bool
var populateOutputCommandsOnly bool
var populateNoDockerFallback bool
var populateHelmProject string
var populateSignatureAlgorithm string

func validatePopulateOutputMode(outputCommandsOnly, noDockerFallback bool) error {
	if outputCommandsOnly && noDockerFallback {
		return fmt.Errorf("--no-docker-fallback cannot be used with --output-commands-only on populate")
	}
	return nil
}

var populateCmd = &cobra.Command{
	Use:   "populate",
	Short: "Copies a package's images into a registry and writes a portable .kodapp",
	Args:  cobra.NoArgs,
	Long: `Copies container images from a .kodpkg or .kodoci into the target container
registry and writes a .kodapp deployment record containing the chart, hints,
package-time values, a Helm values file with the populated image references,
kod-package-local.yaml (original-to-local container provenance) and a minimal
kod-app.yaml metadata delta with top-level arch and package checksums.
The input .kodpkg/.kodoci is not modified or repackaged. Container images tagged
'latest' (or with an absent tag) are rejected by default; pass --allow-latest-tag
to allow them explicitly. Before copying each image, Kod refuses to overwrite a
destination tag that already exists with a different digest. Generated .kodapp
filenames include the package target platform as -<os>-<arch> before the extension.

Kod checks skopeo login before copying and verifies all required package container
archives exist before any copy. Packaged Helm charts are stored in the target OCI
registry as Helm chart artefacts (default project kod/charts) using the helm CLI
and recorded in the optional kod-oci-charts.yaml inside the .kodapp, while the
bundled charts remain in the .kodapp for compatibility. If helm or the target
registry lacks OCI Helm chart support, Kod warns and falls back to legacy
bundled-chart output unless --no-docker-fallback is set; authentication, network
and digest errors fail. The populate role needs skopeo, helm and registry write
credentials; it does not require kubectl or cluster access. The resulting .kodapp
can be passed to a deploy-only role using 'kod deploy -p <file.kodapp>' (stored
chart references require Helm registry read access from the deploy host).

With --output-commands-only, stdout contains only the mutating skopeo copy
command lines in package order; no .kodapp is written and no registry calls are
made. A local ./.kod-commands/<package>-<version>-<os>-<arch>/ staging tree is
created for the archive paths. --output-commands-only emits no chart push
commands and cannot be combined with --no-docker-fallback.

Examples:
  kod populate -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080
  kod populate -p /tmp/kod-cert-manager-v1.22.0.kodoci -r https://myregistry:8080 -j public_copy -o ./cert-manager.kodapp
  kod populate -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080 --no-digests
`,
	Run: func(cmd *cobra.Command, args []string) {
		if helmModeErr := configureHelmMode(populateHelm4); helmModeErr != nil {
			internal.Errorln("Error:", helmModeErr)
			os.Exit(1)
		}
		if err := validateProjectPathValue(populateHelmProject, "--helm-project"); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := validatePopulateOutputMode(populateOutputCommandsOnly, populateNoDockerFallback); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if populateOutputCommandsOnly {
			if err := runPopulateEmit(populateInputs{
				PackagePath:   populatePackagePath,
				RegistryURL:   populateRegistryUrl,
				ProjectFolder: populateProjectFolder,
				OutputPath:    populateOutputPath,
			}, populateNoDigests, populateAllowLatestTag); err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				os.Exit(1)
			}
			return
		}
		if err := validatePopulateInputs(populateInputs{
			PackagePath:   populatePackagePath,
			RegistryURL:   populateRegistryUrl,
			ProjectFolder: populateProjectFolder,
			OutputPath:    populateOutputPath,
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		signingKeys, signingErr := supplychain.PrepareSigning(populateSignatureAlgorithm)
		if signingErr != nil {
			internal.Errorln("Error:", signingErr)
			os.Exit(1)
		}
		if !internal.CommandExists("skopeo") {
			fmt.Println("skopeo not installed. Cannot proceed. Exiting.")
			os.Exit(1)
		}
		if _, loginErr := checkSkopeoLogin(populateRegistryUrl); loginErr != nil {
			internal.Errorln("Error:", loginErr)
			os.Exit(1)
		}
		if strings.TrimSpace(populateProjectFolder) == "" {
			populateProjectFolder = "kod/containers"
		}

		absInput, err := filepath.Abs(populatePackagePath)
		if err != nil {
			fmt.Println("Error resolving package path:", err)
			os.Exit(1)
		}
		if _, verifyErr := supplychain.VerifyArchive(absInput, supplychain.VerifyOptions{TrustAnchorPath: trustAnchorPath}); verifyErr != nil {
			fmt.Println("Error verifying package:", verifyErr)
			os.Exit(1)
		}
		var wrapperMetadata *types.KodAppMetadataWrapper
		if strings.HasSuffix(strings.ToLower(absInput), ".kodoci") {
			inspect, inspectErr := internal.InspectOCIKodoci(absInput)
			if inspectErr != nil {
				fmt.Println("Error reading .kodoci wrapper metadata:", inspectErr)
				os.Exit(1)
			}
			wrapperMetadata = &types.KodAppMetadataWrapper{
				Filename:          filepath.Base(absInput),
				ManifestDigest:    inspect.Manifest.Digest,
				KodpkgLayerDigest: inspect.Layer.Digest,
			}
		}
		resolvedPackagePath, cleanupInput, err := resolveKodpkgInput(absInput)
		if err != nil {
			fmt.Println("Error preparing package input:", err)
			os.Exit(1)
		}
		defer cleanupInput()

		sourceDigest, err := internal.KodAppFileSHA256(resolvedPackagePath)
		if err != nil {
			fmt.Println("Error hashing source package:", err)
			os.Exit(1)
		}
		sourceFormatVersion, err := internal.KodpkgFormatVersion(resolvedPackagePath)
		if err != nil {
			fmt.Println("Error reading source package metadata:", err)
			os.Exit(1)
		}

		tmpFolder, err := internal.DoUnpack(context.Background(), resolvedPackagePath, true)
		if err != nil {
			fmt.Println("Error performing unpack", err)
			os.Exit(1)
		}
		defer os.RemoveAll(tmpFolder)

		kodPackage, hints, err := loadPackageAndHints(tmpFolder)
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := validateRequiredContainerArchives(tmpFolder, kodPackage.Containers); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := validateContainerTagList(kodPackage.Containers, !populateNoDigests, populateAllowLatestTag); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		packageArch, archErr := internal.NormalizeArchitecture(kodPackage.Arch)
		if archErr != nil {
			internal.Errorln("Error: package has invalid architecture:", archErr)
			os.Exit(1)
		}
		if packageArch == "multi" {
			internal.Errorln("Error: package architecture \"multi\" is not a single target architecture")
			os.Exit(1)
		}
		targetOS := runtime.GOOS
		if suffixOS, suffixArch, ok := internal.ParsePlatformSuffix(filepath.Base(absInput)); ok {
			if suffixArch != packageArch {
				internal.Errorln("Error: input filename records architecture", suffixArch, "but package metadata arch is", packageArch)
				os.Exit(1)
			}
			targetOS = suffixOS
		}
		registryHost := normaliseRegistryHost(populateRegistryUrl)
		projectPath := normaliseProjectPath(populateProjectFolder)
		var ociCharts *types.KodOCiCharts
		if kodPackage.Type == "helm" || kodPackage.Helmfile != nil {
			chartsDoc, chartErr := uploadPackageChartsToOCI(tmpFolder, &kodPackage, registryHost, normaliseProjectPath(populateHelmProject))
			if chartErr != nil {
				if IsChartOCIUnsupported(chartErr) {
					if populateNoDockerFallback {
						internal.Errorln("Error: OCI Helm chart storage is unavailable:", chartErr)
						os.Exit(1)
					}
					internal.Warnln("WARNING: OCI Helm chart storage is unavailable (" + chartErr.Error() + "); falling back to legacy bundled charts in the .kodapp (pass --no-docker-fallback to fail instead)")
				} else {
					internal.Errorln("Error storing Helm charts in the OCI target registry:", chartErr)
					os.Exit(1)
				}
			} else {
				ociCharts = chartsDoc
			}
		}
		populateResult, err := populateContainersIntoRegistryDetailed(tmpFolder, kodPackage, &hints, populateRegistryUrl, populateProjectFolder, true)
		if err != nil {
			fmt.Println("Error populating containers:", err)
			os.Exit(1)
		}
		containerFileMap := populateResult.ContainerFileMap
		fallbackTagPaths := populateResult.FallbackTagPaths
		var valuesFile map[string]interface{}
		if kodPackage.Type != "helmfile" {
			valuesFile = generateDeploymentValues(hints, containerFileMap, fallbackTagPaths, nil, populateNoDigests)
		}

		buildRoot, err := os.MkdirTemp("", "kod-app-build-*")
		if err != nil {
			fmt.Println("Error creating temporary .kodapp build directory:", err)
			os.Exit(1)
		}
		defer os.RemoveAll(buildRoot)
		appTopFolder := "kod-app-" + kodPackage.Name + "-" + kodPackage.Version
		appRoot := filepath.Join(buildRoot, appTopFolder)
		if err := os.MkdirAll(appRoot, 0o755); err != nil {
			fmt.Println("Error creating .kodapp staging folder:", err)
			os.Exit(1)
		}
		if err := internal.CopyDirectoryTree(filepath.Join(tmpFolder, "charts"), filepath.Join(appRoot, "charts")); err != nil {
			fmt.Println("Error copying chart tree into .kodapp:", err)
			os.Exit(1)
		}
		packageCopy, err := os.ReadFile(filepath.Join(tmpFolder, "kod-package.yaml"))
		if err != nil {
			fmt.Println("Error reading kod-package.yaml for .kodapp:", err)
			os.Exit(1)
		}
		var packageMeta map[string]interface{}
		if err := yaml.Unmarshal(packageCopy, &packageMeta); err != nil {
			fmt.Println("Error parsing kod-package.yaml for .kodapp:", err)
			os.Exit(1)
		}
		packageMeta["signatureAlgorithm"] = signingKeys.Scheme
		packageCopy, err = yaml.Marshal(packageMeta)
		if err != nil {
			fmt.Println("Error rewriting kod-package.yaml for .kodapp:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(appRoot, "kod-package.yaml"), packageCopy, 0o644); err != nil {
			fmt.Println("Error writing kod-package.yaml into .kodapp:", err)
			os.Exit(1)
		}
		if complianceBytes, err := os.ReadFile(filepath.Join(tmpFolder, "kod-compliance-report.yaml")); err == nil {
			if err := os.WriteFile(filepath.Join(appRoot, "kod-compliance-report.yaml"), complianceBytes, 0o644); err != nil {
				fmt.Println("Error writing compliance report into .kodapp:", err)
				os.Exit(1)
			}
		}
		if kodPackage.Type == "helmfile" {
			chartHints, splitErr := splitHelmfileHints(tmpFolder, kodPackage, hints)
			if splitErr != nil {
				fmt.Println("Error splitting helmfile hints for .kodapp:", splitErr)
				os.Exit(1)
			}
			_, valuesByChart, valuesErr := writeHelmfileChartValuesFromHints(tmpFolder, chartHints, containerFileMap, fallbackTagPaths, nil, populateNoDigests)
			if valuesErr != nil {
				fmt.Println("Error generating helmfile values for .kodapp:", valuesErr)
				os.Exit(1)
			}
			valuesFile = map[string]interface{}{"charts": valuesByChart}
			helmfileSource := filepath.Join(tmpFolder, "helmfile")
			if _, statErr := os.Stat(helmfileSource); statErr == nil {
				if err := internal.CopyDirectoryTree(helmfileSource, filepath.Join(appRoot, "helmfile")); err != nil {
					fmt.Println("Error copying helmfile assets into .kodapp:", err)
					os.Exit(1)
				}
			}
		}
		if namespacesBytes, readErr := os.ReadFile(filepath.Join(tmpFolder, types.KodNamespacesFileName)); readErr == nil {
			if _, validateErr := internal.ValidateNamespacesBytes(namespacesBytes); validateErr != nil {
				fmt.Println("Error validating namespaces configuration for .kodapp:", validateErr)
				os.Exit(1)
			}
			if err := os.WriteFile(filepath.Join(appRoot, types.KodNamespacesFileName), namespacesBytes, 0o644); err != nil {
				fmt.Println("Error writing namespaces configuration into .kodapp:", err)
				os.Exit(1)
			}
		} else if !os.IsNotExist(readErr) {
			fmt.Println("Error reading namespaces configuration for .kodapp:", readErr)
			os.Exit(1)
		}
		if err := writeValuesFile(filepath.Join(appRoot, "kod-values.yaml"), valuesFile); err != nil {
			fmt.Println("Error writing kod-values.yaml into .kodapp:", err)
			os.Exit(1)
		}
		if ociCharts != nil {
			ociChartsBytes, marshalErr := yaml.Marshal(ociCharts)
			if marshalErr != nil {
				fmt.Println("Error marshalling kod-oci-charts.yaml:", marshalErr)
				os.Exit(1)
			}
			if err := os.WriteFile(filepath.Join(appRoot, types.KodOCiChartsFileName), ociChartsBytes, 0o644); err != nil {
				fmt.Println("Error writing kod-oci-charts.yaml into .kodapp:", err)
				os.Exit(1)
			}
			if _, validateErr := internal.ParseKodOCiCharts(filepath.Join(appRoot, types.KodOCiChartsFileName), &kodPackage); validateErr != nil {
				fmt.Println("Error validating generated kod-oci-charts.yaml:", validateErr)
				os.Exit(1)
			}
		}

		localOverlay := types.KodPackageLocal{
			Format:        types.KodPackageLocalFormat,
			FormatVersion: types.KodPackageLocalFormatVersion,
			Arch:          packageArch,
			Type:          kodPackage.Type,
			Name:          kodPackage.Name,
			Version:       kodPackage.Version,
			Sources:       append([]string(nil), kodPackage.Sources...),
			Containers:    make([]types.KodPackageLocalContainer, len(kodPackage.Containers)),
		}
		for idx, ctr := range kodPackage.Containers {
			targetDigest := ctr.Digest
			var localDigests *types.ContainerImageDigests
			key := populatedContainerKey(ctr)
			if target, ok := populateResult.TargetDigests[key]; ok {
				if strings.TrimSpace(target.TargetManifestDigest) != "" {
					targetDigest = strings.TrimSpace(target.TargetManifestDigest)
				}
				if ctr.Digests != nil {
					localDigests = cloneContainerDigestsLocal(&target)
				}
			} else if ctr.Digests != nil {
				localDigests = cloneContainerDigestsLocal(ctr.Digests)
			}
			populated := types.ContainerImage{
				Registry:         registryHost,
				Repository:       populatedRepositoryPath(ctr, populateProjectFolder),
				Tag:              ctr.Tag,
				Digest:           targetDigest,
				ImageFormat:      ctr.ImageFormat,
				Digests:          localDigests,
				RequestedTag:     ctr.RequestedTag,
				AliasTag:         ctr.AliasTag,
				AliasCandidates:  append([]string(nil), ctr.AliasCandidates...),
				LatestResolution: ctr.LatestResolution,
			}
			localOverlay.Containers[idx] = types.KodPackageLocalContainer{
				Registry:         ctr.Registry,
				Repository:       ctr.Repository,
				Tag:              ctr.Tag,
				Digest:           ctr.Digest,
				ImageFormat:      ctr.ImageFormat,
				RequestedTag:     ctr.RequestedTag,
				AliasTag:         ctr.AliasTag,
				AliasCandidates:  append([]string(nil), ctr.AliasCandidates...),
				LatestResolution: ctr.LatestResolution,
				Local:            populated,
			}
		}
		if err := internal.ValidateKodPackageLocalAgainstPackage(&localOverlay, &kodPackage); err != nil {
			fmt.Println("Error validating generated kod-package-local.yaml:", err)
			os.Exit(1)
		}
		localBytes, err := yaml.Marshal(localOverlay)
		if err != nil {
			fmt.Println("Error marshalling kod-package-local.yaml:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(appRoot, "kod-package-local.yaml"), localBytes, 0o644); err != nil {
			fmt.Println("Error writing kod-package-local.yaml:", err)
			os.Exit(1)
		}
		manifest := types.KodAppMetadata{
			Format:             types.KodAppFormat,
			FormatVersion:      types.KodAppFormatVersion,
			SignatureAlgorithm: signingKeys.Scheme,
			Arch:               packageArch,
			Created:            time.Now().UTC().Format(time.RFC3339),
			Creator:            types.KodAppCreator{Name: "kod", Version: version},
			Package: types.KodAppMetadataPackage{
				Filename:      filepath.Base(resolvedPackagePath),
				FormatVersion: sourceFormatVersion,
				SHA256:        sourceDigest,
			},
			Wrapper:  wrapperMetadata,
			Registry: types.KodAppRegistry{Host: registryHost, Project: projectPath},
			Values:   types.KodAppValues{File: "kod-values.yaml", NoDigests: populateNoDigests},
		}
		if err := internal.ValidateKodAppMetadataAgainstPackage(&manifest, &kodPackage); err != nil {
			fmt.Println("Error validating generated kod-app.yaml:", err)
			os.Exit(1)
		}
		manifestBytes, err := yaml.Marshal(manifest)
		if err != nil {
			fmt.Println("Error marshalling kod-app.yaml:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(appRoot, "kod-app.yaml"), manifestBytes, 0o644); err != nil {
			fmt.Println("Error writing kod-app.yaml:", err)
			os.Exit(1)
		}

		if err := internal.DereferenceSymlinks(appRoot); err != nil {
			fmt.Println("Error materialising .kodapp symlinks:", err)
			os.Exit(1)
		}
		sbomComponents := sbomComponentsForContainers(kodPackage.Containers)
		if kodPackage.Helmfile != nil {
			sbomComponents = append(sbomComponents, sbomComponentsForHelmfileCharts(kodPackage.Helmfile.Charts)...)
		} else {
			sbomComponents = append(sbomComponents, supplychain.SBOMComponent{Kind: "chart", Name: kodPackage.Name, Version: kodPackage.Version, PURL: "pkg:helm/" + kodPackage.Name + "@" + kodPackage.Version, Comment: "knownUnknown=supplier,licence"})
		}
		sbomPath, sbomBytes, sbomErr := writePackageSBOM(appRoot, kodPackage.Name, kodPackage.Version, kodPackage.Type, targetOS+"-"+packageArch, "populate", signingKeys.Scheme, sbomComponents, []string{"supplier", "licence"})
		if sbomErr != nil {
			fmt.Println("Error writing .kodapp SBOM:", sbomErr)
			os.Exit(1)
		}
		if _, sumErr := supplychain.WriteSumfile(appRoot); sumErr != nil {
			fmt.Println("Error writing .kodapp sumfile:", sumErr)
			os.Exit(1)
		}
		outputPath := strings.TrimSpace(populateOutputPath)
		if outputPath == "" {
			selectorSuffix := ""
			if kodPackage.Helmfile != nil && len(kodPackage.Helmfile.Selectors) > 0 {
				selectorSuffix = "-sel-" + helmfileSelectorHash(kodPackage.Helmfile.Selectors)
			}
			outputPath = filepath.Join(filepath.Dir(absInput), "kod-"+kodPackage.Name+"-"+kodPackage.Version+selectorSuffix+".kodapp")
		}
		outputPath = internal.ArchiveFilenameForPlatform(outputPath, targetOS, packageArch)
		if err := internal.ArchiveKodApp(appRoot, outputPath); err != nil {
			fmt.Println("Error creating .kodapp archive:", err)
			os.Exit(1)
		}
		if err := signPackageArtifacts(outputPath, sbomPath, sbomBytes, signingKeys); err != nil {
			fmt.Println("Error signing .kodapp:", err)
			os.Exit(1)
		}
		absOutputPath, _ := filepath.Abs(outputPath)
		fmt.Println("App archive written to", absOutputPath)
		fmt.Println("Package:", kodPackage.Name, kodPackage.Version, "(source format:", sourceFormatVersion+")")
		fmt.Println("Registry:", registryHost+"/"+projectPath)
		internal.Successln("Done.")
	},
}

func init() {
	rootCmd.AddCommand(populateCmd)
	populateCmd.Flags().StringVarP(&populatePackagePath, "package", "p", "", ".kodpkg or .kodoci file to populate")
	populateCmd.Flags().StringVarP(&populateRegistryUrl, "registry", "r", "", "Target container registry URL/host for populated images")
	populateCmd.Flags().StringVarP(&populateProjectFolder, "project", "j", "kod/containers", "Project path within the target registry")
	populateCmd.Flags().StringVarP(&populateOutputPath, "output", "o", "", "Output .kodapp path; -<os>-<arch> is appended before .kodapp (default: beside input as kod-<name>-<version>-<os>-<arch>.kodapp)")
	populateCmd.Flags().BoolVar(&populateOutputCommandsOnly, "output-commands-only", false, "Print only the mutating shell commands Kod would execute; do not execute them or write .kodapp")
	populateCmd.Flags().BoolVar(&populateNoDigests, "no-digests", false, "Generate kod-values.yaml without container digest overrides")
	populateCmd.Flags().BoolVar(&populateAllowLatestTag, "allow-latest-tag", false, "Allow container images using the 'latest' tag (or an absent tag resolving to latest) instead of rejecting them by default")
	populateCmd.Flags().BoolVar(&populateNoDockerFallback, "no-docker-fallback", false, "Fail instead of falling back to legacy bundled charts when OCI Helm chart storage is unavailable")
	populateCmd.Flags().StringVar(&populateHelmProject, "helm-project", internal.DefaultHelmChartProject, "Registry project/folder for stored OCI Helm chart artefacts")
	populateCmd.Flags().BoolVar(&populateHelm4, "helm4", false, "Use a separate Helm v4 executable (KOD_HELM4_BIN or helm4 on PATH) instead of the default Helm 3")
	populateCmd.Flags().StringVar(&populateSignatureAlgorithm, "signature-algorithm", supplychain.DefaultSignatureAlgorithm, "Package signature algorithm: p521+ml-dsa87 (default), p521, p384 or p384+ml-dsa87")
}
