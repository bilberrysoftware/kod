/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var completionNoDescriptions bool

var completionCmd = &cobra.Command{
	Use:   "completion [bash|zsh|fish|powershell]",
	Short: "Generate the autocompletion script for the specified shell",
	Long: `Generate shell completion scripts for kod.

The scripts are written to standard output only; kod does not write shell
profile files or modify your environment. Load a script in the current shell
with source or write it to your shell's completion directory yourself.`,
	Example: `  kod completion bash
  kod completion bash --no-descriptions
  source <(kod completion bash)

  # bash, per-user install
  mkdir -p ~/.local/share/bash-completion/completions
  kod completion bash > ~/.local/share/bash-completion/completions/kod`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return cmd.Help()
		}
		return fmt.Errorf("unsupported shell %q (supported: bash, zsh, fish, powershell)", args[0])
	},
}

var bashCompletionCmd = &cobra.Command{
	Use:   "bash",
	Short: "Generate the autocompletion script for bash",
	Long: `Generate the bash completion script for kod.

The script uses Cobra's bash completion V2 protocol. It writes only the
completion script to standard output. Load it in the current shell with:

  source <(kod completion bash)

Or install it for future sessions:

  mkdir -p ~/.local/share/bash-completion/completions
  kod completion bash > ~/.local/share/bash-completion/completions/kod`,
	Example: `  source <(kod completion bash)
  kod completion bash --no-descriptions`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Root().GenBashCompletionV2(cmd.OutOrStdout(), !completionNoDescriptions)
	},
}

var zshCompletionCmd = &cobra.Command{
	Use:   "zsh",
	Short: "Generate the autocompletion script for zsh",
	Long: `Generate the zsh completion script for kod and write it to standard output.

Load it in the current shell with:

  source <(kod completion zsh)

Or write it to a directory in your zsh fpath yourself.`,
	Example: `  source <(kod completion zsh)
  kod completion zsh --no-descriptions`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if completionNoDescriptions {
			return cmd.Root().GenZshCompletionNoDesc(cmd.OutOrStdout())
		}
		return cmd.Root().GenZshCompletion(cmd.OutOrStdout())
	},
}

var fishCompletionCmd = &cobra.Command{
	Use:   "fish",
	Short: "Generate the autocompletion script for fish",
	Long: `Generate the fish completion script for kod and write it to standard output.

Load it in the current shell with:

  kod completion fish | source

Or write it to your fish completions directory yourself.`,
	Example: `  kod completion fish | source
  kod completion fish --no-descriptions`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Root().GenFishCompletion(cmd.OutOrStdout(), !completionNoDescriptions)
	},
}

var powershellCompletionCmd = &cobra.Command{
	Use:   "powershell",
	Short: "Generate the autocompletion script for powershell",
	Long: `Generate the PowerShell completion script for kod and write it to standard output.

Load it in the current PowerShell session with:

  kod completion powershell | Out-String | Invoke-Expression

Or write it to a PowerShell profile script yourself.`,
	Example: `  kod completion powershell | Out-String | Invoke-Expression
  kod completion powershell --no-descriptions`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if completionNoDescriptions {
			return cmd.Root().GenPowerShellCompletion(cmd.OutOrStdout())
		}
		return cmd.Root().GenPowerShellCompletionWithDesc(cmd.OutOrStdout())
	},
}

func init() {
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.AddCommand(completionCmd)
	completionCmd.AddCommand(bashCompletionCmd, zshCompletionCmd, fishCompletionCmd, powershellCompletionCmd)
	completionCmd.PersistentFlags().BoolVar(&completionNoDescriptions, "no-descriptions", false, "disable completion descriptions")
}
