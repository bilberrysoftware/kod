/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"testing"

	"kod/internal/supplychain"
	"kod/internal/testkeys"
)

func TestMain(m *testing.M) {
	cleanup := func() {}
	if os.Getenv(supplychain.EnvSigningIdentity) == "" || os.Getenv(supplychain.EnvTrustAnchorFile) == "" {
		var err error
		cleanup, err = testkeys.SetupProcessEnv(supplychain.DefaultSignatureAlgorithm)
		if err != nil {
			fmt.Fprintln(os.Stderr, "failed to set up test signing environment:", err)
			os.Exit(1)
		}
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}
