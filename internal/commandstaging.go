/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const commandStagingParent = ".kod-commands"

// PrepareCommandStaging creates the deterministic local staging directory used
// by --output-commands-only. It is called only after package and flag
// validation succeeds. The directory is created with restrictive permissions.
func PrepareCommandStaging(cwd, packageName, packageVersion, osName, archName string) (string, error) {
	for _, component := range []string{packageName, packageVersion, osName, archName} {
		if err := validateCommandStagingComponent(component); err != nil {
			return "", err
		}
	}
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("resolving staging working directory: %w", err)
	}
	parent := filepath.Join(absCWD, commandStagingParent)
	if info, err := os.Lstat(parent); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", fmt.Errorf("staging parent %q must be a real directory", parent)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("creating staging parent: %w", err)
	}
	if err := os.Chmod(parent, 0o700); err != nil {
		return "", err
	}
	baseName := strings.Join([]string{packageName, packageVersion, osName, archName}, "-")
	base := filepath.Join(parent, baseName)
	rel, err := filepath.Rel(parent, base)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("staging path escapes %s", parent)
	}
	if err := os.RemoveAll(base); err != nil {
		return "", fmt.Errorf("resetting staging directory: %w", err)
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", fmt.Errorf("creating staging directory: %w", err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	return absBase, nil
}

// CopyCommandStagingTree copies regular package files into a staging directory.
func CopyCommandStagingTree(srcRoot, stagingRoot string) error {
	return copyToolsTree(srcRoot, stagingRoot)
}

func validateCommandStagingComponent(value string) error {
	if value == "" || value == "." || value == ".." {
		return fmt.Errorf("invalid staging path component %q", value)
	}
	if strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") || strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("unsafe staging path component %q", value)
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("._+-", r) {
			continue
		}
		return fmt.Errorf("unsafe character in staging path component %q", value)
	}
	if strings.HasPrefix(value, ".") {
		return fmt.Errorf("staging path component must not start with a dot: %q", value)
	}
	return nil
}
