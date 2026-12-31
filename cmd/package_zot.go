/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"fmt"
	"os"

	"kod/internal"

	"github.com/spf13/cobra"
)

var packageZotLocal bool
var packageZotServer string
var packageZotCLI string
var packageZotFormat string
var packageZotOutput string

// packageZotCmd represents the package-zot command
var packageZotCmd = &cobra.Command{
	Use:   "package-zot",
	Short: "Packages Zot registry server and CLI for offline Ubuntu amd64 install",
	Long: `Packages the pinned Zot v2.1.24 server and zli CLI for Linux Ubuntu amd64,
with a generated Zot server configuration template, install.sh, manifest and
licence metadata. No certificates, private keys or credentials are included.

By default the pinned upstream binaries are downloaded and verified with the
upstream SHA-256 checksums. --local resolves zot and zli from local PATH without
network access; --zot/--zli use explicit local ELF linux-amd64 paths.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		result, err := internal.PackageZot(context.Background(), internal.ZotPackageOptions{
			Local:      packageZotLocal,
			ZotPath:    packageZotServer,
			ZliPath:    packageZotCLI,
			Format:     packageZotFormat,
			Output:     packageZotOutput,
			KodVersion: version,
		})
		if err != nil {
			fmt.Println("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Packaged Zot archive:", result.OutputPath)
		fmt.Printf("Zot version: %s (linux-amd64)\n", result.Manifest.Zot.Version)
		fmt.Printf("  zot: %s (%s)\n", result.Manifest.Zot.Server.Path, result.Manifest.Zot.Server.Source)
		fmt.Printf("  zli: %s (%s)\n", result.Manifest.Zot.CLI.Path, result.Manifest.Zot.CLI.Source)
		for _, warning := range result.Manifest.Licences.Warnings {
			fmt.Println("Warning:", warning)
		}
	},
}

func init() {
	rootCmd.AddCommand(packageZotCmd)

	packageZotCmd.Flags().BoolVar(&packageZotLocal, "local", false, "resolve zot and zli from local PATH without network access")
	packageZotCmd.Flags().StringVar(&packageZotServer, "zot", "", "local zot server binary path")
	packageZotCmd.Flags().StringVar(&packageZotCLI, "zli", "", "local zli CLI binary path")
	packageZotCmd.Flags().StringVar(&packageZotFormat, "format", "tar.xz", "archive format: tar.xz, tar.gz or tgz")
	packageZotCmd.Flags().StringVarP(&packageZotOutput, "output", "o", "", "output archive file (default ./kod-zot-<kod-version>-linux-amd64.<ext>)")
}
