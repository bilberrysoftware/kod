/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"encoding/json"

	"kod/types"
)

// DeduplicateContainerImageHints removes exact duplicate hints while preserving first-seen order.
func DeduplicateContainerImageHints(hints []types.ContainerImageHint) []types.ContainerImageHint {
	deduplicated := make([]types.ContainerImageHint, 0, len(hints))
	seen := make(map[string]struct{}, len(hints))
	for _, hint := range hints {
		encoded, err := json.Marshal(hint)
		if err != nil {
			continue
		}
		key := string(encoded)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		deduplicated = append(deduplicated, hint)
	}
	return deduplicated
}
