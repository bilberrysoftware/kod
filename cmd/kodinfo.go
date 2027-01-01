/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kod/internal"
)

// resolvedChartKodinfo is a chart-type .kodinfo referenced by a Helmfile .kodinfo.
type resolvedChartKodinfo struct {
	Name       string
	Version    string
	Digest     string
	HintPaths  []string
	ValuePaths []string
	Doc        *internal.Kodinfo
}

// kodinfoPackageOptions holds the package inputs resolved from a .kodinfo.
type kodinfoPackageOptions struct {
	ChartPath             string
	ChartRegistry         string
	ChartVersion          string
	ChartDigest           string
	ValuesFiles           []string
	ExtraHintFiles        []string
	IsHelmfile            bool
	HelmfilePath          string
	HelmfileChartKodinfos []resolvedChartKodinfo
	CleanupPaths          []string
}

func isKodinfoPackageInput(input string) bool {
	return internal.IsKodinfoInput(input)
}

// resolveKodinfoPackageInput loads a .kodinfo and converts it into the inputs
// used by the existing package chart and Helmfile flows. CLI -f values are
// appended after kodinfo values so they take precedence.
func resolveKodinfoPackageInput(input string, cliValues []string) (*kodinfoPackageOptions, error) {
	return resolveKodinfoPackageInputWithRegistryConfig(input, cliValues, "")
}

func resolveKodinfoPackageInputWithRegistryConfig(input string, cliValues []string, registryConfig string) (*kodinfoPackageOptions, error) {
	loaded, err := internal.LoadKodinfoInputWithOptions(input, internal.KodinfoLoadOptions{RegistryConfig: registryConfig})
	if err != nil {
		return nil, err
	}
	opts := &kodinfoPackageOptions{CleanupPaths: append([]string(nil), loaded.TempDirs...)}
	if loaded.Doc.Chart != nil {
		chart := loaded.Doc.Chart
		opts.ValuesFiles = append(append([]string{}, loaded.ValuePaths...), cliValues...)
		opts.ExtraHintFiles = loaded.HintPaths
		opts.ChartDigest = chart.Digest
		opts.ChartVersion = chart.Version
		if strings.TrimSpace(chart.Repository) != "" {
			opts.ChartRegistry = chart.Repository
			opts.ChartPath = chart.Name
			return opts, nil
		}
		opts.ChartPath = loaded.ChartPath
		info, statErr := os.Stat(opts.ChartPath)
		if statErr != nil {
			return nil, fmt.Errorf("chart.path could not be read: %w", statErr)
		}
		if chart.Digest != "" {
			if info.IsDir() {
				return nil, fmt.Errorf("chart.digest cannot be verified for local unpacked chart folder %q; use a .tgz chart archive", chart.Path)
			}
			if err := internal.VerifyKodinfoChartDigest(opts.ChartPath, chart.Digest); err != nil {
				return nil, err
			}
		}
		return opts, nil
	}
	// Helmfile package.
	opts.IsHelmfile = true
	opts.HelmfilePath = loaded.HelmfilePath
	opts.ValuesFiles = append(append([]string{}, loaded.ValuePaths...), cliValues...)
	for idx, child := range loaded.ChartKodinfos {
		if child.Doc == nil || child.Doc.Chart == nil {
			return nil, fmt.Errorf("helmfile.chartKodinfos[%d] must be a chart-type kodinfo", idx)
		}
		chart := child.Doc.Chart
		if strings.TrimSpace(chart.Name) == "" || strings.TrimSpace(chart.Version) == "" {
			return nil, fmt.Errorf("helmfile.chartKodinfos[%d] must declare chart.name and chart.version", idx)
		}
		opts.HelmfileChartKodinfos = append(opts.HelmfileChartKodinfos, resolvedChartKodinfo{
			Name:       chart.Name,
			Version:    chart.Version,
			Digest:     chart.Digest,
			HintPaths:  child.HintPaths,
			ValuePaths: child.ValuePaths,
			Doc:        child.Doc,
		})
	}
	return opts, nil
}

// helmPullArchiveAndVerifyChart pulls a chart archive with helm, verifies its
// SHA-256 digest against expectedDigest, then extracts it into destDir and
// returns the extracted chart folder.
func helmPullArchiveAndVerifyChart(ref, version, destDir, expectedDigest string) (string, error) {
	archiveDir := destDir + ".archive"
	if err := os.RemoveAll(archiveDir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return "", err
	}
	args := []string{"pull", ref}
	if strings.TrimSpace(version) != "" {
		args = append(args, "--version", version)
	}
	args = append(args, "--destination", archiveDir)
	pullCmd := exec.Command("helm", args...)
	internal.ConfigureCommand(pullCmd)
	fmt.Println("Executing", pullCmd.String())
	output, err := pullCmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("helm pull failed for digest verification: %v: %s", err, strings.TrimSpace(string(output)))
	}
	entries, err := os.ReadDir(archiveDir)
	if err != nil {
		return "", err
	}
	archivePath := ""
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		lower := strings.ToLower(entry.Name())
		if strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar.gz") {
			archivePath = filepath.Join(archiveDir, entry.Name())
			break
		}
	}
	if archivePath == "" {
		return "", fmt.Errorf("helm pull did not produce a chart archive in %s", archiveDir)
	}
	if err := internal.VerifyKodinfoChartDigest(archivePath, expectedDigest); err != nil {
		return "", err
	}
	if err := os.RemoveAll(destDir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	extracted, err := internal.ExtractTarArchive(context.Background(), archivePath, destDir)
	if err != nil {
		return "", fmt.Errorf("extracting verified chart archive: %w", err)
	}
	subfolder, err := internal.GetFirstSubfolder(context.Background(), extracted)
	if err != nil {
		return "", fmt.Errorf("finding extracted chart folder: %w", err)
	}
	return filepath.Join(extracted, subfolder), nil
}

// verifyHelmfileChartKodinfoDigest verifies a chartKodinfo digest against chart
// archive bytes where available and rejects unpacked local chart folders.
func verifyHelmfileChartKodinfoDigest(helmfileDir, chartRef, expectedDigest string) error {
	if strings.TrimSpace(expectedDigest) == "" {
		return nil
	}
	ref := strings.TrimSpace(chartRef)
	if ref == "" {
		return fmt.Errorf("chart.digest cannot be verified for an empty Helmfile chart reference")
	}
	if strings.Contains(ref, "://") {
		return fmt.Errorf("chart.digest cannot be verified for remote Helmfile chart %q; use a local chart archive", chartRef)
	}
	path := ref
	if !filepath.IsAbs(path) {
		path = filepath.Join(helmfileDir, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("chart.digest cannot be verified for Helmfile chart %q: %w", chartRef, err)
	}
	if info.IsDir() {
		return fmt.Errorf("chart.digest cannot be verified for unpacked local chart folder %q", chartRef)
	}
	lower := strings.ToLower(path)
	if !strings.HasSuffix(lower, ".tgz") && !strings.HasSuffix(lower, ".tar.gz") {
		return fmt.Errorf("chart.digest cannot be verified for Helmfile chart %q: not a chart archive", chartRef)
	}
	return internal.VerifyKodinfoChartDigest(path, expectedDigest)
}

// materialiseChartKodinfoValues copies chartKodinfo values files into the
// Helmfile package and returns package-relative and source absolute paths.
func materialiseChartKodinfoValues(tempPath, chartKey string, valuePaths []string) ([]string, []string, error) {
	if len(valuePaths) == 0 {
		return nil, nil, nil
	}
	valuesDir := filepath.Join(tempPath, "helmfile", "kodinfo-values", chartKey)
	if err := os.MkdirAll(valuesDir, 0o755); err != nil {
		return nil, nil, err
	}
	relValues := make([]string, 0, len(valuePaths))
	absValues := make([]string, 0, len(valuePaths))
	for idx, src := range valuePaths {
		data, err := os.ReadFile(src)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read chartKodinfo values file %q: %w", src, err)
		}
		relName := fmt.Sprintf("%02d-values.yaml", idx+1)
		if err := os.WriteFile(filepath.Join(valuesDir, relName), data, 0o644); err != nil {
			return nil, nil, err
		}
		relValues = append(relValues, filepath.ToSlash(filepath.Join("helmfile", "kodinfo-values", chartKey, relName)))
		absValues = append(absValues, src)
	}
	return relValues, absValues, nil
}
