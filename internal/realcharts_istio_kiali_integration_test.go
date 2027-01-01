//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"path/filepath"
	"testing"

	"kod/types"
)

type s03RealChartCase struct {
	name          string
	valuesFile    string
	wantImages    []types.ContainerImage
	wantHints     int
	wantSecretFmt string
}

var s03RealChartSources = map[string]realChartSource{
	"istio-base": {
		kind:     "repo",
		chart:    "base",
		location: "https://blob.istio.io/istio-release/charts",
		version:  "1.32.2",
		filename: "base-1.32.2.tgz",
		sha256:   "0f03833c6bc321914a79f65a252f55c73b8e7ed8989d785bed863f9634a14a90",
	},
	"istiod": {
		kind:     "repo",
		chart:    "istiod",
		location: "https://blob.istio.io/istio-release/charts",
		version:  "1.32.2",
		filename: "istiod-1.32.2.tgz",
		sha256:   "a9dac4cecc539a40783b896ddca99f91de4293215a18ecab29aa09c64381c3c5",
	},
	"istio-gateway": {
		kind:     "repo",
		chart:    "gateway",
		location: "https://blob.istio.io/istio-release/charts",
		version:  "1.32.2",
		filename: "gateway-1.32.2.tgz",
		sha256:   "8106b253bd19d5d247f84801fc04a32602a453aad234e50951955fcf0cdb4c88",
	},
	"kiali-server": {
		kind:     "repo",
		chart:    "kiali-server",
		location: "https://kiali.org/helm-charts",
		version:  "2.36.1",
		filename: "kiali-server-2.36.1.tgz",
		sha256:   "7ded538a2e0eb45750e49af111ac30bc8b519817f26b5c59c07f379c75587e16",
	},
}

func TestIstioKialiRealChartContainerDetectionIntegration(t *testing.T) {
	cases := []s03RealChartCase{
		{
			name:          "istio-base",
			valuesFile:    filepath.Join("..", "chartfiles", "istio", "base-values.yaml"),
			wantImages:    nil,
			wantHints:     0,
			wantSecretFmt: types.SecretArrayFormatStrings,
		},
		{
			name:       "istiod",
			valuesFile: filepath.Join("..", "chartfiles", "istio", "istiod-values.yaml"),
			wantImages: []types.ContainerImage{
				img("docker.io", "istio/pilot", "1.32.2"),
				img("docker.io", "istio/proxyv2", "1.32.2"),
			},
			wantHints:     3,
			wantSecretFmt: types.SecretArrayFormatStrings,
		},
		{
			name:       "istio-gateway",
			valuesFile: filepath.Join("..", "chartfiles", "istio", "egress-gateway-values.yaml"),
			wantImages: []types.ContainerImage{
				img("docker.io", "istio/proxyv2", "1.32.2"),
			},
			wantHints: 1,
		},
		{
			name:       "kiali-server",
			valuesFile: filepath.Join("..", "chartfiles", "kiali", "values.yaml"),
			wantImages: []types.ContainerImage{
				img("quay.io", "kiali/kiali", "v2.36.1"),
			},
			wantHints:     1,
			wantSecretFmt: types.SecretArrayFormatStrings,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			source, ok := s03RealChartSources[tc.name]
			if !ok {
				t.Fatalf("missing real chart source for %s", tc.name)
			}
			downloadDir := t.TempDir()
			archivePath, ok := downloadRealChart(t, source, downloadDir)
			if !ok {
				t.Skipf("skipping real chart %s because the archive is unavailable", tc.name)
			}
			extractDir := t.TempDir()
			chartFolder := extractRealChartArchive(t, archivePath, extractDir)
			valuesFile, err := filepath.Abs(tc.valuesFile)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", t.TempDir())
			result := types.HelmChartProcessingResult{}
			if _, _, err := ProcessChartFolderWithDetectionValues(nil, []string{valuesFile}, nil, "", true, chartFolder, true, &result); err != nil {
				t.Fatalf("failed to process real chart %s: %v", tc.name, err)
			}
			containerList := types.ContainerImageList{}
			PopulateContainerList(&containerList, &result)
			assertImageSetEqual(t, containerList.Containers, tc.wantImages, "real chart aggregate containers for "+tc.name)
			if len(result.HintsFile.Images) != tc.wantHints {
				t.Fatalf("real chart hints count for %s changed: got %d, want %d (%#v)", tc.name, len(result.HintsFile.Images), tc.wantHints, result.HintsFile.Images)
			}
			if tc.wantSecretFmt != "" {
				found := false
				for _, hint := range result.HintsFile.ImagePullSecrets {
					if hint.SecretArrayPath == "global.imagePullSecrets" && hint.SecretArrayFormat == tc.wantSecretFmt {
						found = true
					}
					if hint.SecretArrayPath == "deployment.image_pull_secrets" && hint.SecretArrayFormat == tc.wantSecretFmt {
						found = true
					}
				}
				if !found {
					t.Fatalf("real chart %s did not infer %q pull-secret format: %#v", tc.name, tc.wantSecretFmt, result.HintsFile.ImagePullSecrets)
				}
			}
		})
	}
}
