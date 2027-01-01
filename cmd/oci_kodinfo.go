/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"kod/internal"

	"github.com/spf13/cobra"
)

var ociKodinfoPackFile string
var ociKodinfoPackOutput string
var ociKodinfoInspectPackage string
var ociKodinfoInspectJSON bool
var ociKodinfoPushPackage string
var ociKodinfoPushRegistryConfig string
var ociKodinfoPushInsecure bool
var ociKodinfoPushPlainHTTP bool
var ociKodinfoPullOutput string
var ociKodinfoPullRegistryConfig string
var ociKodinfoPullInsecure bool
var ociKodinfoPullPlainHTTP bool

type ociKodinfoInspectOutput struct {
	Valid          bool     `json:"valid"`
	Root           string   `json:"root"`
	FormatVersion  string   `json:"formatVersion"`
	LayerTitle     string   `json:"layerTitle"`
	LayerDigest    string   `json:"layerDigest"`
	LayerSize      int64    `json:"layerSize"`
	ManifestDigest string   `json:"manifestDigest"`
	ManifestSize   int64    `json:"manifestSize"`
	LayoutTag      string   `json:"layoutTag"`
	Files          []string `json:"files"`
}

var ociPackKodinfoCmd = &cobra.Command{
	Use:   "pack-kodinfo",
	Short: "Packs a .kodinfo bundle as a portable .kodinfo.oci OCI artefact archive",
	Args:  cobra.NoArgs,
	Long: `Creates a local .kodinfo OCI artefact without contacting a registry. The bundle
contains the root .kodinfo and its referenced local relative files (values, hints,
Helmfile, local child chart kodinfos and local chart archives/folders); explicit
HTTPS/GitHub references remain external. Requires the external ORAS CLI v1.5.0+.
The output is an uncompressed tar archive of the OCI image layout.

Examples:
  kod oci pack-kodinfo -f ./chartfiles/kyverno/kyverno.kodinfo -o ./kyverno.kodinfo.oci
`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := validateExistingFile(ociKodinfoPackFile, "-f/--file", ".kodinfo"); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if strings.TrimSpace(ociKodinfoPackOutput) != "" {
			if err := validateOutputPath(ociKodinfoPackOutput, "-o/--output", ".kodinfo.oci", false); err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
		}
		result, err := internal.PackKodinfoOCI(ociKodinfoPackFile, ociKodinfoPackOutput, version)
		if err != nil {
			fmt.Println("Error packing kodinfo OCI artefact:", err)
			os.Exit(1)
		}
		fmt.Println("Kodinfo OCI artefact written to", result.OutputPath)
		fmt.Println("Kodinfo root:", result.Root)
		fmt.Println("Layout tag:", result.LayoutTag)
		fmt.Println("Bundle layer digest:", result.LayerDigest, "size:", result.LayerSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		fmt.Println("Archive sha256:", result.ArchiveSHA256)
		internal.Successln("Done.")
	},
}

var ociInspectKodinfoCmd = &cobra.Command{
	Use:   "inspect-kodinfo",
	Short: "Validates a .kodinfo.oci archive locally and reports its metadata",
	Args:  cobra.NoArgs,
	Long: `Reads and fully validates a local .kodinfo.oci OCI artefact archive without
network access: OCI layout, manifest, artifact type, annotations, layer digest/size,
bundle safe extraction and root .kodinfo presence. Use --json for machine-readable
output; invalid or tampered archives fail with exit code 1.

Examples:
  kod oci inspect-kodinfo -p ./kyverno.kodinfo.oci
  kod oci inspect-kodinfo -p ./kyverno.kodinfo.oci --json
`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := validateExistingFile(ociKodinfoInspectPackage, "-p/--package", ".kodinfo.oci"); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		info, err := internal.InspectKodinfoOCI(ociKodinfoInspectPackage)
		if err != nil {
			fmt.Println("Error inspecting kodinfo OCI artefact:", err)
			os.Exit(1)
		}
		if ociKodinfoInspectJSON {
			output, err := json.MarshalIndent(ociKodinfoInspectOutput{
				Valid:          true,
				Root:           info.Root,
				FormatVersion:  info.FormatVersion,
				LayerTitle:     info.LayerTitle,
				LayerDigest:    info.LayerDigest,
				LayerSize:      info.LayerSize,
				ManifestDigest: info.ManifestDigest,
				ManifestSize:   info.ManifestSize,
				LayoutTag:      info.LayoutTag,
				Files:          info.Files,
			}, "", "  ")
			if err != nil {
				fmt.Println("Error encoding inspect result:", err)
				os.Exit(1)
			}
			fmt.Println(string(output))
			return
		}
		fmt.Println("Valid kodinfo OCI artefact:", ociKodinfoInspectPackage)
		fmt.Println("Kodinfo root:", info.Root)
		fmt.Println("Kodinfo formatVersion:", info.FormatVersion)
		fmt.Println("Layout tag:", info.LayoutTag)
		fmt.Println("Layer:", info.LayerTitle)
		fmt.Println("Layer digest:", info.LayerDigest, "size:", info.LayerSize)
		fmt.Println("Manifest digest:", info.ManifestDigest, "size:", info.ManifestSize)
		fmt.Println("Bundle files:", len(info.Files))
	},
}

var ociPushKodinfoCmd = &cobra.Command{
	Use:   "push-kodinfo <registry/repo:tag>",
	Short: "Pushes a .kodinfo OCI artefact to a registry",
	Long: `Packs a local .kodinfo bundle (or validates an existing .kodinfo.oci archive) and
pushes its OCI manifest and blobs to a registry using ORAS, verifying the pushed
manifest digest against the local manifest digest. Credentials must come from ORAS
login or a registry config, never from the reference.

Examples:
  kod oci push-kodinfo -p ./chartfiles/kyverno/kyverno.kodinfo registry.example.com/kod/kodinfo/kyverno:3.10.0
  kod oci push-kodinfo -p ./kyverno.kodinfo.oci --registry-config ~/.docker/config.json registry.example.com/kod/kodinfo/kyverno:3.10.0
`,
	Run: func(cmd *cobra.Command, args []string) {
		destinationRef := ""
		if len(args) == 1 {
			destinationRef = args[0]
		}
		if err := validateOCIKodinfoPushInputs(ociKodinfoPushPackage, destinationRef, len(args), ociKodinfoPushRegistryConfig); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		opts := internal.OCIRegistryOptions{
			RegistryConfig: ociKodinfoPushRegistryConfig,
			Insecure:       ociKodinfoPushInsecure,
			PlainHTTP:      ociKodinfoPushPlainHTTP,
		}
		var result internal.OCIPushKodinfoResult
		var err error
		if strings.HasSuffix(strings.ToLower(ociKodinfoPushPackage), ".kodinfo.oci") {
			result, err = internal.PushKodinfoOCIArchive(ociKodinfoPushPackage, destinationRef, opts)
		} else {
			result, err = internal.PushKodinfoOCI(ociKodinfoPushPackage, destinationRef, opts, version)
		}
		if err != nil {
			fmt.Println("Error pushing kodinfo OCI artefact:", err)
			os.Exit(1)
		}
		fmt.Println("Pushed kodinfo OCI artefact to", result.DestinationRef)
		fmt.Println("Kodinfo root:", result.Root)
		fmt.Println("Bundle layer digest:", result.LayerDigest, "size:", result.LayerSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		internal.Successln("Done.")
	},
}

var ociPullKodinfoCmd = &cobra.Command{
	Use:   "pull-kodinfo <registry/repo[:tag|@sha256:digest]>",
	Short: "Pulls a .kodinfo OCI artefact from a registry into a local .kodinfo.oci file",
	Args:  cobra.ExactArgs(1),
	Long: `Pulls a .kodinfo OCI artefact from a registry with ORAS, validates its layout,
manifest, annotations, digests, sizes and bundle root, and writes a local
.kodinfo.oci archive. No .kodinfo is executed; package -c can also consume the OCI
reference directly.

Examples:
  kod oci pull-kodinfo registry.example.com/kod/kodinfo/kyverno:3.10.0 -o ./kyverno.kodinfo.oci
  kod oci pull-kodinfo --registry-config ~/.docker/config.json registry.example.com/kod/kodinfo/kyverno@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := validateOCIKodinfoPullInputs(args[0], ociKodinfoPullOutput, ociKodinfoPullRegistryConfig); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		result, err := internal.PullKodinfoOCI(args[0], ociKodinfoPullOutput, internal.OCIRegistryOptions{
			RegistryConfig: ociKodinfoPullRegistryConfig,
			Insecure:       ociKodinfoPullInsecure,
			PlainHTTP:      ociKodinfoPullPlainHTTP,
		})
		if err != nil {
			fmt.Println("Error pulling kodinfo OCI artefact:", err)
			os.Exit(1)
		}
		fmt.Println("Pulled kodinfo OCI artefact to", result.OutputPath)
		fmt.Println("Kodinfo root:", result.Root)
		fmt.Println("Bundle layer digest:", result.LayerDigest, "size:", result.LayerSize)
		fmt.Println("OCI manifest digest:", result.ManifestDigest)
		internal.Successln("Done.")
	},
}

func validateOCIKodinfoPushInputs(packagePath, destinationRef string, argCount int, registryConfig string) error {
	if strings.TrimSpace(packagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodinfo or .kodinfo.oci file)")
	}
	if err := validateExistingFile(packagePath, "-p/--package", ".kodinfo", ".kodinfo.oci"); err != nil {
		return err
	}
	if argCount != 1 {
		return errors.New("provide exactly one destination reference: registry/repo:tag")
	}
	if err := internal.ValidateOCIPushReference(destinationRef); err != nil {
		return fmt.Errorf("invalid destination reference: %w", err)
	}
	return internal.ValidateRegistryConfigPath(registryConfig)
}

func validateOCIKodinfoPullInputs(sourceRef, outputPath, registryConfig string) error {
	if err := internal.ValidateOCIPullReference(sourceRef); err != nil {
		return fmt.Errorf("invalid source reference: %w", err)
	}
	if err := internal.ValidateRegistryConfigPath(registryConfig); err != nil {
		return err
	}
	if strings.TrimSpace(outputPath) != "" {
		if err := validateOutputPath(outputPath, "-o/--output", ".kodinfo.oci", true); err != nil {
			return err
		}
	}
	return nil
}

func init() {
	ociCmd.AddCommand(ociPackKodinfoCmd)
	ociCmd.AddCommand(ociInspectKodinfoCmd)
	ociCmd.AddCommand(ociPushKodinfoCmd)
	ociCmd.AddCommand(ociPullKodinfoCmd)

	ociPackKodinfoCmd.Flags().StringVarP(&ociKodinfoPackFile, "file", "f", "", ".kodinfo file to pack")
	ociPackKodinfoCmd.Flags().StringVarP(&ociKodinfoPackOutput, "output", "o", "", "Output .kodinfo.oci path (default: kod-kodinfo-<root>.kodinfo.oci)")

	ociInspectKodinfoCmd.Flags().StringVarP(&ociKodinfoInspectPackage, "package", "p", "", ".kodinfo.oci archive to inspect")
	ociInspectKodinfoCmd.Flags().BoolVar(&ociKodinfoInspectJSON, "json", false, "Output the validation result as JSON")

	ociPushKodinfoCmd.Flags().StringVarP(&ociKodinfoPushPackage, "package", "p", "", ".kodinfo or .kodinfo.oci artefact to push")
	addOCIRegistryFlags(ociPushKodinfoCmd, &ociKodinfoPushRegistryConfig, &ociKodinfoPushInsecure, &ociKodinfoPushPlainHTTP)

	ociPullKodinfoCmd.Flags().StringVarP(&ociKodinfoPullOutput, "output", "o", "", "Output .kodinfo.oci path (default: kod-kodinfo-<root>.kodinfo.oci)")
	addOCIRegistryFlags(ociPullKodinfoCmd, &ociKodinfoPullRegistryConfig, &ociKodinfoPullInsecure, &ociKodinfoPullPlainHTTP)
}
