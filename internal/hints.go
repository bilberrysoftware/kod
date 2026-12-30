/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import "kod/types"

// DeduplicateContainerImageHints removes exact duplicate hints while preserving first-seen order.
func DeduplicateContainerImageHints(hints []types.ContainerImageHint) []types.ContainerImageHint {
	deduplicated := make([]types.ContainerImageHint, 0, len(hints))
	seen := make(map[types.ContainerImageHint]struct{}, len(hints))
	for _, hint := range hints {
		if _, exists := seen[hint]; exists {
			continue
		}
		seen[hint] = struct{}{}
		deduplicated = append(deduplicated, hint)
	}
	return deduplicated
}
