/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"strings"

	"kod/types"
)

func validKodPackageLocalFilename(value string) bool {
	if value == "" || strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") {
		return false
	}
	return true
}

// ValidateKodPackageLocal validates the mirror-shape kod-package-local.yaml.
func ValidateKodPackageLocal(local *types.KodPackageLocal) error {
	if local == nil {
		return fmt.Errorf("kod-package-local manifest is nil")
	}
	if local.Format != types.KodPackageLocalFormat {
		return fmt.Errorf("unsupported kod-package-local format %q", local.Format)
	}
	if local.FormatVersion != types.KodPackageLocalFormatVersion {
		return fmt.Errorf("unsupported kod-package-local formatVersion %q", local.FormatVersion)
	}
	if _, err := normalizeArchitecture(local.Arch); err != nil {
		return fmt.Errorf("invalid kod-package-local arch %q: %w", local.Arch, err)
	}
	if strings.TrimSpace(local.Type) == "" {
		return fmt.Errorf("kod-package-local is missing type")
	}
	if !validKodAppPathSegment(local.Name) || !validKodAppPathSegment(local.Version) {
		return fmt.Errorf("kod-package-local name or version is not a safe path segment")
	}
	seenOrigins := map[string]struct{}{}
	for idx, container := range local.Containers {
		original := types.ContainerImage{Registry: container.Registry, Repository: container.Repository, Tag: container.Tag, Digest: container.Digest, ImageFormat: container.ImageFormat}
		if strings.TrimSpace(original.Repository) == "" || strings.TrimSpace(original.Tag) == "" {
			return fmt.Errorf("kod-package-local container %d has incomplete original reference", idx+1)
		}
		// Some charts put a registry plus namespace prefix in a single values
		// field (for example public.ecr.aws/docker/library); the archive and
		// local target repository preserve that path as nested components.
		if strings.Contains(original.Registry, "://") || strings.ContainsAny(original.Registry, "@\\") ||
			strings.HasPrefix(original.Registry, "/") || strings.HasSuffix(original.Registry, "/") {
			return fmt.Errorf("kod-package-local container %d has invalid original registry %q", idx+1, original.Registry)
		}
		if strings.TrimSpace(container.Local.Registry) == "" || strings.TrimSpace(container.Local.Repository) == "" || strings.TrimSpace(container.Local.Tag) == "" {
			return fmt.Errorf("kod-package-local container %d has incomplete local reference", idx+1)
		}
		if _, err := NormalizeContainerImageFormat(container.ImageFormat); err != nil {
			return fmt.Errorf("kod-package-local container %d has invalid imageFormat: %w", idx+1, err)
		}
		if _, err := NormalizeContainerImageFormat(container.Local.ImageFormat); err != nil {
			return fmt.Errorf("kod-package-local container %d has invalid local imageFormat: %w", idx+1, err)
		}
		if strings.Contains(container.Local.Registry, "://") || strings.ContainsAny(container.Local.Registry, "@/\\") {
			return fmt.Errorf("kod-package-local container %d has invalid local registry %q", idx+1, container.Local.Registry)
		}
		key := original.Registry + "\x00" + original.Repository + "\x00" + original.Tag + "\x00" + original.Digest
		if _, exists := seenOrigins[key]; exists {
			return fmt.Errorf("kod-package-local container %d duplicates an existing original reference", idx+1)
		}
		seenOrigins[key] = struct{}{}
	}
	return nil
}

// ValidateKodPackageLocalAgainstPackage checks that kod-package-local mirrors
// the kernel package shape exactly: type/name/version/sources and original
// container fields in the same order.
func ValidateKodPackageLocalAgainstPackage(local *types.KodPackageLocal, pkg *types.Package) error {
	if local == nil || pkg == nil {
		return fmt.Errorf("kod-package-local and kod-package must both be provided")
	}
	NormalisePackageMetadata(pkg)
	if strings.TrimSpace(local.Arch) == "" {
		local.Arch = pkg.Arch
	}
	NormaliseKodPackageLocalMetadata(local)
	if err := ValidateKodPackageLocal(local); err != nil {
		return err
	}
	if err := ValidatePackageMetadata(pkg); err != nil {
		return err
	}
	if local.Arch != pkg.Arch {
		return fmt.Errorf("kod-package-local arch %q does not match kod-package arch %q", local.Arch, pkg.Arch)
	}
	if local.Type != pkg.Type || local.Name != pkg.Name || local.Version != pkg.Version {
		return fmt.Errorf("kod-package-local type/name/version does not match kod-package.yaml")
	}
	if len(local.Sources) != len(pkg.Sources) {
		return fmt.Errorf("kod-package-local sources count does not match kod-package.yaml")
	}
	for idx := range local.Sources {
		if local.Sources[idx] != pkg.Sources[idx] {
			return fmt.Errorf("kod-package-local sources entry %d does not match kod-package.yaml", idx+1)
		}
	}
	if len(local.Containers) != len(pkg.Containers) {
		return fmt.Errorf("kod-package-local container count does not match kod-package.yaml")
	}
	for idx := range local.Containers {
		got := local.Containers[idx]
		want := pkg.Containers[idx]
		if got.Registry != want.Registry || got.Repository != want.Repository || got.Tag != want.Tag || got.Digest != want.Digest {
			return fmt.Errorf("kod-package-local container %d original reference does not match kod-package.yaml", idx+1)
		}
		gotFormat, _ := NormalizeContainerImageFormat(got.ImageFormat)
		wantFormat, _ := NormalizeContainerImageFormat(want.ImageFormat)
		if gotFormat != wantFormat {
			return fmt.Errorf("kod-package-local container %d imageFormat %q does not match kod-package.yaml %q", idx+1, gotFormat, wantFormat)
		}
		if got.RequestedTag != want.RequestedTag || got.AliasTag != want.AliasTag || got.LatestResolution != want.LatestResolution || !sameStringSlice(got.AliasCandidates, want.AliasCandidates) {
			return fmt.Errorf("kod-package-local container %d latest-tag provenance does not match kod-package.yaml", idx+1)
		}
	}
	return nil
}
