/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"os"

	"kod/internal"

	"github.com/spf13/cobra"
)

var ciModeFlag bool

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "kod",
	Short: "The Kubernetes Offline Deployment (kod) tool",
	Long: `The Kubernetes Offline Deployment (kod) tool helps you package and
deploy helm charts and helmfile configurations into offline, air-gapped environments.`,
	// Uncomment the following line if your bare application
	// has an action associated with it:
	// Run: func(cmd *cobra.Command, args []string) { },
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		internal.SetCIMode(ciModeFlag)
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	// Here you will define your flags and configuration settings.
	// Cobra supports persistent flags, which, if defined here,
	// will be global for your application.

	// rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.kod.yaml)")

	// Cobra also supports local flags, which will only run
	// when this action is called directly.
	// rootCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")
	rootCmd.PersistentFlags().BoolVar(&ciModeFlag, "ci", false, "Run non-interactively: never prompt, never attach stdin to subprocesses, and fail fast with actionable errors; requires preconfigured credentials and config")
}
