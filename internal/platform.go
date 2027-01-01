/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

var supportedTargetOS = map[string]struct{}{
	"linux":     {},
	"windows":   {},
	"darwin":    {},
	"freebsd":   {},
	"openbsd":   {},
	"netbsd":    {},
	"solaris":   {},
	"aix":       {},
	"dragonfly": {},
	"illumos":   {},
	"android":   {},
	"ios":       {},
	"plan9":     {},
	"js":        {},
	"wasip1":    {},
}

// ValidateTargetOS validates a target operating system name for packaging and
// deployment. Only one target platform is supported per invocation.
func ValidateTargetOS(value string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return "", fmt.Errorf("target OS must not be empty")
	}
	if trimmed == "all" {
		return "", fmt.Errorf("--os=all is not supported; choose one target platform per invocation")
	}
	if strings.ContainsAny(trimmed, "/\\") || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", fmt.Errorf("invalid target OS %q", value)
	}
	if _, ok := supportedTargetOS[trimmed]; !ok {
		return "", fmt.Errorf("unsupported target OS %q (supported: linux, windows, darwin, freebsd, openbsd, netbsd, solaris, aix, dragonfly, illumos, android, ios, plan9, js, wasip1)", value)
	}
	return trimmed, nil
}

// ResolveTargetPlatform resolves explicit --os/--arch values, defaulting to the
// local CLI platform when not supplied. One concrete target platform is chosen.
func ResolveTargetPlatform(osValue, archValue string, osProvided, archProvided bool) (string, string, error) {
	osText := strings.TrimSpace(osValue)
	if osText == "" {
		if osProvided {
			return "", "", fmt.Errorf("--os must not be empty when provided")
		}
		osText = runtime.GOOS
	} else if osProvided && osText != osValue {
		return "", "", fmt.Errorf("--os must not start or end with whitespace")
	}
	osNorm, err := ValidateTargetOS(osText)
	if err != nil {
		return "", "", err
	}

	archText := strings.TrimSpace(archValue)
	if archText == "" {
		if archProvided {
			return "", "", fmt.Errorf("--arch must not be empty when provided")
		}
		archText = runtime.GOARCH
	} else if archProvided && archText != archValue {
		return "", "", fmt.Errorf("--arch must not start or end with whitespace")
	}
	archNorm, err := normalizeArchitecture(archText)
	if err != nil {
		return "", "", fmt.Errorf("invalid target architecture %q: %w", archValue, err)
	}
	if archNorm == "multi" {
		return "", "", fmt.Errorf("--arch=multi is not supported; choose one target architecture per invocation")
	}
	return osNorm, archNorm, nil
}

// PlatformSuffix returns the generated archive filename suffix for a platform.
func PlatformSuffix(osName, archName string) string {
	return "-" + strings.ToLower(strings.TrimSpace(osName)) + "-" + strings.ToLower(strings.TrimSpace(archName))
}

// ParsePlatformSuffix extracts a trailing -<os>-<arch> platform from a filename
// before its extension. It returns ok=false when no recognised suffix is present.
func ParsePlatformSuffix(filename string) (string, string, bool) {
	base := filepath.Base(filename)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	archIdx := strings.LastIndex(base, "-")
	if archIdx <= 0 || archIdx == len(base)-1 {
		return "", "", false
	}
	archRaw := base[archIdx+1:]
	rest := base[:archIdx]
	osIdx := strings.LastIndex(rest, "-")
	if osIdx <= 0 || osIdx == len(rest)-1 {
		return "", "", false
	}
	osRaw := rest[osIdx+1:]
	osNorm, err := ValidateTargetOS(osRaw)
	if err != nil {
		return "", "", false
	}
	archNorm, err := normalizeArchitecture(archRaw)
	if err != nil || archNorm == "multi" {
		return "", "", false
	}
	return osNorm, archNorm, true
}

// ArchiveFilenameForPlatform ensures a generated archive filename ends with
// -<os>-<arch> before its extension, replacing an existing recognised platform
// suffix rather than adding a duplicate.
func ArchiveFilenameForPlatform(path, osName, archName string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	if oldOS, oldArch, ok := ParsePlatformSuffix(filepath.Base(path)); ok {
		oldSuffix := PlatformSuffix(oldOS, oldArch)
		if len(base) >= len(oldSuffix) && strings.EqualFold(base[len(base)-len(oldSuffix):], oldSuffix) {
			base = base[:len(base)-len(oldSuffix)]
		}
	}
	return base + PlatformSuffix(osName, archName) + ext
}

// PlatformOSFromFilenameOrDefault returns the platform OS recorded in a filename
// suffix, defaulting to the local CLI OS when absent.
func PlatformOSFromFilenameOrDefault(filename string) string {
	if osName, _, ok := ParsePlatformSuffix(filename); ok {
		return osName
	}
	return runtime.GOOS
}

// ValidateTargetImageArchitecture checks skopeo inspect OS/architecture data
// against the package target platform. Empty inspect fields are treated as
// unknown and do not fail; explicit mismatches return an actionable error.
func ValidateTargetImageArchitecture(imageRef, foundOS, foundArch, targetOS, targetArch string) error {
	foundOSNorm := strings.ToLower(strings.TrimSpace(foundOS))
	foundArchNorm := strings.ToLower(strings.TrimSpace(foundArch))
	if foundArchNorm != "" {
		if normalized, err := normalizeArchitecture(foundArchNorm); err == nil {
			foundArchNorm = normalized
		}
		if foundArchNorm != targetArch {
			return fmt.Errorf("container image %q does not match target platform %s/%s (inspect reported architecture %q)", imageRef, targetOS, targetArch, foundArch)
		}
	}
	if foundOSNorm != "" && foundOSNorm != targetOS {
		return fmt.Errorf("container image %q does not match target platform %s/%s (inspect reported OS %q)", imageRef, targetOS, targetArch, foundOS)
	}
	return nil
}

// IsWrongArchitectureMessage recognises common skopeo/skopeo-copy errors caused
// by a missing target platform manifest.
func IsWrongArchitectureMessage(output string) bool {
	lower := strings.ToLower(output)
	for _, needle := range []string{
		"no image found in manifest list for architecture",
		"no image found in manifest list for os",
		"no image found in image index for architecture",
		"no image found in image index for os",
		"no matching manifest for",
		"does not match the specified platform",
		"does not match target platform",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// ValidateDeployPlatform validates a package's recorded architecture (and any
// platform recorded by the archive filename suffix) against a deploy target.
func ValidateDeployPlatform(packageArch, packageFilename, targetOS, targetArch string) error {
	arch := strings.TrimSpace(packageArch)
	if arch == "" {
		arch = runtime.GOARCH
	}
	normalizedArch, err := normalizeArchitecture(arch)
	if err != nil {
		return fmt.Errorf("package has invalid architecture %q: %w", packageArch, err)
	}
	osNorm, err := ValidateTargetOS(targetOS)
	if err != nil {
		return err
	}
	targetArchNorm, err := normalizeArchitecture(targetArch)
	if err != nil {
		return fmt.Errorf("invalid deploy target architecture %q: %w", targetArch, err)
	}
	if targetArchNorm == "multi" {
		return fmt.Errorf("--arch=multi is not supported; choose one deployment target architecture")
	}
	if normalizedArch != targetArchNorm {
		return fmt.Errorf("package architecture %q does not match deploy target architecture %q; package the chart for %s/%s first", normalizedArch, targetArchNorm, osNorm, targetArchNorm)
	}
	if strings.TrimSpace(packageFilename) != "" {
		if fileOS, fileArch, ok := ParsePlatformSuffix(packageFilename); ok {
			if fileArch != normalizedArch {
				return fmt.Errorf("package filename %q records architecture %q but package metadata arch is %q", packageFilename, fileArch, normalizedArch)
			}
			if fileOS != osNorm {
				return fmt.Errorf("package filename %q records platform %s/%s but deploy target is %s/%s", packageFilename, fileOS, fileArch, osNorm, targetArchNorm)
			}
		}
	}
	return nil
}
