/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"os"
	"strings"

	"kod/internal"
)

// cleanupTempPaths removes temporary working folders after successful
// completion. Deletion failures are reported as warnings without failing the
// command, matching deploy --cleanup.
func cleanupTempPaths(paths []string) {
	seen := map[string]struct{}{}
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		internal.Infoln("Cleaning up temporary folder", path)
		if err := os.RemoveAll(path); err != nil {
			internal.Warnln("WARNING: Error deleting temporary folder. Folder:", path, "Error:", err)
		}
	}
}
