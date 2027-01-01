/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"fmt"
	"os"
	"runtime"

	"kod/internal"
	"kod/internal/supplychain"

	"github.com/spf13/cobra"
)

var packageToolsOS string
var packageToolsArch string
var packageToolsLocal bool
var packageToolsExtras []string
var packageToolsFormat string
var packageToolsOutput string
var packageToolsSignatureAlgorithm string

// packageToolsCmd represents the package-tools command
var packageToolsCmd = &cobra.Command{
	Use:   "package-tools",
	Short: "Packages offline tool binaries and licences",
	Long: `Packages the external command-line tools used by kod into an offline tools archive.

Supported platforms are linux-amd64 (primary), linux-arm64 and darwin-arm64.
--os and --arch default to the host platform and are validated against that matrix.
By default the latest supported Helm 3, helmfile, kubectl and ORAS binaries are
downloaded and verified with their upstream SHA-256 checksums. skopeo is resolved
from the local PATH because upstream does not publish binary release assets, and
kod uses the running executable when the target platform matches (otherwise a
target-platform kod from PATH). --local resolves every required tool from PATH
without network access. --extras adds local-only extra tools. The archive embeds
an SPDX SBOM and kod-sumfile.json and is written with outer .sha256, archive
signature and SBOM signature sidecars; --signature-algorithm selects the signing
scheme.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		signingKeys, signingErr := supplychain.PrepareSigning(packageToolsSignatureAlgorithm)
		if signingErr != nil {
			internal.Errorln("Error:", signingErr)
			os.Exit(1)
		}
		opts := internal.ToolsPackageOptions{
			OS:                 packageToolsOS,
			Arch:               packageToolsArch,
			Local:              packageToolsLocal,
			Extras:             packageToolsExtras,
			KodVersion:         version,
			Format:             packageToolsFormat,
			Output:             packageToolsOutput,
			SignatureAlgorithm: signingKeys.Scheme,
			SigningKeys:        signingKeys,
		}
		result, err := internal.PackageTools(context.Background(), opts)
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Packaged tools archive:", result.OutputPath)
		fmt.Printf("Platform: %s-%s\n", result.Manifest.Platform.OS, result.Manifest.Platform.Arch)
		for _, tool := range result.Manifest.Tools {
			fmt.Printf("  %s %s (%s)\n", tool.Name, tool.Version, tool.Source)
		}
		for _, warning := range result.Manifest.Licences.Warnings {
			fmt.Println("Warning:", warning)
		}
	},
}

func init() {
	rootCmd.AddCommand(packageToolsCmd)

	packageToolsCmd.Flags().StringVar(&packageToolsOS, "os", runtime.GOOS, "target operating system (linux, darwin)")
	packageToolsCmd.Flags().StringVar(&packageToolsArch, "arch", runtime.GOARCH, "target architecture (amd64, arm64)")
	packageToolsCmd.Flags().BoolVar(&packageToolsLocal, "local", false, "resolve all required tools from local PATH without network access")
	packageToolsCmd.Flags().StringArrayVar(&packageToolsExtras, "extras", nil, "local extra tool path or PATH name to include (repeatable)")
	packageToolsCmd.Flags().StringVar(&packageToolsFormat, "format", "tar.xz", "archive format: tar.xz, tar.gz or tgz")
	packageToolsCmd.Flags().StringVarP(&packageToolsOutput, "output", "o", "", "output archive file (default ./kod-tools-<kod-version>-<os>-<arch>.<ext>)")
	packageToolsCmd.Flags().StringVar(&packageToolsSignatureAlgorithm, "signature-algorithm", supplychain.DefaultSignatureAlgorithm, "Package signature algorithm: p521+ml-dsa87 (default), p521, p384 or p384+ml-dsa87")
}
