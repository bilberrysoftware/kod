/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kod/internal/archiveutil"
	"kod/internal/supplychain"
)

// ExtractTarArchive safely validates and extracts a tar-family archive into
// tmpFolder using external tar. Only regular files and directories are allowed.
func ExtractTarArchive(ctx context.Context, archivePath, tmpFolder string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	outAbs, err := filepath.Abs(tmpFolder)
	if err != nil {
		return "", fmt.Errorf("resolving output directory %q: %w", tmpFolder, err)
	}
	if err := os.MkdirAll(outAbs, 0o755); err != nil {
		return "", err
	}
	if _, err := archiveutil.ExtractValidated(ctx, archivePath, outAbs); err != nil {
		return "", fmt.Errorf("extracting archive %q: %w", archivePath, err)
	}
	if err := archiveutil.NormaliseExtractedTree(outAbs); err != nil {
		return "", fmt.Errorf("validating extracted archive tree: %w", err)
	}
	return tmpFolder, nil
}

func GetFirstSubfolder(ctx context.Context, folderPath string) (string, error) {
	entries, err := os.ReadDir(folderPath)
	if err != nil {
		fmt.Println("Error reading package folder contents:", err)
		return "", err
	}
	folderName := ""
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if entry.IsDir() {
			if folderName != "" {
				return "", fmt.Errorf("folder %q contains multiple top-level directories", folderPath)
			}
			folderName = entry.Name()
		}
	}
	return folderName, nil
}

func GetFirstSubfolderFast(packagePath string) (string, error) {
	names, err := archiveutil.List(context.Background(), packagePath)
	if err != nil {
		return "", err
	}
	topLevels := map[string]bool{}
	for _, raw := range names {
		name := strings.TrimPrefix(raw, "./")
		name = strings.TrimSuffix(name, "/")
		if name == "" || name == "." {
			continue
		}
		if idx := strings.Index(name, "/"); idx > 0 {
			topLevels[name[:idx]] = true
		} else {
			topLevels[name] = true
		}
	}
	if len(topLevels) != 1 {
		return "", fmt.Errorf("archive must contain a single top-level folder, found %d", len(topLevels))
	}
	for name := range topLevels {
		return name, nil
	}
	return "", fmt.Errorf("archive has no top-level folder")
}

func DoUnpack(ctx context.Context, packagePath string, deleteIfExists bool) (string, error) {
	// Verify that the package exists and is a file
	packageFile, err := os.Stat(packagePath)
	if err != nil {
		fmt.Println(packagePath, "does not exist")
		os.Exit(1)
	}
	if packageFile.IsDir() {
		fmt.Println(packagePath, "is a directory and not a regular file")
		os.Exit(1)
	}

	// Create temporary folder based on package name and version
	folderName, err := GetFirstSubfolderFast(packagePath)
	if err != nil {
		os.Exit(1)
	}
	if folderName == "" {
		fmt.Println("Archive doesn't have a root package folder. Not a valid kodpkg file. Exiting.")
		os.Exit(1)
	}

	tmpDir := os.TempDir()

	subPath := filepath.Join(tmpDir, folderName)
	_, err = os.Stat(subPath)
	if err == nil {
		if deleteIfExists {
			fmt.Println("Temporary folder", subPath, "already exists. Deleting.")
			err = os.RemoveAll(subPath)
			if err != nil {
				fmt.Println("Error deleting existing temporary folder. Folder:", subPath, "Error:", err)
				return "", nil
			}
		} else if _, sumErr := os.Stat(filepath.Join(subPath, supplychain.SumfileName)); os.IsNotExist(sumErr) {
			fmt.Println("Temporary folder", subPath, "already exists but is missing the sumfile; re-unpacking.")
			if err := os.RemoveAll(subPath); err != nil {
				fmt.Println("Error deleting incomplete temporary folder. Folder:", subPath, "Error:", err)
				return "", err
			}
		} else {
			fmt.Println("Temporary folder", subPath, "already exists. Verifying extracted files against the sumfile.")
			if _, missing, verifyErr := supplychain.VerifySumfileDir(subPath, true); verifyErr != nil {
				fmt.Println("Error verifying existing temporary folder:", verifyErr)
				return "", verifyErr
			} else if len(missing) > 0 {
				fmt.Println("Repairing missing extracted files:", strings.Join(missing, ", "))
				if repairErr := supplychain.RepairMissingFiles(packagePath, subPath, missing); repairErr != nil {
					fmt.Println("Error repairing existing temporary folder:", repairErr)
					return "", repairErr
				}
				if _, _, verifyErr := supplychain.VerifySumfileDir(subPath, false); verifyErr != nil {
					fmt.Println("Error verifying repaired temporary folder:", verifyErr)
					return "", verifyErr
				}
			}
			fmt.Println("Temporary folder", subPath, "already exists and is verified. Skipping re-unpacking of archive.")
			return subPath, nil
		}
	}

	err = UnarchiveTarXzFast(packagePath, tmpDir)
	if err != nil {
		fmt.Println("Error unpacking kodpkg package:", err)
		os.Exit(1)
	}
	tmpFolder := filepath.Join(tmpDir, folderName)
	if _, _, verifyErr := supplychain.VerifySumfileDir(tmpFolder, false); verifyErr != nil {
		fmt.Println("Error verifying unpacked package against sumfile:", verifyErr)
		return "", verifyErr
	}
	fmt.Println(fmt.Sprintf("Package '%s' for target '%s' unpacked to temporary folder '%s'", packagePath, folderName, tmpFolder))
	return tmpFolder, nil
}

func UnarchiveTarXzFast(packagePath, tmpDir string) error {
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("creating unpack directory: %w", err)
	}
	stageDir, err := os.MkdirTemp("", "kod-unpack-kodpkg-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	if _, err := archiveutil.ExtractValidated(context.Background(), packagePath, stageDir); err != nil {
		return fmt.Errorf("unpacking kodpkg archive failed: %w", err)
	}
	if err := archiveutil.NormaliseExtractedTree(stageDir); err != nil {
		return fmt.Errorf("validating unpacked kodpkg tree: %w", err)
	}
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		dest := filepath.Join(tmpDir, entry.Name())
		if _, statErr := os.Lstat(dest); statErr == nil {
			return fmt.Errorf("unpack destination %q already exists", dest)
		}
		if err := os.Rename(filepath.Join(stageDir, entry.Name()), dest); err != nil {
			return fmt.Errorf("moving unpacked entry %q into place: %w", entry.Name(), err)
		}
	}
	return nil
}
