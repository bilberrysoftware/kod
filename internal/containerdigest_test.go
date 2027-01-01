/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"strings"
	"testing"
)

func TestValidateContainerDigestConflict(t *testing.T) {
	sourceDigest := "sha256:" + strings.Repeat("a", 64)
	destinationDigest := "sha256:" + strings.Repeat("b", 64)
	cases := []struct {
		name              string
		sourceRef         string
		destinationRef    string
		sourceDigest      string
		destinationDigest string
		wantErr           string
	}{
		{
			name:              "different digests rejected",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      sourceDigest,
			destinationDigest: destinationDigest,
			wantErr:           "refusing to overwrite",
		},
		{
			name:              "different digests both reported",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      sourceDigest,
			destinationDigest: destinationDigest,
			wantErr:           sourceDigest,
		},
		{
			name:              "destination digest reported",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      sourceDigest,
			destinationDigest: destinationDigest,
			wantErr:           destinationDigest,
		},
		{
			name:              "identical digests allowed",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      sourceDigest,
			destinationDigest: sourceDigest,
		},
		{
			name:              "identical digests case-insensitive and trimmed",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      " " + strings.ToUpper(sourceDigest) + " ",
			destinationDigest: sourceDigest,
		},
		{
			name:              "missing source digest skipped",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      "",
			destinationDigest: destinationDigest,
		},
		{
			name:              "missing destination digest skipped",
			sourceRef:         "docker.io/example/app:1.0.0",
			destinationRef:    "registry.example/kod/containers/docker.io/example/app:1.0.0",
			sourceDigest:      sourceDigest,
			destinationDigest: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateContainerDigestConflict(tc.sourceRef, tc.destinationRef, tc.sourceDigest, tc.destinationDigest)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.sourceRef) || !strings.Contains(err.Error(), tc.destinationRef) {
				t.Fatalf("error must name both references: %v", err)
			}
		})
	}
}
