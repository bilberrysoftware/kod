/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"fmt"
	"kod/internal"
	"os"

	"github.com/spf13/cobra"
)

var packagePath string

// unpackCmd represents the unpack command
var unpackCmd = &cobra.Command{
	Use:   "unpack",
	Short: "Unpacks a kodpkg to a temp folder and returns its location",
	Args:  cobra.NoArgs,
	Long: `Unpacks a kodpkg to a temporary folder. This allows for inspection before installation. 
.kodoci files are accepted too: their validated inner .kodpkg is extracted temporarily and
then unpacked through the existing path.

Unpack always recreates the temporary folder, even if it already exists. 
This is useful if you think the deploy command has not completely unpacked the package before installation.`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := validateUnpackInputs(packagePath); err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		if err := verifyPackageForCommand(packagePath); err != nil {
			fmt.Println("Error verifying package:", err)
			os.Exit(1)
		}
		fmt.Println("unpack called")

		resolvedPackagePath, cleanupInput, err := resolveKodpkgInput(packagePath)
		if err != nil {
			fmt.Println("Error preparing package input:", err)
			os.Exit(1)
		}
		defer cleanupInput()

		tmpFolder, err := internal.DoUnpack(context.Background(), resolvedPackagePath, true)
		if err != nil {
			fmt.Println("Error performing unpack", err)
			os.Exit(1)
		}
		fmt.Println("Completing unpack into:", tmpFolder)
		internal.Successln("Done.")
	},
}

func init() {
	rootCmd.AddCommand(unpackCmd)

	// Here you will define your flags and configuration settings.

	// Cobra supports Persistent Flags which will work for this command
	// and all subcommands, e.g.:
	// unpackCmd.PersistentFlags().String("foo", "", "A help for foo")

	// Cobra supports local flags which will only run when this command
	// is called directly, e.g.:
	// unpackCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")
	unpackCmd.Flags().StringVarP(&packagePath, "package", "p", "", ".kodpkg or .kodoci file to unpack")
}
