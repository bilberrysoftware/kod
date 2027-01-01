/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"kod/types"
)

// buildSanitiseRegistryMap assigns deterministic neutral registry hostnames to
// every distinct non-empty registry host in sorted order. The ordinal names are
// never derived from the original hostname.
func buildSanitiseRegistryMap(registries []string) map[string]string {
	seen := map[string]struct{}{}
	hosts := make([]string, 0, len(registries))
	for _, registry := range registries {
		host := strings.TrimSpace(registry)
		if host == "" {
			continue
		}
		if _, ok := seen[host]; ok {
			continue
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	regMap := make(map[string]string, len(hosts))
	for idx, host := range hosts {
		regMap[host] = fmt.Sprintf("kod-registry-%d.invalid", idx+1)
	}
	return regMap
}

// collectSanitiseRegistries returns the non-empty registry hostnames from the
// packaged containers and skipped containers.
func collectSanitiseRegistries(containers []types.ContainerImage, skipped []types.SkippedContainer) []string {
	registries := make([]string, 0, len(containers)+len(skipped))
	for _, ctr := range containers {
		registries = append(registries, ctr.Registry)
	}
	for _, ctr := range skipped {
		registries = append(registries, ctr.Registry)
	}
	return registries
}

// neutraliseContainerRegistries replaces registry hostnames with their neutral
// names using regMap, preserving all other fields.
func neutraliseContainerRegistries(containers []types.ContainerImage, regMap map[string]string) []types.ContainerImage {
	out := make([]types.ContainerImage, len(containers))
	copy(out, containers)
	for idx := range out {
		if neutral, ok := regMap[out[idx].Registry]; ok {
			out[idx].Registry = neutral
		}
	}
	return out
}

func neutraliseSkippedRegistries(skipped []types.SkippedContainer, regMap map[string]string) []types.SkippedContainer {
	out := make([]types.SkippedContainer, len(skipped))
	copy(out, skipped)
	for idx := range out {
		if neutral, ok := regMap[out[idx].Registry]; ok {
			out[idx].Registry = neutral
		}
	}
	return out
}

// applySanitiseToPackage renames container archive registry directories to
// their neutral names and rewrites literal occurrences of every original
// registry hostname in packaged UTF-8 text files. Binary files are left as-is.
func applySanitiseToPackage(tempPath string, regMap map[string]string) error {
	if len(regMap) == 0 {
		return nil
	}
	origHosts := make([]string, 0, len(regMap))
	for orig := range regMap {
		origHosts = append(origHosts, orig)
	}
	sort.Strings(origHosts)

	containersDir := filepath.Join(tempPath, "containers")
	for _, orig := range origHosts {
		neutral := regMap[orig]
		src := filepath.Join(containersDir, orig)
		if _, err := os.Stat(src); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		dst := filepath.Join(containersDir, neutral)
		if _, err := os.Stat(dst); err == nil {
			return fmt.Errorf("sanitised container directory already exists: %s", dst)
		}
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("renaming container directory for sanitised registry: %w", err)
		}
	}

	// Replace longer registry hostnames first so a hostname that is a substring
	// of another (for example example.com inside registry.example.com) is not
	// partially rewritten by the shorter entry.
	replaceHosts := append([]string(nil), origHosts...)
	sort.SliceStable(replaceHosts, func(i, j int) bool {
		if len(replaceHosts[i]) != len(replaceHosts[j]) {
			return len(replaceHosts[i]) > len(replaceHosts[j])
		}
		return replaceHosts[i] < replaceHosts[j]
	})
	replacements := make([][2][]byte, 0, len(replaceHosts))
	for _, orig := range replaceHosts {
		replacements = append(replacements, [2][]byte{[]byte(orig), []byte(regMap[orig])})
	}

	return filepath.WalkDir(tempPath, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return nil
		}
		updated := data
		for _, pair := range replacements {
			updated = bytes.ReplaceAll(updated, pair[0], pair[1])
		}
		if bytes.Equal(updated, data) {
			return nil
		}
		if err := os.WriteFile(path, updated, info.Mode().Perm()); err != nil {
			return fmt.Errorf("rewriting sanitised file %s: %w", path, err)
		}
		return nil
	})
}
