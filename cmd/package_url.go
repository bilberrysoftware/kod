/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// isRemoteChartArchiveURL reports whether value is a direct HTTPS chart
// archive URL (for example a GitHub release .tgz). Credentials, fragments and
// other schemes are rejected.
func isRemoteChartArchiveURL(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	lowerPath := strings.ToLower(parsed.Path)
	return strings.HasSuffix(lowerPath, ".tgz") || strings.HasSuffix(lowerPath, ".tar.gz")
}

func downloadRemoteChartArchive(ctx context.Context, rawURL string) (string, error) {
	return downloadRemoteChartArchiveWithClient(ctx, rawURL, &http.Client{Timeout: 5 * time.Minute})
}

func downloadRemoteChartArchiveWithClient(ctx context.Context, rawURL string, client *http.Client) (string, error) {
	if !isRemoteChartArchiveURL(rawURL) {
		return "", fmt.Errorf("remote chart archive must be an https:// URL ending in .tgz or .tar.gz")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return "", fmt.Errorf("creating chart archive request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("downloading chart archive %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading chart archive %s: HTTP %d %s", rawURL, resp.StatusCode, resp.Status)
	}
	ext := ".tgz"
	if strings.HasSuffix(strings.ToLower(req.URL.Path), ".tar.gz") {
		ext = ".tar.gz"
	}
	file, err := os.CreateTemp("", "kod-remote-chart-*"+ext)
	if err != nil {
		return "", fmt.Errorf("creating temporary chart archive: %w", err)
	}
	path := file.Name()
	const maxChartArchiveSize = int64(2 << 30)
	written, copyErr := io.Copy(file, io.LimitReader(resp.Body, maxChartArchiveSize+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if copyErr != nil {
			return "", fmt.Errorf("writing chart archive %s: %w", rawURL, copyErr)
		}
		return "", fmt.Errorf("closing chart archive %s: %w", rawURL, closeErr)
	}
	if written > maxChartArchiveSize {
		_ = os.Remove(path)
		return "", fmt.Errorf("chart archive %s exceeds the 2 GiB limit", rawURL)
	}
	if filepath.Ext(path) == "" {
		_ = os.Remove(path)
		return "", fmt.Errorf("downloaded chart archive has no extension")
	}
	return path, nil
}
