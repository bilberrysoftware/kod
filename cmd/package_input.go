/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"fmt"
	"kod/internal"
	"os"
	"strings"
)

// resolveKodpkgInput accepts either a .kodpkg or an optional .kodoci wrapper.
// A .kodoci wrapper is validated and safely extracted to a temporary directory;
// the returned cleanup removes that temporary directory. A .kodapp is a
// deployment record and is rejected here.
func resolveKodpkgInput(inputPath string) (string, func(), error) {
	lower := strings.ToLower(inputPath)
	if strings.HasSuffix(lower, ".kodapp") {
		return "", func() {}, fmt.Errorf(".kodapp is a deployment record; use kod deploy -p <file.kodapp>")
	}
	if !strings.HasSuffix(lower, ".kodoci") {
		return inputPath, func() {}, nil
	}
	tempDir, err := os.MkdirTemp("", "kod-kodoci-input-*")
	if err != nil {
		return "", func() {}, fmt.Errorf("failed to create temporary wrapper directory: %w", err)
	}
	restoredPath, err := internal.UnpackOCIKodoci(inputPath, tempDir)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return "", func() {}, err
	}
	return restoredPath, func() { _ = os.RemoveAll(tempDir) }, nil
}
