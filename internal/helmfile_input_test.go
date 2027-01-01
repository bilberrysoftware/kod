/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsHelmfileInputTopLevelCollections(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    bool
	}{
		{
			name:    "releases root",
			content: "releases:\n  - name: app\n    chart: ./chart\n",
			want:    true,
		},
		{
			name:    "helmfiles root",
			content: "helmfiles:\n  - path: apps/app/helmfile.yaml\n",
			want:    true,
		},
		{
			name:    "bases root",
			content: "bases:\n  - environments.yaml.gotmpl\n",
			want:    true,
		},
		{
			name:    "templates root",
			content: "templates:\n  default:\n    namespace: default-ns\n",
			want:    true,
		},
		{
			name:    "defaultInherit root",
			content: "defaultInherit: default\n",
			want:    true,
		},
		{
			name:    "plain values yaml",
			content: "image:\n  repository: example/app\n",
			want:    false,
		},
		{
			name:    "invalid yaml",
			content: "releases: [",
			want:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "helmfile.yaml")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := IsHelmfileInput(path); got != tc.want {
				t.Fatalf("IsHelmfileInput(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestIsHelmfileInputNonYAMLAndMissing(t *testing.T) {
	dir := t.TempDir()
	if IsHelmfileInput(filepath.Join(dir, "missing.yaml")) {
		t.Fatal("missing file must not be a Helmfile input")
	}
	txt := filepath.Join(dir, "helmfile.txt")
	if err := os.WriteFile(txt, []byte("releases:\n  - name: app\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if IsHelmfileInput(txt) {
		t.Fatal("non-YAML extension must not be a Helmfile input")
	}
}
