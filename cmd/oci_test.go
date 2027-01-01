/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import "testing"

func TestOCIRegistryCommandsAndFlagsRegistered(t *testing.T) {
	if ociCmd == nil {
		t.Fatal("expected oci command to be registered")
	}
	for _, command := range []struct {
		name  string
		flags []string
	}{
		{"pack", []string{"package", "output", "arch"}},
		{"unpack", []string{"package", "output"}},
		{"inspect", []string{"package", "json"}},
		{"push", []string{"package", "registry-config", "insecure", "plain-http"}},
		{"pull", []string{"output", "registry-config", "insecure", "plain-http"}},
	} {
		found := false
		for _, sub := range ociCmd.Commands() {
			if sub.Name() == command.name {
				found = true
				for _, flagName := range command.flags {
					if sub.Flags().Lookup(flagName) == nil {
						t.Fatalf("oci %s missing flag --%s", command.name, flagName)
					}
				}
			}
		}
		if !found {
			t.Fatalf("expected oci %s subcommand", command.name)
		}
	}
}
