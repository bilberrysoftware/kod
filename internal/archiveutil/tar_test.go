/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package archiveutil

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateValidateExtractRoundTrip(t *testing.T) {
	for _, format := range []string{"tar.xz", "tar.gz", "tar"} {
		t.Run(format, func(t *testing.T) {
			root := t.TempDir()
			stageParent := filepath.Join(root, "stage")
			rootName := "kod-demo-1.0.0"
			rootDir := filepath.Join(stageParent, rootName)
			if err := os.MkdirAll(filepath.Join(rootDir, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(rootDir, "install.sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(rootDir, "bin", "tool"), []byte("tool\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			archivePath := filepath.Join(root, "demo."+format)
			if err := Create(context.Background(), archivePath, stageParent, rootName, format); err != nil {
				t.Fatalf("Create(%s) failed: %v", format, err)
			}
			entries, err := Validate(context.Background(), archivePath)
			if err != nil {
				t.Fatalf("Validate(%s) failed: %v", format, err)
			}
			if len(entries) != 4 {
				t.Fatalf("entries = %#v", entries)
			}
			dest := filepath.Join(root, "out")
			if _, err := ExtractValidated(context.Background(), archivePath, dest); err != nil {
				t.Fatalf("ExtractValidated(%s) failed: %v", format, err)
			}
			if err := NormaliseExtractedTree(dest); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dest, rootName, "bin", "tool"))
			if err != nil || string(data) != "tool\n" {
				t.Fatalf("extracted tool = %q, %v", data, err)
			}
		})
	}
}

func makeTarFile(t *testing.T, headers []tar.Header, contents map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, header := range headers {
		if header.Typeflag == tar.TypeReg || header.Typeflag == 0 {
			data := contents[header.Name]
			header.Size = int64(len(data))
			if err := tw.WriteHeader(&header); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(data); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := tw.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "malicious.tar")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidateRejectsUnsafeEntries(t *testing.T) {
	cases := []struct {
		name    string
		headers []tar.Header
	}{
		{"traversal", []tar.Header{{Name: "../evil", Typeflag: tar.TypeReg, Mode: 0o644}}},
		{"absolute", []tar.Header{{Name: "/evil", Typeflag: tar.TypeReg, Mode: 0o644}}},
		{"symlink", []tar.Header{{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "target"}}},
		{"hardlink", []tar.Header{{Name: "link", Typeflag: tar.TypeLink, Linkname: "target"}}},
		{"device", []tar.Header{{Name: "dev", Typeflag: tar.TypeChar, Mode: 0o644}}},
		{"world-writable", []tar.Header{{Name: "file", Typeflag: tar.TypeReg, Mode: 0o666}}},
		{"setuid", []tar.Header{{Name: "file", Typeflag: tar.TypeReg, Mode: 0o4755}}},
		{"duplicate", []tar.Header{
			{Name: "a", Typeflag: tar.TypeReg, Mode: 0o644},
			{Name: "a", Typeflag: tar.TypeReg, Mode: 0o644},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := makeTarFile(t, tc.headers, map[string][]byte{"../evil": []byte("x"), "/evil": []byte("x"), "file": []byte("x"), "a": []byte("x")})
			if _, err := Validate(context.Background(), path); err == nil {
				t.Fatalf("unsafe archive %s accepted", tc.name)
			}
			dest := t.TempDir()
			if _, err := ExtractValidated(context.Background(), path, dest); err == nil {
				t.Fatalf("unsafe archive %s extracted", tc.name)
			}
		})
	}
}

func TestValidateAcceptsDirectoryAndRegularEntries(t *testing.T) {
	path := makeTarFile(t, []tar.Header{
		{Name: "root/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "root/file", Typeflag: tar.TypeReg, Mode: 0o644},
	}, map[string][]byte{"root/file": []byte("ok")})
	entries, err := Validate(context.Background(), path)
	if err != nil {
		t.Fatalf("valid archive rejected: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestFixedMtimeUsesSourceDateEpoch(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	if got := FixedMtime().Format("2006-01-02T15:04:05Z"); got != "2023-11-14T22:13:20Z" {
		t.Fatalf("FixedMtime = %q", got)
	}
	t.Setenv("SOURCE_DATE_EPOCH", "invalid")
	if got := FixedMtime().Format("2006-01-02T15:04:05Z"); got != "2026-01-01T00:00:00Z" {
		t.Fatalf("FixedMtime fallback = %q", got)
	}
}

func TestCreateRejectsUnsupportedFormat(t *testing.T) {
	err := Create(context.Background(), filepath.Join(t.TempDir(), "out.zip"), t.TempDir(), "root", "zip")
	if err == nil || !strings.Contains(err.Error(), "unsupported archive format") {
		t.Fatalf("unsupported format error = %v", err)
	}
}

func TestCreateHandlesMetacharacterPathsWithoutShell(t *testing.T) {
	root := t.TempDir()
	stageParent := filepath.Join(root, "stage dir; with space")
	rootName := "kod-app-demo-1.0.0"
	rootDir := filepath.Join(stageParent, rootName)
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "file $(touch pwned) ;.txt"), []byte("safe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, "archive; $(touch pwned).tar.xz")
	if err := Create(context.Background(), archivePath, stageParent, rootName, "tar.xz"); err != nil {
		t.Fatalf("Create with metacharacter path failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "pwned")); !os.IsNotExist(err) {
		t.Fatal("shell injection side effect detected")
	}
	if _, err := Validate(context.Background(), archivePath); err != nil {
		t.Fatalf("Validate with metacharacter path failed: %v", err)
	}
	dest := filepath.Join(root, "out")
	if _, err := ExtractValidated(context.Background(), archivePath, dest); err != nil {
		t.Fatalf("Extract with metacharacter path failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "pwned")); !os.IsNotExist(err) {
		t.Fatal("shell injection side effect detected during extraction")
	}
}

func TestTarCapabilityFailureIsClear(t *testing.T) {
	t.Run("missing tar", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		err := Create(context.Background(), filepath.Join(t.TempDir(), "out.tar.xz"), t.TempDir(), "root", "tar.xz")
		if err == nil || !strings.Contains(err.Error(), "Unix tar with xz/gzip support is required") {
			t.Fatalf("missing tar error = %v", err)
		}
	})
	t.Run("unsupported fake tar", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "tar"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		_, err := Validate(context.Background(), filepath.Join(t.TempDir(), "missing.tar.xz"))
		if err == nil || !strings.Contains(err.Error(), "does not support xz archive creation") || !strings.Contains(err.Error(), "GNU tar or macOS bsdtar") {
			t.Fatalf("unsupported tar error = %v", err)
		}
	})
}
