/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"
	"os"

	"kod/internal"

	"github.com/spf13/cobra"
)

var unpackToolsPackage string
var unpackToolsOutput string

// unpackToolsCmd represents the unpack-tools command
var unpackToolsCmd = &cobra.Command{
	Use:   "unpack-tools",
	Short: "Safely unpacks an offline tools archive for inspection",
	Long: `Safely unpacks a kod-tools archive into an output directory without executing
anything. The archive format is detected from its contents (tar.xz, tar.gz, tgz
or plain tar). Kod-generated archives are verified before extraction; generic
external install.sh archives without Kod metadata warn and continue. Traversal
paths, links, special files, duplicate entries and unsafe permissions are
rejected.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if unpackToolsPackage == "" {
			internal.Errorln("Error: --package is required")
			os.Exit(1)
		}
		dest, err := internal.UnpackToolsWithTrustAnchor(unpackToolsPackage, unpackToolsOutput, trustAnchorPath)
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Unpacked tools archive to:", dest)
	},
}

func init() {
	rootCmd.AddCommand(unpackToolsCmd)

	unpackToolsCmd.Flags().StringVarP(&unpackToolsPackage, "package", "p", "", "tools archive file to unpack")
	unpackToolsCmd.Flags().StringVarP(&unpackToolsOutput, "output", "o", ".", "directory to unpack into")
}
