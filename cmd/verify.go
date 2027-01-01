/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"os"
	"strings"

	"kod/internal"
	"kod/internal/supplychain"

	"github.com/spf13/cobra"
)

var verifyPackagePath string

var verifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Verifies a signed Kod package without modifying it",
	Args:  cobra.NoArgs,
	Long: `Verifies the integrity and signatures of a .kodpkg, .kodoci, .kodapp or
Kod-generated tools/Zot archive without unpacking it to an output directory or
modifying any input file. Generic external tools archives without Kod metadata
are reported as not Kod-signed and exit non-zero.

Verification is fail-closed: the outer .sha256 sidecar, archive signature,
internal kod-sumfile.json, SBOM signature and SBOM validity are all required.
The signature algorithm recorded in the package metadata is read and checked
against the signed statement and trust anchor. A trust anchor must be provided
with --trust-anchor or KOD_TRUST_ANCHOR_FILE; there is no built-in anchor and
no legacy/unsigned acceptance mode.

Tools and Zot archive verification covers Kod-generated archives; generic
external tools archives are reported as not Kod-signed.`,
	Example: `  kod verify -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg --trust-anchor ./kod-trust-anchor.yaml
  kod verify -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci --trust-anchor ./kod-trust-anchor.yaml
  kod verify -p /tmp/kod-demo-1.0.0-linux-amd64.kodapp --trust-anchor ./kod-trust-anchor.yaml`,
	Run: func(cmd *cobra.Command, args []string) {
		if strings.TrimSpace(verifyPackagePath) == "" {
			internal.Errorln("Error: -p/--package is required")
			os.Exit(1)
		}
		lower := strings.ToLower(strings.TrimSpace(verifyPackagePath))
		if strings.HasSuffix(lower, ".tar.xz") || strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar") {
			toolResult, err := internal.VerifyToolArchiveAuto(verifyPackagePath, trustAnchorPath)
			if err != nil {
				internal.Errorln("Error:", err)
				os.Exit(1)
			}
			if toolResult.GenericExternal {
				fmt.Println("Not a Kod-signed archive:", verifyPackagePath)
				for _, warning := range toolResult.Warnings {
					fmt.Println(warning)
				}
				os.Exit(1)
			}
			fmt.Println("Verified Kod", toolResult.Kind, "archive:", verifyPackagePath)
			fmt.Println("Signature algorithm:", toolResult.Algorithm)
			fmt.Println("Outer SHA-256 sidecar: verified")
			fmt.Println("Internal sumfile: verified")
			fmt.Println("Archive signature: verified")
			fmt.Println("SBOM signature: verified")
			fmt.Println("SBOM validation: passed")
			if toolResult.Signer != nil {
				fmt.Println("Signer identity:", toolResult.Signer.Identity)
				fmt.Println("Signature tier:", toolResult.Signer.Tier)
			}
			internal.Successln("Done.")
			return
		}
		result, err := supplychain.VerifyArchive(verifyPackagePath, supplychain.VerifyOptions{TrustAnchorPath: trustAnchorPath})
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Verified package:", verifyPackagePath)
		fmt.Println("Signature algorithm:", result.SignatureAlgorithm)
		fmt.Println("Outer SHA-256 sidecar: verified")
		fmt.Println("Internal sumfile: verified")
		fmt.Println("Archive signature: verified")
		fmt.Println("SBOM signature: verified")
		fmt.Println("SBOM validation: passed")
		if result.Signer != nil {
			fmt.Println("Signer identity:", result.Signer.Identity)
			fmt.Println("Signature tier:", result.Signer.Tier)
			if result.Signer.KeyIDP521 != "" {
				fmt.Println("P-521 key ID:", result.Signer.KeyIDP521)
			}
			if result.Signer.KeyIDP384 != "" {
				fmt.Println("P-384 key ID:", result.Signer.KeyIDP384)
			}
			if result.Signer.KeyIDMLDSA87 != "" {
				fmt.Println("ML-DSA-87 key ID:", result.Signer.KeyIDMLDSA87)
			}
			fmt.Println("Signed at:", result.Signer.StatementTime.Format("2006-01-02T15:04:05Z07:00"))
		}
		if result.SBOMSubjectPath != "" {
			fmt.Println("SBOM subject:", result.SBOMSubjectPath)
		}
		internal.Successln("Done.")
	},
}

func init() {
	rootCmd.AddCommand(verifyCmd)
	verifyCmd.Flags().StringVarP(&verifyPackagePath, "package", "p", "", ".kodpkg, .kodoci or .kodapp file to verify")
}
