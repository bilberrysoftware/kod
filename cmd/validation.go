/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"kod/internal"
)

var (
	dns1123LabelPattern     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	dns1123SubdomainPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
)

type packageInputs struct {
	ChartPath         string
	ChartRegistry     string
	ChartVersion      string
	ChartVersionSet   bool
	ValuesFiles       []string
	NamespacesFile    string
	HideRegistries    []string
	PackageOCI        bool
	TargetOS          string
	TargetOSSet       bool
	TargetArch        string
	TargetArchSet     bool
	WrongArchWarnOnly bool
}

type destroyInputs struct {
	PackagePath    string
	DeploymentName string
	Namespace      string
	NamespaceSet   bool
	ValuesFiles    []string
}

type populateInputs struct {
	PackagePath   string
	RegistryURL   string
	ProjectFolder string
	OutputPath    string
	HelmProject   string
}

type deployInputs struct {
	PackagePath                string
	DeploymentName             string
	Namespace                  string
	RegistryURL                string
	ProjectFolder              string
	HelmProject                string
	HelmProjectChanged         bool
	ValuesFiles                []string
	AdditionalImagePullSecrets []string
	TargetOS                   string
	TargetOSSet                bool
	TargetArch                 string
	TargetArchSet              bool
}

type ociPackInputs struct {
	PackagePath string
	OutputPath  string
	Arch        string
	ArchSet     bool
}

type ociUnpackInputs struct {
	PackagePath string
	OutputDir   string
}

type ociPushInputs struct {
	PackagePath    string
	DestinationRef string
	ArgCount       int
	RegistryConfig string
}

type ociPullInputs struct {
	SourceRef      string
	ArgCount       int
	OutputPath     string
	RegistryConfig string
}

type ociInspectInputs struct {
	PackagePath string
}

func hasControlCharacters(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func hasWhitespaceOrControl(value string) bool {
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validateRequiredValue(value, label string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", label)
	}
	if hasControlCharacters(value) {
		return fmt.Errorf("%s contains control characters", label)
	}
	return nil
}

func validateExistingFile(path, label string, allowedExtensions ...string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%s is required", label)
	}
	if hasControlCharacters(path) {
		return fmt.Errorf("%s contains control characters", label)
	}
	stat, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s %q does not exist", label, path)
		}
		return fmt.Errorf("cannot access %s %q: %w", label, path, err)
	}
	if stat.IsDir() {
		return fmt.Errorf("%s %q is a directory; expected a file", label, path)
	}
	if !stat.Mode().IsRegular() {
		return fmt.Errorf("%s %q is not a regular file", label, path)
	}
	if len(allowedExtensions) > 0 {
		lower := strings.ToLower(path)
		matched := false
		for _, ext := range allowedExtensions {
			if strings.HasSuffix(lower, strings.ToLower(ext)) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s %q must be a %s file", label, path, strings.Join(allowedExtensions, " or "))
		}
	}
	return nil
}

func validateOutputPath(path, label, extension string, mustNotExist bool) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%s must not be empty", label)
	}
	if hasControlCharacters(path) {
		return fmt.Errorf("%s contains control characters", label)
	}
	if !strings.HasSuffix(strings.ToLower(path), strings.ToLower(extension)) {
		return fmt.Errorf("%s %q must end with %s", label, path, extension)
	}
	stat, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("cannot access %s %q: %w", label, path, err)
	}
	if stat.IsDir() {
		return fmt.Errorf("%s %q is a directory; expected a file path", label, path)
	}
	if mustNotExist {
		return fmt.Errorf("%s %q already exists", label, path)
	}
	if !stat.Mode().IsRegular() {
		return fmt.Errorf("%s %q is not a regular file", label, path)
	}
	return nil
}

func validateOptionalDirectory(path, label string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if hasControlCharacters(path) {
		return fmt.Errorf("%s contains control characters", label)
	}
	if stat, err := os.Stat(path); err == nil && !stat.IsDir() {
		return fmt.Errorf("%s %q exists and is not a directory", label, path)
	}
	return nil
}

func validateRegistryURLValue(value, label string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", label)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("%s must not start or end with whitespace", label)
	}
	if hasWhitespaceOrControl(value) {
		return fmt.Errorf("%s contains whitespace or control characters", label)
	}
	if strings.ContainsAny(value, "@?#") {
		return fmt.Errorf("%s must be a registry host or http(s) URL without credentials, query or fragment", label)
	}
	hostPart := value
	lower := strings.ToLower(value)
	for _, prefix := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, prefix) {
			hostPart = value[len(prefix):]
			break
		}
	}
	if strings.Contains(hostPart, "://") {
		return fmt.Errorf("%s has an unsupported URL scheme; use https://, http:// or host[:port]", label)
	}
	hostPart = strings.TrimRight(hostPart, "/")
	if hostPart == "" {
		return fmt.Errorf("%s is missing a host name", label)
	}
	if strings.Contains(hostPart, "/") {
		return fmt.Errorf("%s must contain only a host and optional port, without a path", label)
	}
	if strings.Contains(hostPart, "..") {
		return fmt.Errorf("%s has an invalid host name", label)
	}
	host := hostPart
	port := ""
	if strings.HasPrefix(hostPart, "[") {
		end := strings.Index(hostPart, "]")
		if end < 0 {
			return fmt.Errorf("%s has an invalid IPv6 host", label)
		}
		host = hostPart[1:end]
		remainder := hostPart[end+1:]
		if remainder != "" {
			if !strings.HasPrefix(remainder, ":") || len(remainder) == 1 {
				return fmt.Errorf("%s has an invalid IPv6 port", label)
			}
			port = remainder[1:]
		}
	} else {
		if strings.Count(hostPart, ":") > 1 {
			return fmt.Errorf("%s has an invalid host name or port", label)
		}
		if colon := strings.Index(hostPart, ":"); colon >= 0 {
			host = hostPart[:colon]
			port = hostPart[colon+1:]
			if port == "" {
				return fmt.Errorf("%s has an empty port", label)
			}
		}
	}
	if host == "" {
		return fmt.Errorf("%s is missing a host name", label)
	}
	for _, r := range host {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' || r == ':') {
			return fmt.Errorf("%s contains an invalid host character %q", label, r)
		}
	}
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return fmt.Errorf("%s has an invalid port %q", label, port)
		}
	}
	return nil
}

func validateProjectPathValue(value, label string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s must not be empty", label)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("%s must not start or end with whitespace", label)
	}
	if hasWhitespaceOrControl(value) {
		return fmt.Errorf("%s contains whitespace or control characters", label)
	}
	if strings.ContainsAny(value, "\\?#@:") {
		return fmt.Errorf("%s contains unsupported characters", label)
	}
	trimmed := strings.Trim(value, "/")
	if trimmed == "" {
		return fmt.Errorf("%s must contain at least one path segment", label)
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("%s contains an invalid path segment", label)
		}
	}
	return nil
}

func validateValuesFilesInput(files []string, label string) error {
	for idx, file := range files {
		if err := validateExistingFile(file, fmt.Sprintf("%s entry %d", label, idx+1)); err != nil {
			return err
		}
	}
	return nil
}

func validateImagePullSecretNames(names []string) error {
	for idx, name := range names {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("-s/--imagePullSecrets entry %d is empty", idx+1)
		}
		if strings.TrimSpace(name) != name || len(name) > 253 || !dns1123SubdomainPattern.MatchString(name) {
			return fmt.Errorf("-s/--imagePullSecrets entry %q is not a valid Kubernetes secret name", name)
		}
	}
	return nil
}

func validateHelmReleaseName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("-d/--deployment is required for helm")
	}
	if strings.TrimSpace(name) != name || len(name) > 53 || !dns1123SubdomainPattern.MatchString(name) {
		return fmt.Errorf("-d/--deployment %q is not a valid Helm release name (lowercase DNS-1123 subdomain, maximum 53 characters)", name)
	}
	return nil
}

func validateNamespaceName(namespace string) error {
	if strings.TrimSpace(namespace) == "" {
		return errors.New("-n/--namespace must not be empty")
	}
	if strings.TrimSpace(namespace) != namespace || len(namespace) > 63 || !dns1123LabelPattern.MatchString(namespace) {
		return fmt.Errorf("-n/--namespace %q is not a valid Kubernetes namespace name", namespace)
	}
	return nil
}

func validateChartVersionValue(version string, set bool) error {
	if !set && strings.TrimSpace(version) == "" {
		return nil
	}
	if strings.TrimSpace(version) == "" {
		return errors.New("-v/--chart-version must not be empty when provided")
	}
	if strings.TrimSpace(version) != version {
		return errors.New("-v/--chart-version must not start or end with whitespace")
	}
	if hasWhitespaceOrControl(version) {
		return errors.New("-v/--chart-version must not contain whitespace or control characters")
	}
	if strings.ContainsAny(version, `/\`) || strings.HasPrefix(version, "-") || strings.Contains(version, "..") {
		return fmt.Errorf("-v/--chart-version %q is not a valid Helm chart version", version)
	}
	return nil
}

func validateChartRegistryValue(registry string) error {
	if strings.TrimSpace(registry) == "" {
		if registry != "" {
			return errors.New("-r/--registry must not contain only whitespace")
		}
		return nil
	}
	if strings.TrimSpace(registry) != registry {
		return errors.New("-r/--registry must not start or end with whitespace")
	}
	if hasWhitespaceOrControl(registry) {
		return errors.New("-r/--registry must not contain whitespace or control characters")
	}
	lower := strings.ToLower(registry)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "oci://") {
		return errors.New("-r/--registry must start with https://, http:// or oci://")
	}
	parsed, err := url.Parse(registry)
	if err != nil {
		return fmt.Errorf("-r/--registry is not a valid URL: %w", err)
	}
	if parsed.User != nil {
		return errors.New("-r/--registry must not contain credentials")
	}
	if parsed.Host == "" {
		return errors.New("-r/--registry is missing a host name")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("-r/--registry must not contain a query or fragment")
	}
	if strings.EqualFold(parsed.Scheme, "oci") && strings.Trim(parsed.Path, "/") == "" {
		return errors.New("-r/--registry OCI URL must include the chart path (for example oci://registry/charts/chartname)")
	}
	return nil
}

func validateChartPathForRemote(chartPath string) error {
	if chartPath == "." || strings.TrimSpace(chartPath) == "" {
		return nil
	}
	if strings.TrimSpace(chartPath) != chartPath {
		return errors.New("-c/--chart must not start or end with whitespace")
	}
	if hasWhitespaceOrControl(chartPath) {
		return errors.New("-c/--chart must not contain whitespace or control characters for remote charts")
	}
	if strings.ContainsAny(chartPath, `\\`) || strings.HasPrefix(chartPath, "/") || strings.HasSuffix(chartPath, "/") {
		return fmt.Errorf("-c/--chart %q is not a valid remote chart path", chartPath)
	}
	for _, segment := range strings.Split(chartPath, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("-c/--chart %q contains an invalid path segment", chartPath)
		}
	}
	return nil
}

func validateHideRegistriesInput(patterns []string) error {
	_, errs := compileHideRegistryRegexps(patterns)
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func validatePackageInputs(in packageInputs) error {
	if _, _, err := internal.ResolveTargetPlatform(in.TargetOS, in.TargetArch, in.TargetOSSet, in.TargetArchSet); err != nil {
		return err
	}
	chartPath := in.ChartPath
	if strings.TrimSpace(chartPath) == "" {
		return errors.New("-c/--chart is required (folder path or remote chart path when -r is used)")
	}
	if hasControlCharacters(chartPath) {
		return errors.New("-c/--chart contains control characters")
	}
	if err := validateChartRegistryValue(in.ChartRegistry); err != nil {
		return err
	}
	if err := validateChartVersionValue(in.ChartVersion, in.ChartVersionSet); err != nil {
		return err
	}
	registry := strings.TrimSpace(in.ChartRegistry)
	if isRemoteChartArchiveURL(chartPath) {
		if registry != "" {
			return errors.New("-r/--registry cannot be combined with an HTTPS chart archive -c/--chart URL")
		}
	} else if registry == "" {
		stat, err := os.Stat(chartPath)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("-c/--chart %q does not exist", chartPath)
			}
			return fmt.Errorf("cannot access -c/--chart %q: %w", chartPath, err)
		}
		if stat.IsDir() {
			// Local unpacked chart folder.
		} else if stat.Mode().IsRegular() {
			lower := strings.ToLower(chartPath)
			if !strings.HasSuffix(lower, ".tgz") && !strings.HasSuffix(lower, ".tar.gz") && !internal.IsHelmfileInput(chartPath) {
				return fmt.Errorf("-c/--chart %q must be a chart folder, .tgz or .tar.gz archive, or a local Helmfile YAML file", chartPath)
			}
		} else {
			return fmt.Errorf("-c/--chart %q is not a directory or chart archive", chartPath)
		}
	} else {
		lower := strings.ToLower(registry)
		if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
			if chartPath == "." {
				return errors.New("-c/--chart must name the chart in the repository when -r/--registry is an https:// or http:// URL")
			}
		}
		if err := validateChartPathForRemote(chartPath); err != nil {
			return err
		}
	}
	if err := validateValuesFilesInput(in.ValuesFiles, "-f/--values"); err != nil {
		return err
	}
	if strings.TrimSpace(in.NamespacesFile) != "" {
		if err := validateExistingFile(in.NamespacesFile, "--namespaces"); err != nil {
			return err
		}
		if _, _, err := internal.LoadNamespacesFile(in.NamespacesFile); err != nil {
			return fmt.Errorf("--namespaces %q: %w", in.NamespacesFile, err)
		}
	}
	if err := validateHideRegistriesInput(in.HideRegistries); err != nil {
		return err
	}
	return nil
}

func validateDestroyInputs(in destroyInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodpkg, .kodoci or .kodapp file)")
	}
	lower := strings.ToLower(strings.TrimSpace(in.PackagePath))
	if !strings.HasSuffix(lower, ".kodpkg") && !strings.HasSuffix(lower, ".kodoci") && !strings.HasSuffix(lower, ".kodapp") {
		return fmt.Errorf("-p/--package %q must end with .kodpkg, .kodoci or .kodapp", in.PackagePath)
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodpkg", ".kodoci", ".kodapp"); err != nil {
		return err
	}
	deploymentNameAllowedEmpty := strings.HasSuffix(lower, ".kodapp") || strings.HasSuffix(lower, ".kodoci")
	if !deploymentNameAllowedEmpty && strings.HasSuffix(lower, ".kodpkg") {
		if packageType, typeErr := internal.KodpkgPackageType(in.PackagePath); typeErr == nil && packageType == "helmfile" {
			deploymentNameAllowedEmpty = true
		}
	}
	if !(deploymentNameAllowedEmpty && strings.TrimSpace(in.DeploymentName) == "") {
		if err := validateHelmReleaseName(in.DeploymentName); err != nil {
			return err
		}
	}
	if err := validateNamespaceName(in.Namespace); err != nil {
		return err
	}
	if err := validateValuesFilesInput(in.ValuesFiles, "-f/--values"); err != nil {
		return err
	}
	return nil
}

func validatePopulateInputs(in populateInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodpkg or .kodoci file)")
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(in.PackagePath)), ".kodapp") {
		return errors.New(".kodapp is a deployment record; kod populate expects a .kodpkg or .kodoci input")
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodpkg", ".kodoci"); err != nil {
		return err
	}
	if strings.TrimSpace(in.RegistryURL) == "" {
		return errors.New("-r/--registry is required for kod populate")
	}
	if err := validateRegistryURLValue(in.RegistryURL, "-r/--registry"); err != nil {
		return err
	}
	if strings.TrimSpace(in.ProjectFolder) != "" {
		if err := validateProjectPathValue(in.ProjectFolder, "-j/--project"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(in.OutputPath) != "" {
		if err := validateOutputPath(in.OutputPath, "-o/--output", ".kodapp", false); err != nil {
			return err
		}
	}
	return nil
}

func validateDeployInputs(in deployInputs) error {
	if _, _, err := internal.ResolveTargetPlatform(in.TargetOS, in.TargetArch, in.TargetOSSet, in.TargetArchSet); err != nil {
		return err
	}
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodpkg, .kodoci or .kodapp file)")
	}
	lower := strings.ToLower(strings.TrimSpace(in.PackagePath))
	isKodapp := strings.HasSuffix(lower, ".kodapp")
	if !isKodapp && !strings.HasSuffix(lower, ".kodpkg") && !strings.HasSuffix(lower, ".kodoci") {
		return fmt.Errorf("-p/--package %q must end with .kodpkg, .kodoci or .kodapp", in.PackagePath)
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodpkg", ".kodoci", ".kodapp"); err != nil {
		return err
	}
	deploymentNameAllowedEmpty := strings.HasSuffix(lower, ".kodapp") || strings.HasSuffix(lower, ".kodoci")
	if !deploymentNameAllowedEmpty && strings.HasSuffix(lower, ".kodpkg") {
		if packageType, typeErr := internal.KodpkgPackageType(in.PackagePath); typeErr == nil && packageType == "helmfile" {
			deploymentNameAllowedEmpty = true
		}
	}
	if !(deploymentNameAllowedEmpty && strings.TrimSpace(in.DeploymentName) == "") {
		if err := validateHelmReleaseName(in.DeploymentName); err != nil {
			return err
		}
	}
	if err := validateNamespaceName(in.Namespace); err != nil {
		return err
	}
	if !isKodapp && strings.TrimSpace(in.RegistryURL) == "" {
		return errors.New("-r/--registry is required when deploying a .kodpkg or .kodoci file")
	}
	if strings.TrimSpace(in.RegistryURL) != "" {
		if err := validateRegistryURLValue(in.RegistryURL, "-r/--registry"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(in.ProjectFolder) != "" {
		if err := validateProjectPathValue(in.ProjectFolder, "-j/--project"); err != nil {
			return err
		}
	}
	if err := validateValuesFilesInput(in.ValuesFiles, "-f/--values"); err != nil {
		return err
	}
	if err := validateImagePullSecretNames(in.AdditionalImagePullSecrets); err != nil {
		return err
	}
	return nil
}

func validateUnpackInputs(packagePath string) error {
	if strings.TrimSpace(packagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodpkg or .kodoci file)")
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(packagePath)), ".kodapp") {
		return errors.New(".kodapp is a deployment record; use kod deploy -p <file.kodapp>")
	}
	return validateExistingFile(packagePath, "-p/--package", ".kodpkg", ".kodoci")
}

func validateOCIPackInputs(in ociPackInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to an existing .kodpkg)")
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodpkg"); err != nil {
		return err
	}
	if strings.TrimSpace(in.OutputPath) != "" {
		if err := validateOutputPath(in.OutputPath, "-o/--output", ".kodoci", false); err != nil {
			return err
		}
	}
	if in.ArchSet || strings.TrimSpace(in.Arch) != "" {
		if strings.TrimSpace(in.Arch) == "" {
			return errors.New("--arch must not be empty when provided")
		}
		if err := internal.ValidateOCIArchitecture(in.Arch); err != nil {
			return fmt.Errorf("invalid --arch value: %w", err)
		}
	}
	return nil
}

func validateOCIUnpackInputs(in ociUnpackInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodoci file)")
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodoci"); err != nil {
		return err
	}
	if err := validateOptionalDirectory(in.OutputDir, "-o/--output"); err != nil {
		return err
	}
	return nil
}

func validateOCIPushInputs(in ociPushInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodoci file)")
	}
	if err := validateExistingFile(in.PackagePath, "-p/--package", ".kodoci"); err != nil {
		return err
	}
	if in.ArgCount != 1 {
		return errors.New("provide exactly one destination reference: registry/repo:tag")
	}
	if err := internal.ValidateOCIPushReference(in.DestinationRef); err != nil {
		return fmt.Errorf("invalid destination reference: %w", err)
	}
	if err := internal.ValidateRegistryConfigPath(in.RegistryConfig); err != nil {
		return err
	}
	return nil
}

func validateOCIPullInputs(in ociPullInputs) error {
	if in.ArgCount != 1 {
		return errors.New("provide exactly one source reference: registry/repo[:tag|@sha256:digest]")
	}
	if err := internal.ValidateOCIPullReference(in.SourceRef); err != nil {
		return fmt.Errorf("invalid source reference: %w", err)
	}
	if err := internal.ValidateRegistryConfigPath(in.RegistryConfig); err != nil {
		return err
	}
	if strings.TrimSpace(in.OutputPath) != "" {
		if err := validateOutputPath(in.OutputPath, "-o/--output", ".kodoci", true); err != nil {
			return err
		}
	}
	return nil
}

func validateOCIInspectInputs(in ociInspectInputs) error {
	if strings.TrimSpace(in.PackagePath) == "" {
		return errors.New("-p/--package is required (path to a .kodoci file)")
	}
	return validateExistingFile(in.PackagePath, "-p/--package", ".kodoci")
}
