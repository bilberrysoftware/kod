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

var deployZotPackage string
var deployZotPrefix string
var deployZotListen string
var deployZotPort int
var deployZotConfigDir string
var deployZotDataDir string
var deployZotTLSDir string
var deployZotSANs []string
var deployZotCert string
var deployZotKey string
var deployZotHtpasswd string
var deployZotValidityDays int
var deployZotRegenerateCert bool
var deployZotUpgrade bool

// deployZotCmd represents the deploy-zot command
var deployZotCmd = &cobra.Command{
	Use:   "deploy-zot",
	Short: "Safely extracts and runs a Zot package install.sh",
	Long: `Safely extracts a kod-zot archive to a private temporary directory and runs
only its validated, regular install.sh script to install, configure and start
Zot as an Ubuntu systemd service. Kod-generated Zot archives are verified before
extraction or execution and missing Kod metadata fails closed. Kod never invokes sudo automatically; run as
root or with sudo. No downloads are performed by Kod.

Defaults: prefix /usr/local, listen 127.0.0.1:5000, config /etc/zot, data
/var/lib/zot, TLS enabled with a generated ECDSA P-521 certificate pair.
Wildcard binds are rejected and non-loopback listen addresses require --htpasswd.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if deployZotPackage == "" {
			internal.Errorln("Error: --package is required")
			os.Exit(1)
		}
		err := internal.DeployZotWithTrustAnchor(context.Background(), deployZotPackage, internal.ZotDeployOptions{
			Prefix:         deployZotPrefix,
			Listen:         deployZotListen,
			Port:           deployZotPort,
			ConfigDir:      deployZotConfigDir,
			DataDir:        deployZotDataDir,
			TLSDir:         deployZotTLSDir,
			SANs:           deployZotSANs,
			CertFile:       deployZotCert,
			KeyFile:        deployZotKey,
			HtpasswdFile:   deployZotHtpasswd,
			ValidityDays:   deployZotValidityDays,
			RegenerateCert: deployZotRegenerateCert,
			Upgrade:        deployZotUpgrade,
		}, trustAnchorPath, os.Stdout, os.Stderr)
		if err != nil {
			internal.Errorln("Error:", err)
			os.Exit(1)
		}
		fmt.Println("Zot deployed from:", deployZotPackage)
	},
}

func init() {
	rootCmd.AddCommand(deployZotCmd)

	deployZotCmd.Flags().StringVarP(&deployZotPackage, "package", "p", "", "Zot archive file to deploy")
	deployZotCmd.Flags().StringVar(&deployZotPrefix, "prefix", "/usr/local", "binary install prefix")
	deployZotCmd.Flags().StringVar(&deployZotListen, "listen", "127.0.0.1", "Zot listen address (wildcards rejected)")
	deployZotCmd.Flags().IntVar(&deployZotPort, "port", 5000, "Zot listen port")
	deployZotCmd.Flags().StringVar(&deployZotConfigDir, "config-dir", "/etc/zot", "Zot configuration directory")
	deployZotCmd.Flags().StringVar(&deployZotDataDir, "data-dir", "/var/lib/zot", "Zot storage root")
	deployZotCmd.Flags().StringVar(&deployZotTLSDir, "tls-dir", "", "managed TLS directory (default <config-dir>/tls)")
	deployZotCmd.Flags().StringArrayVar(&deployZotSANs, "san", nil, "additional DNS name or IP SAN (repeatable)")
	deployZotCmd.Flags().StringVar(&deployZotCert, "cert", "", "custom server certificate path (with --key)")
	deployZotCmd.Flags().StringVar(&deployZotKey, "key", "", "custom server private key path (with --cert)")
	deployZotCmd.Flags().StringVar(&deployZotHtpasswd, "htpasswd", "", "htpasswd file (required for non-loopback listen)")
	deployZotCmd.Flags().IntVar(&deployZotValidityDays, "validity-days", 825, "generated leaf certificate validity in days")
	deployZotCmd.Flags().BoolVar(&deployZotRegenerateCert, "regenerate-cert", false, "explicitly replace an existing managed certificate pair")
	deployZotCmd.Flags().BoolVar(&deployZotUpgrade, "upgrade", false, "explicitly replace managed config/unit and restart Zot")
}
