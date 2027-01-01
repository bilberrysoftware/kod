/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"kod/internal"
	"kod/types"
)

var helmPushDigestPattern = regexp.MustCompile(`(?mi)^Digest:\s*(sha256:[0-9a-f]{64})\s*$`)

// chartOCIUnsupportedError marks tooling or target-registry capability gaps
// where populate may fall back to bundled charts (unless --no-docker-fallback).
type chartOCIUnsupportedError struct {
	cause error
}

func (e *chartOCIUnsupportedError) Error() string {
	if e == nil || e.cause == nil {
		return "OCI Helm chart storage is unavailable"
	}
	return e.cause.Error()
}

func (e *chartOCIUnsupportedError) Unwrap() error { return e.cause }

func newChartOCIUnsupported(format string, args ...interface{}) error {
	return &chartOCIUnsupportedError{cause: fmt.Errorf(format, args...)}
}

// IsChartOCIUnsupported reports whether an error represents missing OCI Helm
// chart tooling or registry capability rather than an auth, network, digest or
// validation failure.
func IsChartOCIUnsupported(err error) bool {
	var target *chartOCIUnsupportedError
	return errors.As(err, &target)
}

func helmOutputLooksUnsupported(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range []string{
		"unsupported media type",
		"unsupported mediatype",
		"unsupported artifact",
		"unsupported",
		"not supported",
		"manifest invalid",
		"manifest_invalid",
		"artifact type",
		"artifacttype",
		"405 method not allowed",
		"501 not implemented",
		"404 not found",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func runHelmLogged(args ...string) (string, error) {
	helmExec := exec.Command("helm", args...)
	var output internal.SaveOutput
	output.NoEchoToStdOut = true
	helmExec.Stdout = &output
	helmExec.Stderr = &output
	internal.ConfigureCommand(helmExec)
	err := helmExec.Run()
	return output.String(), err
}

// chartArchiveContentDigest returns a stable digest of chart file paths and
// contents inside a Helm .tgz archive, ignoring the top-level chart directory
// and archive metadata.
func chartArchiveContentDigest(archivePath string) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return "", fmt.Errorf("invalid chart archive %q: %w", archivePath, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	entries := map[string][]byte{}
	var names []string
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return "", fmt.Errorf("invalid chart archive %q: %w", archivePath, nextErr)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return "", fmt.Errorf("chart archive %q contains unsupported entry %q", archivePath, header.Name)
		}
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(header.Name)), "./")
		parts := strings.SplitN(clean, "/", 2)
		if len(parts) != 2 || parts[1] == "" {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(tr, header.Size+1))
		if readErr != nil {
			return "", readErr
		}
		if int64(len(data)) != header.Size {
			return "", fmt.Errorf("chart archive entry %q is truncated", header.Name)
		}
		if _, exists := entries[parts[1]]; !exists {
			names = append(names, parts[1])
		}
		entries[parts[1]] = data
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(entries[name])
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func chartArchiveSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func chartDirForPackage(tmpFolder string, pkg *types.Package, key, name, version string) string {
	if pkg.Helmfile != nil {
		return filepath.Join(tmpFolder, "charts", key)
	}
	return filepath.Join(tmpFolder, "charts", name+"-"+version)
}

func uploadOneChartToOCI(tmpFolder string, pkg *types.Package, key, name, version, registryHost, helmProject, workDir string) (types.KodOCiChart, error) {
	chartDir := chartDirForPackage(tmpFolder, pkg, key, name, version)
	chartInfo, err := os.Stat(chartDir)
	if err != nil || !chartInfo.IsDir() {
		return types.KodOCiChart{}, fmt.Errorf("packaged chart directory %q is missing", chartDir)
	}
	if _, err := os.Stat(filepath.Join(chartDir, "Chart.yaml")); err != nil {
		return types.KodOCiChart{}, fmt.Errorf("packaged chart directory %q has no Chart.yaml", chartDir)
	}
	packageDir := filepath.Join(workDir, "chart-"+key)
	if err := os.RemoveAll(packageDir); err != nil {
		return types.KodOCiChart{}, err
	}
	if err := os.MkdirAll(packageDir, 0o755); err != nil {
		return types.KodOCiChart{}, err
	}
	output, packageErr := runHelmLogged("package", chartDir, "--destination", packageDir)
	if packageErr != nil {
		if helmOutputLooksUnsupported(output) {
			return types.KodOCiChart{}, newChartOCIUnsupported("helm package failed for chart %q: %v: %s", name, packageErr, strings.TrimSpace(output))
		}
		return types.KodOCiChart{}, fmt.Errorf("helm package failed for chart %q: %v: %s", name, packageErr, strings.TrimSpace(output))
	}
	archivePath := filepath.Join(packageDir, name+"-"+version+".tgz")
	archiveStat, statErr := os.Stat(archivePath)
	if statErr != nil || !archiveStat.Mode().IsRegular() {
		// A helm binary that exits successfully without producing the expected
		// archive cannot store charts; treat this as a capability fallback.
		return types.KodOCiChart{}, newChartOCIUnsupported("helm package did not produce chart archive %q for chart %q", archivePath, name)
	}
	archiveSHA, err := chartArchiveSHA256(archivePath)
	if err != nil {
		return types.KodOCiChart{}, err
	}
	localContentDigest, err := chartArchiveContentDigest(archivePath)
	if err != nil {
		return types.KodOCiChart{}, err
	}

	refBase := fmt.Sprintf("oci://%s/%s/%s", registryHost, helmProject, name)
	// Check for an existing target chart tag and only reuse it when the chart
	// content is identical; never silently overwrite different content.
	existingDir := filepath.Join(workDir, "existing-"+key)
	if err := os.RemoveAll(existingDir); err != nil {
		return types.KodOCiChart{}, err
	}
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		return types.KodOCiChart{}, err
	}
	pullOutput, pullErr := runHelmLogged("pull", refBase, "--version", version, "--destination", existingDir)
	if pullErr == nil {
		existingPath := filepath.Join(existingDir, name+"-"+version+".tgz")
		if existingStat, err := os.Stat(existingPath); err == nil && existingStat.Mode().IsRegular() {
			existingDigest, digestErr := chartArchiveContentDigest(existingPath)
			if digestErr != nil {
				return types.KodOCiChart{}, fmt.Errorf("existing target chart %s version %s could not be inspected: %w", name, version, digestErr)
			}
			if existingDigest != localContentDigest {
				return types.KodOCiChart{}, fmt.Errorf("chart %s version %s already exists at %s with different content; refusing to overwrite", name, version, refBase)
			}
			return types.KodOCiChart{Key: key, Name: name, Version: version, Ref: refBase, ArchiveSHA256: archiveSHA}, nil
		}
	} else if helmOutputLooksUnsupported(pullOutput) && !strings.Contains(strings.ToLower(pullOutput), "not found") {
		return types.KodOCiChart{}, newChartOCIUnsupported("target registry rejected Helm chart lookup for %s: %v: %s", refBase, pullErr, strings.TrimSpace(pullOutput))
	}

	pushOutput, pushErr := runHelmLogged("push", archivePath, fmt.Sprintf("oci://%s/%s", registryHost, helmProject))
	if pushErr != nil {
		if helmOutputLooksUnsupported(pushOutput) {
			return types.KodOCiChart{}, newChartOCIUnsupported("target registry does not support OCI Helm chart artefacts for %s: %v: %s", refBase, pushErr, strings.TrimSpace(pushOutput))
		}
		return types.KodOCiChart{}, fmt.Errorf("helm push failed for chart %q: %v: %s", name, pushErr, strings.TrimSpace(pushOutput))
	}
	manifestDigest := ""
	if match := helmPushDigestPattern.FindStringSubmatch(pushOutput); len(match) == 2 {
		manifestDigest = strings.ToLower(match[1])
	}
	return types.KodOCiChart{Key: key, Name: name, Version: version, Ref: refBase, ManifestDigest: manifestDigest, ArchiveSHA256: archiveSHA}, nil
}

// uploadPackageChartsToOCI stores every unique packaged Helm chart in the
// target OCI repository and returns the optional kod-oci-charts metadata.
func uploadPackageChartsToOCI(tmpFolder string, pkg *types.Package, registryHost, helmProject string) (*types.KodOCiCharts, error) {
	if _, err := exec.LookPath("helm"); err != nil {
		return nil, newChartOCIUnsupported("helm CLI is not available on PATH; cannot store Helm charts in the OCI target registry")
	}
	if strings.TrimSpace(helmProject) == "" {
		return nil, fmt.Errorf("Helm chart OCI project path is empty")
	}
	workDir, err := os.MkdirTemp("", "kod-oci-charts-*")
	if err != nil {
		return nil, fmt.Errorf("creating chart OCI staging directory: %w", err)
	}
	defer os.RemoveAll(workDir)

	var entries []types.KodOCiChart
	if pkg.Helmfile != nil {
		for _, chart := range pkg.Helmfile.Charts {
			entry, uploadErr := uploadOneChartToOCI(tmpFolder, pkg, chart.Key, strings.TrimSpace(chart.Name), strings.TrimSpace(chart.Version), registryHost, helmProject, workDir)
			if uploadErr != nil {
				return nil, uploadErr
			}
			entries = append(entries, entry)
		}
	} else if pkg.Type == "helm" {
		key := internal.SingleChartKey(pkg)
		entry, uploadErr := uploadOneChartToOCI(tmpFolder, pkg, key, strings.TrimSpace(pkg.Name), strings.TrimSpace(pkg.Version), registryHost, helmProject, workDir)
		if uploadErr != nil {
			return nil, uploadErr
		}
		entries = append(entries, entry)
	} else {
		return nil, fmt.Errorf("package type %q does not contain Helm charts", pkg.Type)
	}
	doc := &types.KodOCiCharts{
		Format:        types.KodOCiChartsFormat,
		FormatVersion: types.KodOCiChartsFormatVersion,
		Registry: types.KodOCiChartsRegistry{
			Host:        registryHost,
			HelmProject: helmProject,
		},
		Charts: entries,
	}
	if err := internal.ValidateKodOCiCharts(doc, pkg); err != nil {
		return nil, err
	}
	return doc, nil
}
