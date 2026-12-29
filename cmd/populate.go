/*
Copyright © 2026 Kod project Contributors
*/
package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kod/internal"
	"kod/types"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var populatePackagePath string
var populateRegistryUrl string
var populateProjectFolder string
var populateOutputPath string
var populateNoDigests bool

var populateCmd = &cobra.Command{
	Use:   "populate",
	Short: "Copies a package's images into a registry and writes a portable .kodapp",
	Long: `Copies container images from a .kodpkg or .kodoci into the target container
registry and writes a .kodapp deployment record containing the chart, hints,
package-time values and a Helm values file with the populated image references.
The input .kodpkg/.kodoci is not modified or repackaged.

The populate role needs skopeo and registry write credentials only; it does not
require Helm, kubectl or cluster access. The resulting .kodapp can be passed to
a deploy-only role using 'kod deploy -p <file.kodapp>' without registry write
credentials.

Examples:
  kod populate -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080
  kod populate -p /tmp/kod-cert-manager-v1.22.0.kodoci -r https://myregistry:8080 -j public_copy -o ./cert-manager.kodapp
  kod populate -p /tmp/kod-cloudnative-pg-0.28.0.kodpkg -r https://myregistry:8080 --no-digests
`,
	Run: func(cmd *cobra.Command, args []string) {
		if strings.TrimSpace(populatePackagePath) == "" {
			fmt.Println("Error: -p/--package is required (path to a .kodpkg or .kodoci file)")
			os.Exit(1)
		}
		if strings.HasSuffix(strings.ToLower(populatePackagePath), ".kodapp") {
			fmt.Println("Error: kod populate expects a .kodpkg or .kodoci input; a .kodapp is already populated")
			os.Exit(1)
		}
		if strings.TrimSpace(populateRegistryUrl) == "" {
			fmt.Println("Error: -r/--registry is required for kod populate")
			os.Exit(1)
		}
		if !internal.CommandExists("skopeo") {
			fmt.Println("skopeo not installed. Cannot proceed. Exiting.")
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
			fmt.Println("Error:", err)
			os.Exit(1)
		}
		containerFileMap, fallbackTagPaths, err := populateContainersIntoRegistry(tmpFolder, kodPackage, &hints, populateRegistryUrl, populateProjectFolder, true)
		if err != nil {
			fmt.Println("Error populating containers:", err)
			os.Exit(1)
		}
		valuesFile := generateDeploymentValues(hints, containerFileMap, fallbackTagPaths, nil, populateNoDigests)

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
		if err := writeValuesFile(filepath.Join(appRoot, "kod-values.yaml"), valuesFile); err != nil {
			fmt.Println("Error writing kod-values.yaml into .kodapp:", err)
			os.Exit(1)
		}

		registryHost := normaliseRegistryHost(populateRegistryUrl)
		projectPath := normaliseProjectPath(populateProjectFolder)
		mappings := make([]types.KodAppContainerMapping, 0, len(kodPackage.Containers))
		for _, ctr := range kodPackage.Containers {
			populated := types.ContainerImage{
				Registry:   registryHost,
				Repository: populatedRepositoryPath(ctr, populateProjectFolder),
				Tag:        ctr.Tag,
				Digest:     ctr.Digest,
			}
			mappings = append(mappings, types.KodAppContainerMapping{Original: ctr, Populated: populated})
		}
		manifest := types.KodAppManifest{
			Format:        types.KodAppFormat,
			FormatVersion: types.KodAppFormatVersion,
			Created:       time.Now().UTC().Format(time.RFC3339),
			Creator:       types.KodAppCreator{Name: "kod", Version: version},
			Package: types.KodAppPackage{
				Name:          kodPackage.Name,
				Version:       kodPackage.Version,
				Type:          kodPackage.Type,
				Sources:       kodPackage.Sources,
				FormatVersion: sourceFormatVersion,
				SHA256:        sourceDigest,
				Filename:      filepath.Base(resolvedPackagePath),
			},
			Registry:   types.KodAppRegistry{Host: registryHost, Project: projectPath},
			Values:     types.KodAppValues{File: "kod-values.yaml", NoDigests: populateNoDigests},
			Containers: mappings,
		}
		if err := internal.ValidateKodAppManifest(&manifest); err != nil {
			fmt.Println("Error validating generated .kodapp manifest:", err)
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

		outputPath := strings.TrimSpace(populateOutputPath)
		if outputPath == "" {
			outputPath = filepath.Join(filepath.Dir(absInput), "kod-"+kodPackage.Name+"-"+kodPackage.Version+".kodapp")
		} else if !strings.HasSuffix(strings.ToLower(outputPath), ".kodapp") {
			fmt.Println("Error: -o/--output path must end with .kodapp")
			os.Exit(1)
		}
		if err := internal.ArchiveKodApp(appRoot, outputPath); err != nil {
			fmt.Println("Error creating .kodapp archive:", err)
			os.Exit(1)
		}
		absOutputPath, _ := filepath.Abs(outputPath)
		fmt.Println("App archive written to", absOutputPath)
		fmt.Println("Package:", kodPackage.Name, kodPackage.Version, "(source format:", sourceFormatVersion+")")
		fmt.Println("Registry:", registryHost+"/"+projectPath)
		fmt.Println("Done.")
	},
}

func init() {
	rootCmd.AddCommand(populateCmd)
	populateCmd.Flags().StringVarP(&populatePackagePath, "package", "p", "", ".kodpkg or .kodoci file to populate")
	populateCmd.Flags().StringVarP(&populateRegistryUrl, "registry", "r", "", "Target container registry URL/host for populated images")
	populateCmd.Flags().StringVarP(&populateProjectFolder, "project", "j", "kod/containers", "Project path within the target registry")
	populateCmd.Flags().StringVarP(&populateOutputPath, "output", "o", "", "Output .kodapp path (default: beside input as kod-<name>-<version>.kodapp)")
	populateCmd.Flags().BoolVar(&populateNoDigests, "no-digests", false, "Generate kod-values.yaml without container digest overrides")
}
