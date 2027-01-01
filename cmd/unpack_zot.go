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

var unpackZotPackage string
var unpackZotOutput string

// unpackZotCmd represents the unpack-zot command
var unpackZotCmd = &cobra.Command{
	Use:   "unpack-zot",
	Short: "Safely unpacks an offline Zot package for inspection",
	Long: `Safely unpacks a kod-zot archive into an output directory without executing
anything. The archive format is detected from its contents (tar.xz, tar.gz, tgz
or plain tar). Kod-generated Zot archives are verified before extraction and
missing Kod metadata fails closed; traversal paths, links, special files,
duplicate entries and unsafe permissions are rejected.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if unpackZotPackage == "" {
			internal.Errorln("Error: --package is required")
			os.Exit(1)
		}
		dest, err := internal.UnpackZotWithTrustAnchor(unpackZotPackage, unpackZotOutput, trustAnchorPath)
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Unpacked Zot package to:", dest)
	},
}

func init() {
	rootCmd.AddCommand(unpackZotCmd)

	unpackZotCmd.Flags().StringVarP(&unpackZotPackage, "package", "p", "", "Zot archive file to unpack")
	unpackZotCmd.Flags().StringVarP(&unpackZotOutput, "output", "o", ".", "directory to unpack into")
}
