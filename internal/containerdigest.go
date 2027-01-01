/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"strings"
)

// ValidateContainerDigestConflict rejects copying a container image when an
// existing destination reference has a different digest from the source image.
// Identical digests and missing digest data are allowed (the latter leaves the
// existing copy path behaviour unchanged).
func ValidateContainerDigestConflict(sourceRef, destinationRef, sourceDigest, destinationDigest string) error {
	src := strings.TrimSpace(sourceDigest)
	dst := strings.TrimSpace(destinationDigest)
	if src == "" || dst == "" || strings.EqualFold(src, dst) {
		return nil
	}
	sourceLabel := strings.TrimSpace(sourceRef)
	if sourceLabel == "" {
		sourceLabel = "source image"
	}
	destinationLabel := strings.TrimSpace(destinationRef)
	if destinationLabel == "" {
		destinationLabel = "destination image"
	}
	return fmt.Errorf("container image conflict: source %q has digest %s but existing destination %q has digest %s; refusing to overwrite the existing image", sourceLabel, src, destinationLabel, dst)
}
