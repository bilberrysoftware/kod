/*
Copyright © 2026-2027 Kod project Contributors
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

var deployToolsPackage string
var deployToolsPrefix string

// deployToolsCmd represents the deploy-tools command
var deployToolsCmd = &cobra.Command{
	Use:   "deploy-tools",
	Short: "Safely extracts and runs a tools archive install.sh",
	Long: `Safely extracts a kod-tools archive to a private temporary directory and runs
only its validated, regular install.sh script. Kod-generated archives are
verified before extraction or execution; generic external install.sh archives
without Kod metadata warn and continue. No downloads, sudo or prompts are used.
Use --prefix to install into a directory other than /usr/local.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if deployToolsPackage == "" {
			internal.Errorln("Error: --package is required")
			os.Exit(1)
		}
		if err := internal.DeployToolsWithTrustAnchor(context.Background(), deployToolsPackage, deployToolsPrefix, trustAnchorPath, os.Stdout, os.Stderr); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Tools deployed from:", deployToolsPackage)
	},
}

func init() {
	rootCmd.AddCommand(deployToolsCmd)

	deployToolsCmd.Flags().StringVarP(&deployToolsPackage, "package", "p", "", "tools archive file to deploy")
	deployToolsCmd.Flags().StringVar(&deployToolsPrefix, "prefix", "", "installation prefix passed to install.sh (default /usr/local)")
}
