/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"kod/internal"

	"gopkg.in/yaml.v3"
)

type helmfilePackageOptions struct {
	Selector       []string
	Environment    string
	EnvironmentSet bool
}

type resolvedHelmfilePackage struct {
	Input          internal.HelmfileInput
	FlattenedState []byte
	SourceFiles    map[string][]byte
	Environment    string
	Selectors      []string
}

var helmfileEnvNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

var helmfileForbiddenTemplateFunctions = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.])(exec|env|expandenv|requiredEnv|readFile|isFile|readDir|httpGet|httpPost|fetchSecretValue|secret|sops|vals|git)\b`)

func helmfileContainsForbiddenTemplateFunction(data []byte) bool {
	text := string(data)
	for {
		start := strings.Index(text, "{{")
		if start < 0 {
			return false
		}
		rest := text[start+2:]
		end := strings.Index(rest, "}}")
		if end < 0 {
			return false
		}
		action := rest[:end]
		if helmfileForbiddenTemplateFunctions.MatchString(action) {
			return true
		}
		text = rest[end+2:]
	}
}

func validateHelmfileSelectors(selectors []string) error {
	for idx, selector := range selectors {
		trimmed := strings.TrimSpace(selector)
		if trimmed == "" {
			return fmt.Errorf("--selector entry %d must not be empty", idx+1)
		}
		if trimmed != selector {
			return fmt.Errorf("--selector entry %d must not start or end with whitespace", idx+1)
		}
		if hasControlCharacters(selector) || hasWhitespaceOrControl(selector) {
			return fmt.Errorf("--selector entry %d contains whitespace or control characters", idx+1)
		}
	}
	return nil
}

func validateHelmfileEnvironment(name string) error {
	if !helmfileEnvNameRE.MatchString(name) {
		return fmt.Errorf("--environment %q is not a valid Helmfile environment name", name)
	}
	return nil
}

func helmfileSelectorHash(selectors []string) string {
	h := sha256.New()
	for _, selector := range selectors {
		h.Write([]byte(strings.TrimSpace(selector)))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:8]
}

func helmfileOptionsEnvironment(opts helmfilePackageOptions) string {
	if strings.TrimSpace(opts.Environment) == "" {
		return "default"
	}
	return strings.TrimSpace(opts.Environment)
}

// helmfileNeedsResolution reports whether the Helmfile uses constructs that
// must be resolved by the external Helmfile CLI (bases, environments,
// templates/inherit, helmfiles, gotmpl, selectors/environments).
func helmfileNeedsResolution(absPath string, opts helmfilePackageOptions) (bool, error) {
	if len(opts.Selector) > 0 || opts.EnvironmentSet {
		return true, nil
	}
	if strings.HasSuffix(strings.ToLower(absPath), ".gotmpl") {
		return true, nil
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return false, err
	}
	if strings.Contains(string(data), "{{") {
		return false, fmt.Errorf("Helmfile %q contains Go template syntax but does not have the .gotmpl extension; Helmfile 1.10 requires .yaml.gotmpl for templated state files", absPath)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc map[string]interface{}
		err := dec.Decode(&doc)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return false, fmt.Errorf("failed to parse Helmfile %q: %w", absPath, err)
		}
		for _, key := range []string{"bases", "environments", "templates", "helmfiles", "defaultInherit"} {
			if _, exists := doc[key]; exists {
				return true, nil
			}
		}
		if _, exists := doc["values"]; exists {
			return true, nil
		}
		if _, exists := doc["hooks"]; exists {
			return false, fmt.Errorf("Helmfile %q uses top-level hooks, which are not supported by Kod (host command execution is rejected)", absPath)
		}
		if releases, ok := doc["releases"].([]interface{}); ok {
			for _, raw := range releases {
				if release, ok := raw.(map[string]interface{}); ok {
					if _, exists := release["inherit"]; exists {
						return true, nil
					}
				}
			}
		}
	}
	return false, nil
}

func helmfilePathWithin(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func validateLocalHelmfileReference(baseDir, ref, kind string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", fmt.Errorf("%s reference must not be empty", kind)
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(trimmed, "://") || strings.HasPrefix(lower, "git::") || strings.Contains(trimmed, "::") || strings.HasPrefix(trimmed, "/") || filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("%s reference %q must be a local relative file only; remote/absolute sources are not supported", kind, ref)
	}
	if strings.ContainsAny(trimmed, "*?[") {
		return "", fmt.Errorf("%s reference %q uses globbing, which is not supported", kind, ref)
	}
	if strings.Contains(trimmed, `\`) {
		return "", fmt.Errorf("%s reference %q must use forward slashes", kind, ref)
	}
	joined := filepath.Join(baseDir, filepath.FromSlash(trimmed))
	abs, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if !helmfilePathWithin(baseDir, abs) {
		return "", fmt.Errorf("%s reference %q escapes the Helmfile root directory", kind, ref)
	}
	if stat, err := os.Stat(abs); err != nil || !stat.Mode().IsRegular() {
		return "", fmt.Errorf("%s reference %q does not exist as a local regular file", kind, ref)
	}
	return abs, nil
}

// scanHelmfileSource validates local references and templates before any
// Helmfile invocation, preventing remote fetches and unsafe template functions.
func scanHelmfileSource(rootDir, path string, visited map[string]bool, depth int) error {
	if depth > 8 {
		return fmt.Errorf("Helmfile nesting exceeds the maximum supported depth of 8")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if visited[abs] {
		return nil
	}
	visited[abs] = true
	if !helmfilePathWithin(rootDir, abs) && abs != rootDir {
		// rootDir is the Helmfile directory; the root file itself is inside it.
		return fmt.Errorf("Helmfile path %q escapes the Helmfile root directory", path)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	lower := strings.ToLower(abs)
	if strings.HasSuffix(lower, ".gotmpl") {
		if regexp.MustCompile(`(?m)^\s*hooks\s*:`).Match(data) {
			return fmt.Errorf("templated Helmfile %q uses top-level hooks, which are not supported by Kod (host command execution is rejected)", abs)
		}
		if helmfileContainsForbiddenTemplateFunction(data) {
			return fmt.Errorf("templated Helmfile %q uses a forbidden template function (exec/env/expandenv/readFile/isFile/readDir/remote/secret functions are not supported)", abs)
		}
		text := strings.ToLower(string(data))
		for _, marker := range []string{"git::", "http://", "https://", "s3::", "gs::", "azblob::", "vals::"} {
			if strings.Contains(text, marker) {
				return fmt.Errorf("templated Helmfile %q references remote source %q, which is not supported", abs, marker)
			}
		}
		return nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc map[string]interface{}
		err := dec.Decode(&doc)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("failed to parse Helmfile %q: %w", abs, err)
		}
		if _, exists := doc["hooks"]; exists {
			return fmt.Errorf("Helmfile %q uses top-level hooks, which are not supported by Kod (host command execution is rejected)", abs)
		}
		baseDir := filepath.Dir(abs)
		if bases, ok := doc["bases"].([]interface{}); ok {
			for _, raw := range bases {
				ref, ok := raw.(string)
				if !ok {
					return fmt.Errorf("Helmfile %q has a non-string bases entry", abs)
				}
				basePath, err := validateLocalHelmfileReference(baseDir, ref, "bases")
				if err != nil {
					return err
				}
				if err := scanHelmfileSource(rootDir, basePath, visited, depth+1); err != nil {
					return err
				}
			}
		}
		if helmfiles, ok := doc["helmfiles"]; ok {
			entries, ok := helmfiles.([]interface{})
			if !ok {
				return fmt.Errorf("Helmfile %q helmfiles must be a list", abs)
			}
			for _, raw := range entries {
				ref := ""
				switch entry := raw.(type) {
				case string:
					ref = entry
				case map[string]interface{}:
					if p, ok := entry["path"].(string); ok {
						ref = p
					}
					if _, exists := entry["selectors"]; exists {
						return fmt.Errorf("Helmfile %q uses per-sub-Helmfile selectors, which are not supported; use package --selector on the root Helmfile", abs)
					}
					if values, exists := entry["values"]; exists {
						valueList, ok := values.([]interface{})
						if !ok {
							return fmt.Errorf("Helmfile %q helmfiles entry values must be a list", abs)
						}
						for _, rawValue := range valueList {
							switch value := rawValue.(type) {
							case map[string]interface{}:
								// Inline sub-Helmfile values are allowed; only local bundled data is used.
							case string:
								if _, err := validateLocalHelmfileReference(baseDir, value, "helmfiles values"); err != nil {
									return err
								}
							default:
								return fmt.Errorf("Helmfile %q has an unsupported helmfiles values entry %T", abs, rawValue)
							}
						}
					}
				}
				if strings.TrimSpace(ref) == "" {
					return fmt.Errorf("Helmfile %q has a helmfiles entry without a local path", abs)
				}
				childPath, err := validateLocalHelmfileReference(baseDir, ref, "helmfiles")
				if err != nil {
					return err
				}
				if err := scanHelmfileSource(rootDir, childPath, visited, depth+1); err != nil {
					return err
				}
			}
		}
		if releases, ok := doc["releases"].([]interface{}); ok {
			for _, raw := range releases {
				if release, ok := raw.(map[string]interface{}); ok {
					if secrets, ok := release["secrets"]; ok && secrets != nil {
						return fmt.Errorf("Helmfile %q release %v uses secrets entries, which are not supported by Kod", abs, release["name"])
					}
				}
			}
		}
	}
	return nil
}

func runHelmfileBuild(absHelmfile string, opts helmfilePackageOptions, stateFiles []string) ([]byte, error) {
	env := helmfileOptionsEnvironment(opts)
	args := []string{"build", "--file", absHelmfile, "--skip-charts", "--embed-values", "--sequential-helmfiles", "--environment", env}
	if activeHelm4 {
		args = append(args, "--helm-binary", helmBinary())
	}
	for _, selector := range opts.Selector {
		args = append(args, "--selector", selector)
	}
	for _, stateFile := range stateFiles {
		absState, err := filepath.Abs(stateFile)
		if err != nil {
			return nil, err
		}
		args = append(args, "--state-values-file", absState)
	}
	cmd := exec.Command("helmfile", args...)
	cmd.Dir = filepath.Dir(absHelmfile)
	cmd.Stdin = nil
	cmd.Env = append(os.Environ(), "HELMFILE_DISABLE_INSECURE_FEATURES=true")
	internal.ConfigureCommand(cmd)
	fmt.Println("Executing", cmd.String())
	var output internal.SaveOutput
	output.NoEchoToStdOut = true
	var stderr bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("helmfile build failed: %v: %s", err, strings.TrimSpace(output.String()+" "+stderr.String()))
	}
	return output.SavedOutput, nil
}

func parseHelmfileBuildOutput(output []byte, rootDir string, opts helmfilePackageOptions) (resolvedHelmfilePackage, error) {
	result := resolvedHelmfilePackage{
		SourceFiles: map[string][]byte{},
		Environment: helmfileOptionsEnvironment(opts),
		Selectors:   append([]string(nil), opts.Selector...),
	}
	chunks := splitHelmfileYAMLDocuments(output)
	repoMap := map[string]string{}
	releaseMaps := make([]map[string]interface{}, 0)
	var releaseInputs []internal.HelmfileReleaseInput
	seenNames := map[string]bool{}
	for _, chunk := range chunks {
		sourcePath := ""
		lines := strings.Split(chunk, "\n")
		cleanLines := make([]string, 0, len(lines))
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				if strings.HasPrefix(trimmed, "#  Source: ") || strings.HasPrefix(trimmed, "# Source: ") {
					sourcePath = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(trimmed, "#  Source: "), "# Source: "))
				}
				continue
			}
			cleanLines = append(cleanLines, line)
		}
		doc := map[string]interface{}{}
		if err := yaml.Unmarshal([]byte(strings.Join(cleanLines, "\n")), &doc); err != nil {
			return result, fmt.Errorf("failed to parse helmfile build output: %w", err)
		}
		if len(doc) == 0 {
			continue
		}
		if _, exists := doc["hooks"]; exists {
			return result, fmt.Errorf("helmfile build output contains top-level hooks, which are not supported by Kod")
		}
		if sourcePath == "" {
			sourcePath = filepath.Join(rootDir, "helmfile.yaml")
		}
		absSource, err := filepath.Abs(sourcePath)
		if err != nil {
			return result, err
		}
		if !helmfilePathWithin(rootDir, absSource) && absSource != rootDir {
			return result, fmt.Errorf("helmfile build referenced %q outside the Helmfile root", sourcePath)
		}
		sourceData, readErr := os.ReadFile(absSource)
		if readErr != nil {
			return result, fmt.Errorf("reading Helmfile source %q: %w", sourcePath, readErr)
		}
		if rel, relErr := filepath.Rel(rootDir, absSource); relErr == nil && !strings.HasPrefix(rel, "..") {
			result.SourceFiles[filepath.ToSlash(rel)] = sourceData
		}
		sourceDir := filepath.Dir(absSource)
		if repos, ok := doc["repositories"].([]interface{}); ok {
			for _, raw := range repos {
				repo, ok := raw.(map[string]interface{})
				if !ok {
					continue
				}
				name, _ := repo["name"].(string)
				url, _ := repo["url"].(string)
				if strings.TrimSpace(name) != "" && strings.TrimSpace(url) != "" {
					if existing, exists := repoMap[name]; exists && existing != url {
						return result, fmt.Errorf("Helmfile repository %q has conflicting URLs %q and %q", name, existing, url)
					}
					repoMap[name] = url
				}
			}
		}
		if releases, ok := doc["releases"].([]interface{}); ok {
			for _, raw := range releases {
				releaseMap, ok := raw.(map[string]interface{})
				if !ok {
					return result, fmt.Errorf("helmfile build returned a non-mapping release")
				}
				name, _ := releaseMap["name"].(string)
				name = strings.TrimSpace(name)
				if name == "" {
					return result, fmt.Errorf("helmfile build returned a release without a name")
				}
				if seenNames[name] {
					return result, fmt.Errorf("Helmfile release name %q is duplicated", name)
				}
				seenNames[name] = true
				if secrets, ok := releaseMap["secrets"]; ok && secrets != nil {
					return result, fmt.Errorf("Helmfile release %q uses secrets entries, which are not supported by Kod", name)
				}
				chartRef := strings.TrimSpace(asStringValue(releaseMap["chart"]))
				if chartRef == "" {
					return result, fmt.Errorf("Helmfile release %q requires a chart", name)
				}
				chartForInput := chartRef
				if !strings.HasPrefix(chartRef, "oci://") && !strings.Contains(chartRef, "://") {
					candidate := chartRef
					if !filepath.IsAbs(candidate) {
						candidate = filepath.Join(sourceDir, filepath.FromSlash(candidate))
					}
					if _, statErr := os.Stat(candidate); statErr == nil {
						absChart, absErr := filepath.Abs(candidate)
						if absErr == nil {
							chartForInput = absChart
						}
					}
				}
				values := []interface{}{}
				if rawValues, ok := releaseMap["values"].([]interface{}); ok {
					for _, rawValue := range rawValues {
						switch v := rawValue.(type) {
						case map[string]interface{}:
							values = append(values, v)
						case string:
							path := v
							if !filepath.IsAbs(path) {
								path = filepath.Join(sourceDir, filepath.FromSlash(path))
							}
							values = append(values, path)
						default:
							return result, fmt.Errorf("Helmfile release %q has unsupported resolved values entry %T", name, rawValue)
						}
					}
				}
				namespace, _ := releaseMap["namespace"].(string)
				createNS, _ := releaseMap["createNamespace"].(bool)
				version := strings.TrimSpace(asStringValue(releaseMap["version"]))
				releaseInputs = append(releaseInputs, internal.HelmfileReleaseInput{
					Name:            name,
					Namespace:       namespace,
					CreateNamespace: createNS,
					Chart:           chartForInput,
					Version:         version,
					Values:          values,
				})
				releaseMaps = append(releaseMaps, releaseMap)
			}
		}
	}
	if len(releaseInputs) == 0 {
		return result, fmt.Errorf("Helmfile resolved to no releases")
	}
	repos := make([]internal.HelmfileRepository, 0, len(repoMap))
	for name, url := range repoMap {
		repos = append(repos, internal.HelmfileRepository{Name: name, URL: url})
	}
	result.Input = internal.HelmfileInput{Repositories: repos, Releases: releaseInputs}
	flat := map[string]interface{}{"releases": releaseMaps}
	flatBytes, err := yaml.Marshal(flat)
	if err != nil {
		return result, err
	}
	result.FlattenedState = flatBytes
	return result, nil
}

func splitHelmfileYAMLDocuments(output []byte) []string {
	lines := strings.Split(string(output), "\n")
	chunks := []string{}
	current := []string{}
	for _, line := range lines {
		if strings.TrimSpace(line) == "---" {
			if len(current) > 0 {
				chunks = append(chunks, strings.Join(current, "\n"))
			}
			current = []string{}
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		chunks = append(chunks, strings.Join(current, "\n"))
	}
	return chunks
}

func asStringValue(value interface{}) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func resolveHelmfileForPackaging(absHelmfile string, opts helmfilePackageOptions, stateFiles []string) (resolvedHelmfilePackage, error) {
	rootDir := filepath.Dir(absHelmfile)
	if strings.HasSuffix(strings.ToLower(absHelmfile), ".gotmpl") && helmfileContainsForbiddenTemplateFunction(helmfileReadFileBytes(absHelmfile)) {
		return resolvedHelmfilePackage{}, fmt.Errorf("templated Helmfile %q uses a forbidden template function", absHelmfile)
	}
	if err := scanHelmfileSource(rootDir, absHelmfile, map[string]bool{}, 0); err != nil {
		return resolvedHelmfilePackage{}, err
	}
	output, err := runHelmfileBuild(absHelmfile, opts, stateFiles)
	if err != nil {
		return resolvedHelmfilePackage{}, err
	}
	return parseHelmfileBuildOutput(output, rootDir, opts)
}

func helmfileReadFileBytes(path string) []byte {
	data, _ := os.ReadFile(path)
	return data
}
