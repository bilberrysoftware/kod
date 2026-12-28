/*
Copyright © 2026 Kod project Contributors
*/
package cmd

import (
	"fmt"
	"kod/internal"
	"os"

	"github.com/spf13/cobra"
)

var ociPackPackagePath string
var ociPackOutputPath string
var ociPackArch string
var ociUnpackPackagePath string
var ociUnpackOutputDir string

var ociCmd = &cobra.Command{
	Use:   "oci",
	Short: "Work with optional OCI wrapper files around .kodpkg packages",
	Long: `Creates and unpacks portable .kodoci files: uncompressed tar archives of an OCI
image layout wrapping the exact .kodpkg bytes. Local pack and unpack operations
do not contact a registry; push and pull are separate commands.`,
}

var ociPackCmd = &cobra.Command{
	Use:   "pack",
	Short: "Wraps an existing .kodpkg in a portable .kodoci file",
	Long: `Creates a local .kodoci OCI wrapper for an existing .kodpkg without changing the
.kodpkg or contacting a registry. Requires the external ORAS CLI v1.5.0 or later.

Examples:
  kod oci pack -p /tmp/kod-demo-1.0.0.kodpkg                            # Writes /tmp/kod-demo-1.0.0.kodoci
  kod oci pack -p /tmp/legacy.kodpkg --arch amd64                       # Explicit architecture for an imported archive
  kod oci pack -p /tmp/kod-demo-1.0.0.kodpkg -o ./inspect/demo.kodoci   # Explicit output path
`,
	Run: func(cmd *cobra.Command, args []string) {
		if ociPackPackagePath == "" {
			fmt.Println("Error: -p/--package is required (path to an existing .kodpkg)")
			os.Exit(1)
		}
		options := internal.OCIPackOptions{CreatorVersion: version}
		if ociPackArch != "" {
			options.Architecture = ociPackArch
			options.ArchitectureSource = "flag"
		}
		result, err := internal.PackOCIFromKodpkg(ociPackPackagePath, ociPackOutputPath, options)
		if err != nil {
			fmt.Println("Error creating OCI wrapper:", err)
			os.Exit(1)
		}
		fmt.Println("OCI wrapper written to", result.OutputPath)
		fmt.Println("Package:", result.PackageName, result.PackageVersion, "("+result.Architecture+", source: "+result.ArchitectureSource+")")
		fmt.Println("Kodpkg layer digest:", result.KodpkgDigest, "size:", result.KodpkgSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		fmt.Println("Done.")
	},
}

var ociUnpackCmd = &cobra.Command{
	Use:   "unpack",
	Short: "Unpacks a .kodoci file and restores its exact .kodpkg",
	Long: `Unpacks a portable .kodoci file locally, validating its OCI layout, manifest,
annotations, digests and sizes, then restores the exact .kodpkg into the output
directory. No registry access occurs. The restored .kodpkg can be inspected with
ordinary tar commands and passed to kod unpack or kod deploy.

Examples:
  kod oci unpack -p /tmp/kod-demo-1.0.0.kodoci                     # Restores kod-demo-1.0.0.kodpkg in current directory
  kod oci unpack -p /tmp/kod-demo-1.0.0.kodoci -o ./inspected      # Restores into ./inspected
  tar -tJf ./inspected/kod-demo-1.0.0.kodpkg
`,
	Run: func(cmd *cobra.Command, args []string) {
		if ociUnpackPackagePath == "" {
			fmt.Println("Error: -p/--package is required (path to a .kodoci file)")
			os.Exit(1)
		}
		restoredPath, err := internal.UnpackOCIKodoci(ociUnpackPackagePath, ociUnpackOutputDir)
		if err != nil {
			fmt.Println("Error unpacking OCI wrapper:", err)
			os.Exit(1)
		}
		fmt.Println("Restored kodpkg to", restoredPath)
		fmt.Println("Done.")
	},
}

func init() {
	rootCmd.AddCommand(ociCmd)
	ociCmd.AddCommand(ociPackCmd)
	ociCmd.AddCommand(ociUnpackCmd)

	ociPackCmd.Flags().StringVarP(&ociPackPackagePath, "package", "p", "", ".kodpkg file to wrap")
	ociPackCmd.Flags().StringVarP(&ociPackOutputPath, "output", "o", "", "Output .kodoci path (default: beside input with .kodoci extension)")
	ociPackCmd.Flags().StringVar(&ociPackArch, "arch", "", "Target architecture for the package (required if it cannot be inferred)")

	ociUnpackCmd.Flags().StringVarP(&ociUnpackPackagePath, "package", "p", "", ".kodoci file to unpack")
	ociUnpackCmd.Flags().StringVarP(&ociUnpackOutputDir, "output", "o", ".", "Directory in which to restore the .kodpkg")
}
