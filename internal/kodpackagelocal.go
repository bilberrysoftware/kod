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

// ValidateKodPackageLocal validates a kod-package-local.yaml manifest.
func ValidateKodPackageLocal(manifest *types.KodPackageLocalManifest) error {
	if manifest == nil {
		return fmt.Errorf("kod-package-local manifest is nil")
	}
	if manifest.Format != types.KodPackageLocalFormat {
		return fmt.Errorf("unsupported kod-package-local format %q", manifest.Format)
	}
	if manifest.FormatVersion != types.KodPackageLocalFormatVersion {
		return fmt.Errorf("unsupported kod-package-local formatVersion %q", manifest.FormatVersion)
	}
	if strings.TrimSpace(manifest.Created) == "" {
		return fmt.Errorf("kod-package-local manifest is missing created timestamp")
	}
	if !validKodAppPathSegment(manifest.Package.Name) || !validKodAppPathSegment(manifest.Package.Version) {
		return fmt.Errorf("kod-package-local package name or version is not a safe path segment")
	}
	if strings.TrimSpace(manifest.Package.Type) == "" {
		return fmt.Errorf("kod-package-local manifest is missing package.type")
	}
	if strings.TrimSpace(manifest.Package.FormatVersion) == "" {
		return fmt.Errorf("kod-package-local manifest is missing package.formatVersion")
	}
	if !kodAppDigestPattern.MatchString(manifest.Package.SHA256) {
		return fmt.Errorf("kod-package-local manifest has invalid package.sha256 %q", manifest.Package.SHA256)
	}
	if !validKodPackageLocalFilename(manifest.Package.Filename) {
		return fmt.Errorf("kod-package-local manifest has invalid package.filename %q", manifest.Package.Filename)
	}
	host := strings.TrimSpace(manifest.Registry.Host)
	if host == "" || strings.Contains(host, "://") || strings.ContainsAny(host, "@/\\") {
		return fmt.Errorf("kod-package-local manifest has invalid registry.host %q", manifest.Registry.Host)
	}
	project := strings.TrimSpace(manifest.Registry.Project)
	if project == "" || strings.HasPrefix(project, "/") || strings.HasSuffix(project, "/") || strings.Contains(project, "..") || strings.Contains(project, `\`) {
		return fmt.Errorf("kod-package-local manifest has invalid registry.project %q", manifest.Registry.Project)
	}
	if manifest.Wrapper != nil {
		wrapper := manifest.Wrapper
		if !validKodPackageLocalFilename(wrapper.Filename) {
			return fmt.Errorf("kod-package-local manifest has invalid wrapper.filename %q", wrapper.Filename)
		}
		if !kodAppDigestPattern.MatchString(wrapper.ManifestDigest) {
			return fmt.Errorf("kod-package-local manifest has invalid wrapper.manifestDigest %q", wrapper.ManifestDigest)
		}
		if !kodAppDigestPattern.MatchString(wrapper.KodpkgLayerDigest) {
			return fmt.Errorf("kod-package-local manifest has invalid wrapper.kodpkgLayerDigest %q", wrapper.KodpkgLayerDigest)
		}
		if wrapper.KodpkgLayerDigest != manifest.Package.SHA256 {
			return fmt.Errorf("kod-package-local wrapper.kodpkgLayerDigest %q does not match package.sha256 %q", wrapper.KodpkgLayerDigest, manifest.Package.SHA256)
		}
		if _, err := normalizeArchitecture(wrapper.Architecture); err != nil {
			return fmt.Errorf("kod-package-local manifest has invalid wrapper.architecture %q: %w", wrapper.Architecture, err)
		}
	}
	seenOrigins := map[string]struct{}{}
	for idx, container := range manifest.Containers {
		original := types.ContainerImage{Registry: container.Registry, Repository: container.Repository, Tag: container.Tag, Digest: container.Digest}
		if strings.TrimSpace(original.Repository) == "" || strings.TrimSpace(original.Tag) == "" {
			return fmt.Errorf("kod-package-local container %d has incomplete original reference", idx+1)
		}
		if strings.Contains(original.Registry, "://") || strings.ContainsAny(original.Registry, "@/\\") {
			return fmt.Errorf("kod-package-local container %d has invalid original registry %q", idx+1, original.Registry)
		}
		if strings.TrimSpace(container.Local.Registry) == "" || strings.TrimSpace(container.Local.Repository) == "" || strings.TrimSpace(container.Local.Tag) == "" {
			return fmt.Errorf("kod-package-local container %d has incomplete local reference", idx+1)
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
