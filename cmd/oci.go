/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"encoding/json"
	"fmt"
	"kod/internal"
	"kod/internal/supplychain"
	"os"

	"github.com/spf13/cobra"
)

var ociPackPackagePath string
var ociPackOutputPath string
var ociPackArch string
var ociUnpackPackagePath string
var ociUnpackOutputDir string
var ociPushPackagePath string
var ociPushRegistryConfig string
var ociPushInsecure bool
var ociPushPlainHTTP bool
var ociPullOutputPath string
var ociPullRegistryConfig string
var ociPullInsecure bool
var ociPullPlainHTTP bool
var ociInspectPackagePath string
var ociInspectJSON bool

var ociCmd = &cobra.Command{
	Use:   "oci",
	Short: "Work with optional OCI wrapper files around .kodpkg packages",
	Long: `Creates, unpacks, pushes and pulls portable .kodoci files: uncompressed tar
archives of an OCI image layout wrapping the exact .kodpkg bytes. Pack and unpack
are local and offline; push and pull use the external ORAS CLI (minimum v1.5.0)
and authenticate through ORAS login or a Docker-style registry config.

The pack-kodinfo, inspect-kodinfo, push-kodinfo and pull-kodinfo subcommands
provide the same local/registry lifecycle for .kodinfo bundle OCI artefacts
(artifact type application/vnd.bilberrysoftware.kod.kodinfo.v1).

Typical workflow:
  kod package -c ./charts/demo --oci
  kod oci inspect -p /tmp/kod-demo-1.0.0.kodoci                   # validate offline
  kod oci unpack -p /tmp/kod-demo-1.0.0.kodoci -o ./inspected   # inspect/scan locally
  kod oci push -p /tmp/kod-demo-1.0.0.kodoci registry.example.com/kod/demo:1.0.0
  kod oci pull registry.example.com/kod/demo:1.0.0 -o ./pulled.kodoci
`,
}

var ociPackCmd = &cobra.Command{
	Use:   "pack",
	Short: "Wraps an existing .kodpkg in a portable .kodoci file",
	Args:  cobra.NoArgs,
	Long: `Creates a local .kodoci OCI wrapper for an existing .kodpkg without changing the
.kodpkg or contacting a registry. Requires the external ORAS CLI v1.5.0 or later.

Examples:
  kod oci pack -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg               # Writes /tmp/kod-demo-1.0.0-linux-amd64.kodoci
  kod oci pack -p /tmp/imported.kodpkg --arch amd64                       # Explicit architecture for an imported archive
  kod oci pack -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg -o ./inspect/demo.kodoci   # Explicit base path; platform suffix is applied
`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := validateOCIPackInputs(ociPackInputs{
			PackagePath: ociPackPackagePath,
			OutputPath:  ociPackOutputPath,
			Arch:        ociPackArch,
			ArchSet:     cmd.Flags().Changed("arch"),
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := verifyPackageForCommand(ociPackPackagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}
		recordedAlgorithm, algoErr := supplychain.RecordedSignatureAlgorithm(ociPackPackagePath)
		if algoErr != nil {
			fmt.Println("Error reading recorded signature algorithm:", algoErr)
			os.Exit(1)
		}
		signingKeys, signingErr := supplychain.PrepareSigning(recordedAlgorithm)
		if signingErr != nil {
			internal.Errorln("Error:", signingErr)
			os.Exit(1)
		}
		sbomPath, sbomBytes, sbomErr := supplychain.ReadPackageSBOM(ociPackPackagePath)
		if sbomErr != nil {
			fmt.Println("Error reading package SBOM:", sbomErr)
			os.Exit(1)
		}
		options := internal.OCIPackOptions{CreatorVersion: version, PlatformFilename: true}
		if ociPackArch != "" {
			options.Architecture = ociPackArch
			options.ArchitectureSource = "flag"
		}
		result, err := internal.PackOCIFromKodpkg(ociPackPackagePath, ociPackOutputPath, options)
		if err != nil {
			fmt.Println("Error creating OCI wrapper:", err)
			os.Exit(1)
		}
		if err := signPackageArtifacts(result.OutputPath, sbomPath, sbomBytes, signingKeys); err != nil {
			_ = os.Remove(result.OutputPath)
			_ = os.Remove(result.OutputPath + ".sha256")
			_ = os.Remove(result.OutputPath + ".sig.json")
			_ = os.Remove(result.OutputPath + ".sbom.sig.json")
			fmt.Println("Error signing OCI wrapper:", err)
			os.Exit(1)
		}
		fmt.Println("OCI wrapper written to", result.OutputPath)
		fmt.Println("Package:", result.PackageName, result.PackageVersion, "("+result.Architecture+", source: "+result.ArchitectureSource+")")
		fmt.Println("Kodpkg layer digest:", result.KodpkgDigest, "size:", result.KodpkgSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		internal.Successln("Done.")
	},
}

var ociUnpackCmd = &cobra.Command{
	Use:   "unpack",
	Short: "Unpacks a .kodoci file and restores its exact .kodpkg",
	Args:  cobra.NoArgs,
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
		if err := validateOCIUnpackInputs(ociUnpackInputs{PackagePath: ociUnpackPackagePath, OutputDir: ociUnpackOutputDir}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := verifyPackageForCommand(ociUnpackPackagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}
		restoredPath, err := internal.UnpackOCIKodoci(ociUnpackPackagePath, ociUnpackOutputDir)
		if err != nil {
			fmt.Println("Error unpacking OCI wrapper:", err)
			os.Exit(1)
		}
		fmt.Println("Restored kodpkg to", restoredPath)
		internal.Warnln("WARNING: the extracted inner .kodpkg has no standalone signature sidecars and is not standalone verifiable or deployable under the fail-closed policy; use the .kodoci or re-sign the inner package from a trusted source.")
		internal.Successln("Done.")
	},
}

var ociPushCmd = &cobra.Command{
	Use:   "push <registry/repo:tag>",
	Short: "Pushes a validated .kodoci wrapper to an OCI registry",
	Long: `Validates an existing .kodoci locally, then pushes its exact OCI manifest and
blobs to a registry using ORAS. The .kodoci is never repacked and no output file is
modified. Credentials must be supplied through ORAS login or a registry config,
never embedded in the reference.

Examples:
  kod oci push -p /tmp/kod-demo-1.0.0.kodoci registry.example.com/kod/demo:1.0.0
  kod oci push -p /tmp/kod-demo-1.0.0.kodoci --plain-http 127.0.0.1:5000/kod/demo:1.0.0
  kod oci push -p /tmp/kod-demo-1.0.0.kodoci --registry-config ~/.docker/config.json registry.example.com/kod/demo:1.0.0
`,
	Run: func(cmd *cobra.Command, args []string) {
		destinationRef := ""
		if len(args) == 1 {
			destinationRef = args[0]
		}
		if err := validateOCIPushInputs(ociPushInputs{
			PackagePath:    ociPushPackagePath,
			DestinationRef: destinationRef,
			ArgCount:       len(args),
			RegistryConfig: ociPushRegistryConfig,
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := verifyPackageForCommand(ociPushPackagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}
		result, err := internal.PushOCIKodoci(ociPushPackagePath, args[0], internal.OCIRegistryOptions{
			RegistryConfig: ociPushRegistryConfig,
			Insecure:       ociPushInsecure,
			PlainHTTP:      ociPushPlainHTTP,
		})
		if err != nil {
			fmt.Println("Error pushing OCI wrapper:", err)
			os.Exit(1)
		}
		fmt.Println("Pushed OCI wrapper to", result.DestinationRef)
		fmt.Println("Package:", result.PackageName, result.PackageVersion, "("+result.Architecture+")")
		fmt.Println("Kodpkg layer digest:", result.KodpkgDigest, "size:", result.KodpkgSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		internal.Successln("Done.")
	},
}

var ociPullCmd = &cobra.Command{
	Use:   "pull <registry/repo[:tag|@sha256:digest]>",
	Short: "Pulls an OCI wrapper from a registry into a local .kodoci file",
	Long: `Pulls the exact OCI manifest and blobs for a Kod wrapper from a registry using
ORAS, verifies the OCI layout and digests, and writes a local .kodoci file. No
unpack or deploy occurs automatically. The default output filename is
kod-<name>-<version>-<os>-<arch>.kodoci in the current directory; use -o to override the
base name (the -<os>-<arch> suffix is applied before .kodoci).

Examples:
  kod oci pull registry.example.com/kod/demo:1.0.0
  kod oci pull --plain-http 127.0.0.1:5000/kod/demo:1.0.0 -o ./pulled.kodoci
  kod oci pull --registry-config ~/.docker/config.json registry.example.com/kod/demo@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`,
	Run: func(cmd *cobra.Command, args []string) {
		sourceRef := ""
		if len(args) == 1 {
			sourceRef = args[0]
		}
		if err := validateOCIPullInputs(ociPullInputs{
			SourceRef:      sourceRef,
			ArgCount:       len(args),
			OutputPath:     ociPullOutputPath,
			RegistryConfig: ociPullRegistryConfig,
		}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		result, err := internal.PullOCIKodoci(args[0], ociPullOutputPath, internal.OCIRegistryOptions{
			RegistryConfig:   ociPullRegistryConfig,
			Insecure:         ociPullInsecure,
			PlainHTTP:        ociPullPlainHTTP,
			PlatformFilename: true,
		})
		if err != nil {
			fmt.Println("Error pulling OCI wrapper:", err)
			os.Exit(1)
		}
		fmt.Println("Pulled OCI wrapper to", result.OutputPath)
		fmt.Println("Package:", result.PackageName, result.PackageVersion, "("+result.Architecture+")")
		fmt.Println("Kodpkg layer digest:", result.KodpkgDigest, "size:", result.KodpkgSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		internal.Successln("Done.")
	},
}

var ociInspectCmd = &cobra.Command{
	Use:   "inspect",
	Short: "Validates a .kodoci file locally and reports its wrapper metadata",
	Args:  cobra.NoArgs,
	Long: `Reads and fully validates a local .kodoci file without network access: OCI layout,
manifest, annotations, digests and sizes. Reports package name/version/type,
architecture and source, wrapper and kodpkg format versions, layer digest/size/title,
manifest digest and layout tag. Use --json for machine-readable output; invalid or
tampered wrappers fail with exit code 1.

Examples:
  kod oci inspect -p /tmp/kod-demo-1.0.0.kodoci
  kod oci inspect -p /tmp/kod-demo-1.0.0.kodoci --json
`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := validateOCIInspectInputs(ociInspectInputs{PackagePath: ociInspectPackagePath}); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := verifyPackageForCommand(ociInspectPackagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}
		result, err := internal.InspectOCIKodoci(ociInspectPackagePath)
		if err != nil {
			fmt.Println("Error inspecting OCI wrapper:", err)
			os.Exit(1)
		}
		if ociInspectJSON {
			output, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				fmt.Println("Error encoding inspect result:", err)
				os.Exit(1)
			}
			fmt.Println(string(output))
			return
		}
		fmt.Println("Valid OCI wrapper:", ociInspectPackagePath)
		fmt.Println("Package:", result.Package.Name, result.Package.Version, "("+result.Package.Type+")")
		fmt.Println("Architecture:", result.Package.Architecture, "(source: "+result.Package.ArchitectureSource+")")
		if result.SignatureAlgorithm != "" {
			fmt.Println("Signature algorithm:", result.SignatureAlgorithm)
		}
		fmt.Println("Wrapper version:", result.Format.WrapperVersion)
		fmt.Println("Kodpkg format:", result.Format.Kodpkg, result.Format.KodpkgFormatVersion)
		fmt.Println("Layout tag:", result.LayoutTag)
		fmt.Println("Created:", result.Created)
		fmt.Println("Layer:", result.Layer.MediaType)
		fmt.Println("Layer digest:", result.Layer.Digest, "size:", result.Layer.Size)
		fmt.Println("Layer title:", result.Layer.Title)
		fmt.Println("Manifest:", result.Manifest.MediaType)
		fmt.Println("Manifest artifactType:", result.Manifest.ArtifactType)
		fmt.Println("Manifest digest:", result.Manifest.Digest, "size:", result.Manifest.Size)
	},
}

func addOCIRegistryFlags(cmd *cobra.Command, registryConfig *string, insecure *bool, plainHTTP *bool) {
	cmd.Flags().StringVar(registryConfig, "registry-config", "", "Path to an ORAS/Docker-style registry authentication config file")
	cmd.Flags().BoolVar(insecure, "insecure", false, "Allow insecure TLS connections to the registry (skip certificate checks)")
	cmd.Flags().BoolVar(plainHTTP, "plain-http", false, "Use plain HTTP for an insecure local registry")
}

func init() {
	rootCmd.AddCommand(ociCmd)
	ociCmd.AddCommand(ociPackCmd)
	ociCmd.AddCommand(ociUnpackCmd)
	ociCmd.AddCommand(ociPushCmd)
	ociCmd.AddCommand(ociPullCmd)
	ociCmd.AddCommand(ociInspectCmd)

	ociPackCmd.Flags().StringVarP(&ociPackPackagePath, "package", "p", "", ".kodpkg file to wrap")
	ociPackCmd.Flags().StringVarP(&ociPackOutputPath, "output", "o", "", "Output .kodoci path (default: beside input with .kodoci extension)")
	ociPackCmd.Flags().StringVar(&ociPackArch, "arch", "", "Target architecture for the package (required if it cannot be inferred)")

	ociUnpackCmd.Flags().StringVarP(&ociUnpackPackagePath, "package", "p", "", ".kodoci file to unpack")
	ociUnpackCmd.Flags().StringVarP(&ociUnpackOutputDir, "output", "o", ".", "Directory in which to restore the .kodpkg")

	ociPushCmd.Flags().StringVarP(&ociPushPackagePath, "package", "p", "", ".kodoci file to push")
	addOCIRegistryFlags(ociPushCmd, &ociPushRegistryConfig, &ociPushInsecure, &ociPushPlainHTTP)

	ociPullCmd.Flags().StringVarP(&ociPullOutputPath, "output", "o", "", "Output .kodoci path; -<os>-<arch> is appended before .kodoci (default: kod-<name>-<version>-<os>-<arch>.kodoci in current directory)")
	addOCIRegistryFlags(ociPullCmd, &ociPullRegistryConfig, &ociPullInsecure, &ociPullPlainHTTP)

	ociInspectCmd.Flags().StringVarP(&ociInspectPackagePath, "package", "p", "", ".kodoci file to inspect")
	ociInspectCmd.Flags().BoolVar(&ociInspectJSON, "json", false, "Output the validation result as JSON")
}
