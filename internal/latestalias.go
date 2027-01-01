/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

type LatestAliasResult struct {
	Alias      string
	Candidates []string
	NonMatches []string
}

// ListContainerTags queries a repository with skopeo list-tags. The repository
// reference must be a docker:// registry/repository reference.
func ListContainerTags(repoRef string) ([]string, error) {
	cmd := exec.Command("skopeo", "list-tags", repoRef)
	ConfigureCommand(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("skopeo list-tags %s failed: %v: %s", repoRef, err, strings.TrimSpace(stderr.String()))
	}
	var parsed struct {
		Tags []string `json:"Tags"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		return nil, fmt.Errorf("parsing skopeo list-tags output for %s: %w", repoRef, err)
	}
	return parsed.Tags, nil
}

// ResolveLatestTagAlias finds verified non-latest alias tags in the same
// repository whose S01 selected target-platform manifest digest equals
// latestDigest. The preferred alias is the longest tag name, with
// lexicographically ascending tie-break.
func ResolveLatestTagAlias(repoRef, latestDigest, targetOS, targetArch string, listTags func(string) ([]string, error), resolve func(string, string, string, string) (SourceImageDigestInfo, error)) (*LatestAliasResult, error) {
	latestDigest = strings.TrimSpace(latestDigest)
	if latestDigest == "" {
		return nil, fmt.Errorf("resolving latest alias for %s requires a non-empty S01 manifest digest", repoRef)
	}
	if listTags == nil {
		listTags = ListContainerTags
	}
	if resolve == nil {
		resolve = ResolveSourceImageDigests
	}
	tags, err := listTags(repoRef)
	if err != nil {
		return nil, fmt.Errorf("listing repository tags for %s: %w", repoRef, err)
	}
	seen := map[string]bool{}
	var candidates []string
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" || IsLatestContainerTag(tag) || seen[tag] {
			continue
		}
		seen[tag] = true
		candidates = append(candidates, tag)
	}
	sort.Strings(candidates)
	result := &LatestAliasResult{}
	for _, tag := range candidates {
		info, err := resolve(repoRef, tag, targetOS, targetArch)
		if err != nil {
			if IsWrongArchitectureMessage(err.Error()) {
				result.NonMatches = append(result.NonMatches, tag+": "+err.Error())
				continue
			}
			return nil, fmt.Errorf("resolving alias candidate %q for %s: %w", tag, repoRef, err)
		}
		if strings.EqualFold(strings.TrimSpace(info.SourceManifestDigest), latestDigest) {
			result.Candidates = append(result.Candidates, tag)
		}
	}
	sort.Strings(result.Candidates)
	for _, tag := range result.Candidates {
		if result.Alias == "" || len(tag) > len(result.Alias) || (len(tag) == len(result.Alias) && tag < result.Alias) {
			result.Alias = tag
		}
	}
	return result, nil
}
