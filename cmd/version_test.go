/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import "testing"

func TestVersionCommandRegistered(t *testing.T) {
	found := false
	for _, command := range rootCmd.Commands() {
		if command.Name() == "version" {
			found = true
			if command.Args == nil {
				t.Fatal("version command must reject unexpected arguments")
			}
			if len(command.Flags().Args()) != 0 {
				t.Fatalf("unexpected version flags: %v", command.Flags().Args())
			}
		}
	}
	if !found {
		t.Fatal("version command is not registered on the root command")
	}
	if version != "v0.5.0" {
		t.Fatalf("default version = %q, want v0.5.0", version)
	}
}
