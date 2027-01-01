//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPackageToolsRealDownloads(t *testing.T) {
	requireOpenSSL(t)
	platform := os.Getenv("KOD_TOOLS_INTEGRATION_PLATFORM")
	if platform == "" {
		platform = "linux-amd64"
	}
	parts := strings.Split(platform, "-")
	if len(parts) != 2 {
		t.Fatalf("invalid KOD_TOOLS_INTEGRATION_PLATFORM %q", platform)
	}
	osName, archName, err := NormalizeToolsPlatform(parts[0], parts[1])
	if err != nil {
		t.Fatal(err)
	}

	fixtureDir := t.TempDir()
	lookup := map[string]string{}
	for _, name := range []string{"skopeo", "kod"} {
		p := filepath.Join(fixtureDir, name)
		writeTestToolsFile(t, p, []byte("#!/bin/sh\necho "+name+"\n"), 0o755)
		lookup[name] = p
	}
	self := filepath.Join(fixtureDir, "self-kod")
	writeTestToolsFile(t, self, []byte("#!/bin/sh\necho self-kod\n"), 0o755)

	outPath := filepath.Join(t.TempDir(), "kod-tools-"+osName+"-"+archName+".tar.xz")
	result, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS:             osName,
		Arch:           archName,
		KodVersion:     "v0.4.0",
		Output:         outPath,
		VersionProbe:   func(_ string, name string) string { return name + "-integration" },
		ValidateBinary: allowTestToolsBinary,
		SelfExecutable: func() (string, error) {
			return self, nil
		},
		LookPath: func(name string) (string, error) {
			if p, ok := lookup[name]; ok {
				return p, nil
			}
			return "", os.ErrNotExist
		},
	})
	if err != nil {
		t.Fatalf("real PackageTools(%s) failed: %v", platform, err)
	}
	t.Logf("platform=%s root=%s output=%s", platform, result.RootName, filepath.Base(result.OutputPath))
	byName := map[string]string{}
	for _, tool := range result.Manifest.Tools {
		byName[tool.Name] = tool.Source
		t.Logf("tool=%s version=%s source=%s checksumVerified=%v sourceChecksum=%s sha256=%s licence=%s", tool.Name, tool.Version, tool.Source, tool.ChecksumVerified, tool.SourceChecksum, tool.SHA256, tool.Licence)
		switch tool.Name {
		case "helm", "helmfile", "kubectl", "oras":
			if tool.Source != "download" || !tool.ChecksumVerified || tool.SourceChecksum == "" || tool.SourceURL == "" {
				t.Fatalf("unexpected real download metadata for %s: %#v", tool.Name, tool)
			}
			if tool.Version != toolsKnownVersions[tool.Name] {
				t.Fatalf("version for %s = %q, want %q", tool.Name, tool.Version, toolsKnownVersions[tool.Name])
			}
			if len(tool.LicenceFiles) == 0 {
				t.Fatalf("no licence files recorded for %s", tool.Name)
			}
		}
	}
	if byName["skopeo"] != "local" {
		t.Fatalf("skopeo source = %q, want local", byName["skopeo"])
	}
	if _, err := VerifyToolsArchive(outPath, os.Getenv("KOD_TRUST_ANCHOR_FILE")); err != nil {
		t.Fatalf("real PackageTools integrity verification failed: %v", err)
	}
	if _, err := os.Stat(outPath + ".sha256"); err != nil {
		t.Fatalf("real tools outer .sha256 missing: %v", err)
	}

	unpacked, err := UnpackTools(outPath, t.TempDir())
	if err != nil {
		t.Fatalf("real UnpackTools failed: %v", err)
	}
	manifest, err := validateToolsRoot(unpacked)
	if err != nil || manifest == nil || len(manifest.Tools) != 6 {
		t.Fatalf("real unpacked manifest invalid: %v %#v", err, manifest)
	}
	if out, err := exec.Command("sh", "-n", filepath.Join(unpacked, toolsInstallName)).CombinedOutput(); err != nil {
		t.Fatalf("real install.sh syntax check failed: %v %s", err, out)
	}
	if osName == runtime.GOOS && archName == runtime.GOARCH {
		checks := []struct {
			name string
			args []string
			want string
		}{
			{"helm", []string{"version", "--short"}, strings.TrimPrefix(toolsKnownVersions["helm"], "v")},
			{"helmfile", []string{"--version"}, strings.TrimPrefix(toolsKnownVersions["helmfile"], "v")},
			{"kubectl", []string{"version", "--client"}, strings.TrimPrefix(toolsKnownVersions["kubectl"], "v")},
			{"oras", []string{"version"}, strings.TrimPrefix(toolsKnownVersions["oras"], "v")},
		}
		for _, check := range checks {
			output, err := exec.Command(filepath.Join(unpacked, toolsBinDir, check.name), check.args...).CombinedOutput()
			if err != nil {
				t.Fatalf("real extracted %s failed to run: %v %s", check.name, err, output)
			}
			if !strings.Contains(string(output), check.want) {
				t.Fatalf("real extracted %s version output %q does not contain %q", check.name, output, check.want)
			}
		}
	}
}
