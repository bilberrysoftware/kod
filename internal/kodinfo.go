/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Kodinfo format constants and size limits.
const (
	KodinfoFormat              = "kodinfo"
	KodinfoFormatVersion       = "1"
	MaxKodinfoSize             = 256 * 1024
	MaxKodinfoFileSize         = 4 * 1024 * 1024
	MaxKodinfoBundleSize       = 16 * 1024 * 1024
	MaxKodinfoChartArchiveSize = 512 * 1024 * 1024
)

var (
	kodinfoNameRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	kodinfoVersionRE = regexp.MustCompile(`^[0-9A-Za-z][A-Za-z0-9.+_-]*$`)
	kodinfoDigestRE  = regexp.MustCompile(`^sha256:[a-fA-F0-9]{64}$`)
	kodinfoRefPartRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	kodinfoGitRefRE  = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
)

// Kodinfo is the v1 .kodinfo document schema.
type Kodinfo struct {
	Format        string           `yaml:"format"`
	FormatVersion string           `yaml:"formatVersion"`
	Metadata      *KodinfoMetadata `yaml:"metadata,omitempty"`
	Chart         *KodinfoChart    `yaml:"chart,omitempty"`
	Helmfile      *KodinfoHelmfile `yaml:"helmfile,omitempty"`
	Hints         []KodinfoFileRef `yaml:"hints,omitempty"`
	Values        []KodinfoFileRef `yaml:"values,omitempty"`
}

// KodinfoMetadata carries optional informational fields.
type KodinfoMetadata struct {
	Name        string `yaml:"name,omitempty"`
	Description string `yaml:"description,omitempty"`
	Vendor      string `yaml:"vendor,omitempty"`
	Version     string `yaml:"version,omitempty"`
}

// KodinfoChart points at the Helm chart to package.
type KodinfoChart struct {
	Name       string `yaml:"name"`
	Version    string `yaml:"version,omitempty"`
	Repository string `yaml:"repository,omitempty"`
	Path       string `yaml:"path,omitempty"`
	Digest     string `yaml:"digest,omitempty"`
}

// KodinfoHelmfile points at the Helmfile to package.
type KodinfoHelmfile struct {
	Path          string   `yaml:"path"`
	ChartKodinfos []string `yaml:"chartKodinfos,omitempty"`
}

// KodinfoFileRef is a bundle-relative file reference.
type KodinfoFileRef struct {
	Path string `yaml:"path"`
}

// KodinfoLoaded is a loaded .kodinfo document with its referenced files
// resolved to local absolute paths (downloaded into a temporary bundle for
// remote sources).
type KodinfoLoaded struct {
	Doc           *Kodinfo
	ChartPath     string
	HelmfilePath  string
	HintPaths     []string
	ValuePaths    []string
	ChartKodinfos []*KodinfoLoaded
	TempDirs      []string
}

// KodinfoRefKind classifies a .kodinfo reference.
type KodinfoRefKind int

const (
	// KodinfoRefLocal is a local file path.
	KodinfoRefLocal KodinfoRefKind = iota
	// KodinfoRefHTTPS is a direct https:// URL.
	KodinfoRefHTTPS
	// KodinfoRefGitHub is a github.com/<owner>/<repo>@<ref>/<path> reference.
	KodinfoRefGitHub
)

// IsKodinfoInput reports whether a package -c value names a .kodinfo input.
func IsKodinfoInput(input string) bool {
	trimmed := strings.TrimSpace(input)
	lower := strings.ToLower(trimmed)
	if trimmed == "" {
		return false
	}
	if isKodinfoOCIRef(trimmed) || isKodinfoBundleURL(trimmed) {
		return true
	}
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "github.com/") {
		return strings.HasSuffix(lower, ".kodinfo")
	}
	return strings.HasSuffix(lower, ".kodinfo")
}

// ClassifyKodinfoReference classifies a local path, https URL or GitHub reference.
func ClassifyKodinfoReference(ref string) (KodinfoRefKind, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return KodinfoRefLocal, errors.New("kodinfo reference must not be empty")
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "github.com/") {
		if _, err := ParseGitHubKodinfoReference(trimmed); err != nil {
			return KodinfoRefGitHub, err
		}
		return KodinfoRefGitHub, nil
	}
	if strings.Contains(lower, "://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return KodinfoRefHTTPS, fmt.Errorf("invalid kodinfo URL %q: %w", ref, err)
		}
		if u.Scheme != "https" {
			return KodinfoRefHTTPS, fmt.Errorf("kodinfo URL %q must use https://", ref)
		}
		if u.User != nil {
			return KodinfoRefHTTPS, fmt.Errorf("kodinfo URL %q must not contain credentials", ref)
		}
		if u.Host == "" {
			return KodinfoRefHTTPS, fmt.Errorf("kodinfo URL %q is missing a host", ref)
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return KodinfoRefHTTPS, fmt.Errorf("kodinfo URL %q must not contain a query or fragment", ref)
		}
		if !strings.HasSuffix(strings.ToLower(u.Path), ".kodinfo") {
			return KodinfoRefHTTPS, fmt.Errorf("kodinfo URL %q must end with .kodinfo", ref)
		}
		return KodinfoRefHTTPS, nil
	}
	if err := validateKodinfoNameOrPathString(trimmed); err != nil {
		return KodinfoRefLocal, err
	}
	if !strings.HasSuffix(strings.ToLower(trimmed), ".kodinfo") {
		return KodinfoRefLocal, fmt.Errorf("kodinfo local path %q must end with .kodinfo", ref)
	}
	return KodinfoRefLocal, nil
}

// ParseGitHubKodinfoReference parses github.com/<owner>/<repo>[@<ref>]/<path>.kodinfo
// and returns the equivalent raw.githubusercontent.com URL. When @ref is absent
// the ref defaults to main.
func ParseGitHubKodinfoReference(ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if !strings.HasPrefix(trimmed, "github.com/") {
		return "", fmt.Errorf("github kodinfo reference %q must start with github.com/", ref)
	}
	rest := strings.TrimPrefix(trimmed, "github.com/")
	slash := strings.Index(rest, "/")
	if slash <= 0 || slash == len(rest)-1 {
		return "", fmt.Errorf("github kodinfo reference %q must name an owner, repository and file path", ref)
	}
	owner := rest[:slash]
	remainder := rest[slash+1:]
	if !kodinfoRefPartRE.MatchString(owner) || owner == "." || owner == ".." {
		return "", fmt.Errorf("github kodinfo reference %q has an invalid owner", ref)
	}
	githubRef := "main"
	var repo, pathPart string
	if at := strings.Index(remainder, "@"); at >= 0 {
		repo = remainder[:at]
		afterAt := remainder[at+1:]
		nextSlash := strings.Index(afterAt, "/")
		if nextSlash <= 0 || nextSlash == len(afterAt)-1 {
			return "", fmt.Errorf("github kodinfo reference %q must include a ref and file path after @", ref)
		}
		githubRef = afterAt[:nextSlash]
		pathPart = afterAt[nextSlash+1:]
	} else {
		nextSlash := strings.Index(remainder, "/")
		if nextSlash <= 0 || nextSlash == len(remainder)-1 {
			return "", fmt.Errorf("github kodinfo reference %q must include a repository and file path", ref)
		}
		repo = remainder[:nextSlash]
		pathPart = remainder[nextSlash+1:]
	}
	if !kodinfoRefPartRE.MatchString(repo) || repo == "." || repo == ".." {
		return "", fmt.Errorf("github kodinfo reference %q has an invalid repository", ref)
	}
	if githubRef == "" || strings.Contains(githubRef, "..") || !kodinfoGitRefRE.MatchString(githubRef) {
		return "", fmt.Errorf("github kodinfo reference %q has an invalid ref", ref)
	}
	if err := ValidateKodinfoRelativePath(pathPart); err != nil {
		return "", fmt.Errorf("github kodinfo reference %q has an invalid path: %w", ref, err)
	}
	if !strings.HasSuffix(strings.ToLower(pathPart), ".kodinfo") {
		return "", fmt.Errorf("github kodinfo reference %q must end with .kodinfo", ref)
	}
	escapedPath := make([]string, 0)
	for _, segment := range strings.Split(pathPart, "/") {
		escapedPath = append(escapedPath, url.PathEscape(segment))
	}
	rawURL := "https://raw.githubusercontent.com/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/" + strings.ReplaceAll(githubRef, "/", "/") + "/" + strings.Join(escapedPath, "/")
	return rawURL, nil
}

func validateKodinfoNameOrPathString(value string) error {
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("value %q must not have leading or trailing whitespace", value)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("value %q contains control characters", value)
		}
	}
	return nil
}

// ValidateKodinfoRelativePath validates a bundle-relative path from a .kodinfo document.
func ValidateKodinfoRelativePath(p string) error {
	if p == "" {
		return errors.New("path must not be empty")
	}
	if err := validateKodinfoNameOrPathString(p); err != nil {
		return err
	}
	if strings.Contains(p, "\\") {
		return fmt.Errorf("path %q must use forward slashes", p)
	}
	if strings.Contains(p, "://") {
		return fmt.Errorf("path %q must be relative, not a URL", p)
	}
	if strings.HasPrefix(p, "/") {
		return fmt.Errorf("path %q must be relative", p)
	}
	normalised := normaliseKodinfoRelPath(p)
	if normalised == "" {
		return fmt.Errorf("path %q must name a file", p)
	}
	for _, segment := range strings.Split(normalised, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("path %q contains an invalid path segment", p)
		}
	}
	return nil
}

func normaliseKodinfoRelPath(p string) string {
	p = strings.TrimSpace(p)
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	return p
}

// ParseKodinfo parses and validates a .kodinfo YAML document.
func ParseKodinfo(data []byte) (*Kodinfo, error) {
	if len(data) > MaxKodinfoSize {
		return nil, fmt.Errorf("kodinfo file is too large (%d bytes; limit %d)", len(data), MaxKodinfoSize)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	doc := Kodinfo{}
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid kodinfo: %w", err)
	}
	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("invalid kodinfo: %w", err)
		}
		return nil, errors.New("invalid kodinfo: multiple YAML documents are not supported")
	}
	if doc.Format != KodinfoFormat {
		return nil, fmt.Errorf("invalid kodinfo: format must be %q", KodinfoFormat)
	}
	if doc.FormatVersion != KodinfoFormatVersion {
		return nil, fmt.Errorf("invalid kodinfo: formatVersion must be %q", KodinfoFormatVersion)
	}
	if doc.Chart == nil && doc.Helmfile == nil {
		return nil, errors.New("invalid kodinfo: exactly one of chart or helmfile is required")
	}
	if doc.Chart != nil && doc.Helmfile != nil {
		return nil, errors.New("invalid kodinfo: chart and helmfile cannot both be set")
	}
	if doc.Chart != nil {
		if err := validateKodinfoChart(doc.Chart); err != nil {
			return nil, err
		}
	}
	if doc.Helmfile != nil {
		if err := validateKodinfoHelmfile(&doc); err != nil {
			return nil, err
		}
	}
	for idx, ref := range doc.Hints {
		if err := ValidateKodinfoRelativePath(ref.Path); err != nil {
			return nil, fmt.Errorf("invalid kodinfo: hints[%d].path: %w", idx, err)
		}
	}
	for idx, ref := range doc.Values {
		if err := ValidateKodinfoRelativePath(ref.Path); err != nil {
			return nil, fmt.Errorf("invalid kodinfo: values[%d].path: %w", idx, err)
		}
	}
	return &doc, nil
}

func validateKodinfoChart(chart *KodinfoChart) error {
	if !kodinfoNameRE.MatchString(chart.Name) {
		return fmt.Errorf("invalid kodinfo: chart.name %q is not a valid chart name", chart.Name)
	}
	hasRepository := strings.TrimSpace(chart.Repository) != ""
	hasPath := strings.TrimSpace(chart.Path) != ""
	if hasRepository && hasPath {
		return errors.New("invalid kodinfo: chart.repository and chart.path cannot both be set")
	}
	if !hasRepository && !hasPath {
		return errors.New("invalid kodinfo: one of chart.repository or chart.path is required")
	}
	if hasRepository {
		lower := strings.ToLower(chart.Repository)
		if !strings.HasPrefix(lower, "oci://") && !strings.HasPrefix(lower, "https://") {
			return fmt.Errorf("invalid kodinfo: chart.repository %q must start with oci:// or https://", chart.Repository)
		}
		if strings.Contains(chart.Repository, "@") || strings.ContainsAny(chart.Repository, " \t\r\n") {
			return fmt.Errorf("invalid kodinfo: chart.repository %q is invalid", chart.Repository)
		}
		if schemeIdx := strings.Index(chart.Repository, "://"); schemeIdx > 0 {
			chart.Repository = strings.ToLower(chart.Repository[:schemeIdx]) + chart.Repository[schemeIdx:]
		}
		if chart.Version == "" {
			return errors.New("invalid kodinfo: chart.version is required when chart.repository is set")
		}
	}
	if chart.Version != "" && !kodinfoVersionRE.MatchString(chart.Version) {
		return fmt.Errorf("invalid kodinfo: chart.version %q is not a valid chart version", chart.Version)
	}
	if hasPath {
		if err := ValidateKodinfoRelativePath(chart.Path); err != nil {
			return fmt.Errorf("invalid kodinfo: chart.path: %w", err)
		}
	}
	if chart.Digest != "" && !kodinfoDigestRE.MatchString(chart.Digest) {
		return fmt.Errorf("invalid kodinfo: chart.digest %q must be sha256:<64 hex characters>", chart.Digest)
	}
	return nil
}

func validateKodinfoHelmfile(doc *Kodinfo) error {
	helmfile := doc.Helmfile
	if err := ValidateKodinfoRelativePath(helmfile.Path); err != nil {
		return fmt.Errorf("invalid kodinfo: helmfile.path: %w", err)
	}
	if len(doc.Hints) > 0 {
		return errors.New("invalid kodinfo: helmfile kodinfo does not support top-level hints; use helmfile.chartKodinfos")
	}
	seen := map[string]struct{}{}
	for idx, ref := range helmfile.ChartKodinfos {
		kind, err := ClassifyKodinfoReference(ref)
		if err != nil {
			return fmt.Errorf("invalid kodinfo: helmfile.chartKodinfos[%d]: %w", idx, err)
		}
		if kind == KodinfoRefLocal {
			if err := ValidateKodinfoRelativePath(ref); err != nil {
				return fmt.Errorf("invalid kodinfo: helmfile.chartKodinfos[%d]: %w", idx, err)
			}
		}
		if _, dup := seen[ref]; dup {
			return fmt.Errorf("invalid kodinfo: helmfile.chartKodinfos[%d] duplicates %q", idx, ref)
		}
		seen[ref] = struct{}{}
	}
	return nil
}

// kodinfoCheckRedirect enforces HTTPS and a redirect limit for kodinfo fetches.
func kodinfoCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" {
		return errors.New("refusing kodinfo redirect to a non-HTTPS URL")
	}
	return nil
}

// kodinfoHTTPClient is used for all remote kodinfo fetches; tests may replace it.
var kodinfoHTTPClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: kodinfoCheckRedirect}

func validateKodinfoHTTPSURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid kodinfo URL %q: %w", raw, err)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("kodinfo URL %q must use https://", raw)
	}
	if u.User != nil {
		return nil, fmt.Errorf("kodinfo URL %q must not contain credentials", raw)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("kodinfo URL %q is missing a host", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("kodinfo URL %q must not contain a query or fragment", raw)
	}
	return u, nil
}

func fetchKodinfoBytes(rawURL string, maxBytes int64) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid kodinfo URL %q: %w", rawURL, err)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("kodinfo URL %q must use https://", rawURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("kodinfo URL %q must not contain credentials", rawURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("kodinfo URL %q is missing a host", rawURL)
	}
	if u.Path == "" {
		return nil, fmt.Errorf("kodinfo URL %q must include a file path", rawURL)
	}
	resp, err := kodinfoHTTPClient.Get(rawURL)
	if err != nil {
		return nil, fmt.Errorf("fetching kodinfo %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching kodinfo %s: unexpected HTTP status %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading kodinfo %s: %w", rawURL, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("kodinfo resource %s is too large (limit %d bytes)", rawURL, maxBytes)
	}
	return data, nil
}

type kodinfoLocation struct {
	rootDir string
	remote  bool
	baseURL *url.URL // directory URL ending with /
	tempDir string
}

type kodinfoLoader struct {
	metadataBytes int64
	tempDirs      []string
}

// LoadKodinfoInput loads and validates a local, HTTPS or GitHub .kodinfo
// document and resolves all referenced files into local absolute paths.
func LoadKodinfoInput(input string) (*KodinfoLoaded, error) {
	return LoadKodinfoInputWithOptions(input, KodinfoLoadOptions{})
}

// LoadKodinfoInputWithOptions is LoadKodinfoInput with optional registry
// authentication configuration for oci:// .kodinfo artefact inputs.
func LoadKodinfoInputWithOptions(input string, options KodinfoLoadOptions) (*KodinfoLoaded, error) {
	trimmedInput := strings.TrimSpace(input)
	if isKodinfoOCIRef(trimmedInput) {
		return loadKodinfoFromOCIRef(trimmedInput, options)
	}
	if isKodinfoBundleURL(trimmedInput) {
		return loadKodinfoFromHTTPSBundle(trimmedInput)
	}
	kind, err := ClassifyKodinfoReference(input)
	if err != nil {
		return nil, err
	}
	loader := &kodinfoLoader{}
	trimmed := strings.TrimSpace(input)
	var loaded *KodinfoLoaded
	switch kind {
	case KodinfoRefLocal:
		absPath, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, fmt.Errorf("resolving kodinfo path: %w", err)
		}
		info, err := os.Stat(absPath)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("kodinfo file %q does not exist or is not a regular file", input)
		}
		if info.Size() > MaxKodinfoSize {
			return nil, fmt.Errorf("kodinfo file %q is too large (%d bytes; limit %d)", input, info.Size(), MaxKodinfoSize)
		}
		data, err := os.ReadFile(absPath)
		if err != nil {
			return nil, fmt.Errorf("reading kodinfo file %q: %w", input, err)
		}
		loc := kodinfoLocation{rootDir: filepath.Dir(absPath)}
		loaded, err = loader.resolveDocument(data, loc, 0)
		if err != nil {
			loader.cleanup()
			return nil, err
		}
	case KodinfoRefHTTPS, KodinfoRefGitHub:
		rawURL := trimmed
		if kind == KodinfoRefGitHub {
			rawURL, err = ParseGitHubKodinfoReference(trimmed)
			if err != nil {
				return nil, err
			}
		}
		parsed, err := validateKodinfoHTTPSURL(rawURL)
		if err != nil {
			return nil, err
		}
		data, err := fetchKodinfoBytes(rawURL, MaxKodinfoSize)
		if err != nil {
			return nil, err
		}
		tempDir, err := os.MkdirTemp("", "kodinfo-bundle-*")
		if err != nil {
			return nil, fmt.Errorf("creating kodinfo bundle directory: %w", err)
		}
		loader.tempDirs = append(loader.tempDirs, tempDir)
		base := baseDirectoryURL(parsed)
		loc := kodinfoLocation{rootDir: tempDir, remote: true, baseURL: base, tempDir: tempDir}
		loaded, err = loader.resolveDocument(data, loc, 0)
		if err != nil {
			loader.cleanup()
			return nil, err
		}
	}
	loaded.TempDirs = append([]string(nil), loader.tempDirs...)
	return loaded, nil
}

func (l *kodinfoLoader) cleanup() {
	for _, dir := range l.tempDirs {
		_ = os.RemoveAll(dir)
	}
}

func baseDirectoryURL(u *url.URL) *url.URL {
	base := *u
	dir := strings.TrimSuffix(base.Path, "/")
	if idx := strings.LastIndex(dir, "/"); idx >= 0 {
		dir = dir[:idx+1]
	} else {
		dir = "/"
	}
	if !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	base.Path = dir
	base.RawPath = ""
	return &base
}

func (l *kodinfoLoader) resolveDocument(data []byte, loc kodinfoLocation, depth int) (*KodinfoLoaded, error) {
	if depth > 1 {
		return nil, errors.New("invalid kodinfo: nested chartKodinfos references are not supported")
	}
	doc, err := ParseKodinfo(data)
	if err != nil {
		return nil, err
	}
	loaded := &KodinfoLoaded{Doc: doc}
	if doc.Chart != nil {
		// Helmfile chartKodinfos references validate chart.path but the Helmfile
		// remains authoritative for the chart source, so only the top-level
		// chart kodinfo resolves (and fetches) its chart path.
		if depth == 0 && doc.Chart.Path != "" {
			resolved, err := l.resolveChartPath(doc.Chart.Path, loc)
			if err != nil {
				return nil, err
			}
			loaded.ChartPath = resolved
		}
	}
	if doc.Helmfile != nil {
		helmfilePath, err := l.resolveDocumentFile(doc.Helmfile.Path, loc)
		if err != nil {
			return nil, fmt.Errorf("helmfile.path: %w", err)
		}
		loaded.HelmfilePath = helmfilePath
		for idx, ref := range doc.Helmfile.ChartKodinfos {
			child, err := l.loadChartKodinfoReference(ref, loc, depth)
			if err != nil {
				return nil, fmt.Errorf("helmfile.chartKodinfos[%d]: %w", idx, err)
			}
			if child.Doc.Chart == nil || child.Doc.Helmfile != nil {
				return nil, fmt.Errorf("helmfile.chartKodinfos[%d] (%q) must be a chart-type kodinfo", idx, ref)
			}
			loaded.ChartKodinfos = append(loaded.ChartKodinfos, child)
		}
	}
	for idx, ref := range doc.Hints {
		resolved, err := l.resolveDocumentFile(ref.Path, loc)
		if err != nil {
			return nil, fmt.Errorf("hints[%d].path: %w", idx, err)
		}
		loaded.HintPaths = append(loaded.HintPaths, resolved)
	}
	for idx, ref := range doc.Values {
		resolved, err := l.resolveDocumentFile(ref.Path, loc)
		if err != nil {
			return nil, fmt.Errorf("values[%d].path: %w", idx, err)
		}
		loaded.ValuePaths = append(loaded.ValuePaths, resolved)
	}
	return loaded, nil
}

func (l *kodinfoLoader) loadChartKodinfoReference(ref string, parentLoc kodinfoLocation, depth int) (*KodinfoLoaded, error) {
	kind, err := ClassifyKodinfoReference(ref)
	if err != nil {
		return nil, err
	}
	switch kind {
	case KodinfoRefLocal:
		if parentLoc.remote {
			targetURL, err := resolveRemoteRelativeURL(parentLoc.baseURL, ref)
			if err != nil {
				return nil, err
			}
			data, err := fetchKodinfoBytes(targetURL, MaxKodinfoSize)
			if err != nil {
				return nil, err
			}
			dest, err := localKodinfoPath(parentLoc.rootDir, ref)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(dest, data, 0o644); err != nil {
				return nil, err
			}
			parsedChild, err := url.Parse(targetURL)
			if err != nil {
				return nil, err
			}
			loc := kodinfoLocation{rootDir: filepath.Dir(dest), remote: true, baseURL: baseDirectoryURL(parsedChild), tempDir: parentLoc.tempDir}
			return l.resolveDocument(data, loc, depth+1)
		}
		target, err := localKodinfoPath(parentLoc.rootDir, ref)
		if err != nil {
			return nil, err
		}
		data, err := readLocalKodinfoFile(target, MaxKodinfoSize)
		if err != nil {
			return nil, err
		}
		loc := kodinfoLocation{rootDir: filepath.Dir(target)}
		return l.resolveDocument(data, loc, depth+1)
	default:
		rawURL := ref
		if kind == KodinfoRefGitHub {
			rawURL, err = ParseGitHubKodinfoReference(ref)
			if err != nil {
				return nil, err
			}
		}
		parsed, err := validateKodinfoHTTPSURL(rawURL)
		if err != nil {
			return nil, err
		}
		data, err := fetchKodinfoBytes(rawURL, MaxKodinfoSize)
		if err != nil {
			return nil, err
		}
		tempDir, err := os.MkdirTemp("", "kodinfo-bundle-*")
		if err != nil {
			return nil, fmt.Errorf("creating kodinfo bundle directory: %w", err)
		}
		l.tempDirs = append(l.tempDirs, tempDir)
		loc := kodinfoLocation{rootDir: tempDir, remote: true, baseURL: baseDirectoryURL(parsed), tempDir: tempDir}
		return l.resolveDocument(data, loc, depth+1)
	}
}

func readLocalKodinfoFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("kodinfo reference %q could not be read: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("kodinfo reference %q is not a regular file", path)
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("kodinfo resource %q is too large (%d bytes; limit %d)", path, info.Size(), maxBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading kodinfo resource %q: %w", path, err)
	}
	return data, nil
}

func localKodinfoPath(baseDir, rel string) (string, error) {
	if err := ValidateKodinfoRelativePath(rel); err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(absBase, filepath.FromSlash(rel))
	absJoined, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if !pathWithinBase(absBase, absJoined) {
		return "", fmt.Errorf("path %q escapes the kodinfo bundle directory", rel)
	}
	if resolvedBase, err := filepath.EvalSymlinks(absBase); err == nil {
		if resolvedJoined, err := filepath.EvalSymlinks(absJoined); err == nil {
			if !pathWithinBase(resolvedBase, resolvedJoined) {
				return "", fmt.Errorf("path %q escapes the kodinfo bundle directory via a symbolic link", rel)
			}
		}
	}
	return absJoined, nil
}

func pathWithinBase(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func (l *kodinfoLoader) resolveDocumentFile(rel string, loc kodinfoLocation) (string, error) {
	if err := ValidateKodinfoRelativePath(rel); err != nil {
		return "", err
	}
	if !loc.remote {
		target, err := localKodinfoPath(loc.rootDir, rel)
		if err != nil {
			return "", err
		}
		data, err := readLocalKodinfoFile(target, MaxKodinfoFileSize)
		if err != nil {
			return "", err
		}
		l.metadataBytes += int64(len(data))
		if l.metadataBytes > MaxKodinfoBundleSize {
			return "", fmt.Errorf("kodinfo metadata bundle exceeds the %d byte limit", MaxKodinfoBundleSize)
		}
		return target, nil
	}
	targetURL, err := resolveRemoteRelativeURL(loc.baseURL, rel)
	if err != nil {
		return "", err
	}
	data, err := fetchKodinfoBytes(targetURL, MaxKodinfoFileSize)
	if err != nil {
		return "", err
	}
	l.metadataBytes += int64(len(data))
	if l.metadataBytes > MaxKodinfoBundleSize {
		return "", fmt.Errorf("kodinfo metadata bundle exceeds the %d byte limit", MaxKodinfoBundleSize)
	}
	dest, err := localKodinfoPath(loc.rootDir, rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

func (l *kodinfoLoader) resolveChartPath(rel string, loc kodinfoLocation) (string, error) {
	if err := ValidateKodinfoRelativePath(rel); err != nil {
		return "", fmt.Errorf("chart.path: %w", err)
	}
	if !loc.remote {
		target, err := localKodinfoPath(loc.rootDir, rel)
		if err != nil {
			return "", fmt.Errorf("chart.path: %w", err)
		}
		if _, err := os.Stat(target); err != nil {
			return "", fmt.Errorf("chart.path %q could not be read: %w", rel, err)
		}
		return target, nil
	}
	lower := strings.ToLower(rel)
	if !strings.HasSuffix(lower, ".tgz") && !strings.HasSuffix(lower, ".tar.gz") {
		return "", fmt.Errorf("chart.path %q in a remote kodinfo must be a .tgz or .tar.gz archive", rel)
	}
	targetURL, err := resolveRemoteRelativeURL(loc.baseURL, rel)
	if err != nil {
		return "", fmt.Errorf("chart.path: %w", err)
	}
	data, err := fetchKodinfoBytes(targetURL, MaxKodinfoChartArchiveSize)
	if err != nil {
		return "", err
	}
	dest, err := localKodinfoPath(loc.rootDir, rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

func resolveRemoteRelativeURL(base *url.URL, rel string) (string, error) {
	if base == nil {
		return "", errors.New("remote kodinfo location has no base URL")
	}
	u := *base
	basePath := u.Path
	if !strings.HasSuffix(basePath, "/") {
		basePath += "/"
	}
	u.Path = basePath + normaliseKodinfoRelPath(rel)
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	if !strings.HasPrefix(u.Path, basePath) {
		return "", fmt.Errorf("path %q escapes the kodinfo bundle location", rel)
	}
	return u.String(), nil
}

// VerifyKodinfoChartDigest verifies a chart archive file's SHA-256 digest.
func VerifyKodinfoChartDigest(archivePath, expectedDigest string) error {
	expected := strings.TrimSpace(expectedDigest)
	if expected == "" {
		return nil
	}
	if !kodinfoDigestRE.MatchString(expected) {
		return fmt.Errorf("invalid chart.digest %q", expectedDigest)
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("opening chart archive for digest verification: %w", err)
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return fmt.Errorf("hashing chart archive: %w", err)
	}
	actual := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("chart archive digest %s does not match chart.digest %s", actual, expected)
	}
	return nil
}
