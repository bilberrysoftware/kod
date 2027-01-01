/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"kod/internal/archiveutil"
)

// createPackageArchive creates a tar.xz archive whose single top-level folder is
// rootName from sourceDir, using external tar with direct argument vectors.
// sourceDir is temporarily renamed into a sibling staging parent so the archive
// root name is preserved without shell interpolation or copying the tree; the
// original sourceDir path is restored afterwards so warning/report paths remain
// valid.
func createPackageArchive(ctx context.Context, sourceDir, archivePath, rootName string) error {
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return err
	}
	if filepath.Base(rootName) != rootName || rootName == "" || rootName == "." || rootName == ".." {
		return fmt.Errorf("invalid archive root name %q", rootName)
	}
	stageParent, err := os.MkdirTemp(filepath.Dir(absSource), ".kod-archive-stage-*")
	if err != nil {
		return fmt.Errorf("creating archive staging parent: %w", err)
	}
	defer os.RemoveAll(stageParent)
	staged := filepath.Join(stageParent, rootName)
	if err := os.Rename(absSource, staged); err != nil {
		return fmt.Errorf("staging package directory for archive: %w", err)
	}
	restored := false
	defer func() {
		if !restored {
			_ = os.Rename(staged, absSource)
		}
	}()
	if err := archiveutil.Create(ctx, archivePath, stageParent, rootName, "tar.xz"); err != nil {
		return err
	}
	if err := os.Rename(staged, absSource); err != nil {
		return fmt.Errorf("restoring staged package directory: %w", err)
	}
	restored = true
	return nil
}
