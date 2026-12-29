/*
Copyright © 2026 Kod project Contributors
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
// the returned cleanup removes that temporary directory.
func resolveKodpkgInput(inputPath string) (string, func(), error) {
	if !strings.HasSuffix(strings.ToLower(inputPath), ".kodoci") {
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
