/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"kod/internal/supplychain"
	"kod/types"

	"gopkg.in/yaml.v3"
)

const (
	ZotPinnedVersion = "v2.1.24"

	zotArchivePrefix  = "kod-zot-"
	zotManifestName   = "kod-zot.yaml"
	zotInstallName    = "install.sh"
	zotConfigTemplate = "config/zot-config.json.template"

	zotDefaultListen       = "127.0.0.1"
	zotDefaultPort         = 5000
	zotDefaultPrefix       = "/usr/local"
	zotDefaultConfig       = "/etc/zot"
	zotDefaultData         = "/var/lib/zot"
	zotDefaultValidityDays = 825
)

//go:embed zotinstall.sh zotconfig.json.tmpl
var zotAssetFS embed.FS

// ZotPackageOptions controls Zot package creation.
type ZotPackageOptions struct {
	Local              bool
	ZotPath            string
	ZliPath            string
	Format             string
	Output             string
	KodVersion         string
	Fetch              func(ctx context.Context, url string) ([]byte, error)
	LookPath           func(string) (string, error)
	ValidateBinary     func(data []byte, osName, archName string) error
	SignatureAlgorithm string
	SigningKeys        *supplychain.SigningKeys
}

// ZotPackageResult describes a created Zot package.
type ZotPackageResult struct {
	OutputPath string
	RootName   string
	Manifest   types.ZotManifest
}

// ZotDeployOptions controls install.sh invocation by deploy-zot.
type ZotDeployOptions struct {
	Prefix         string
	Listen         string
	Port           int
	ConfigDir      string
	DataDir        string
	TLSDir         string
	SANs           []string
	CertFile       string
	KeyFile        string
	HtpasswdFile   string
	ValidityDays   int
	RegenerateCert bool
	Upgrade        bool
}

func zotAssetURLs() (serverURL, cliURL, checksumsURL, licenceURL string) {
	base := "https://github.com/project-zot/zot/releases/download/" + ZotPinnedVersion
	return base + "/zot-linux-amd64",
		base + "/zli-linux-amd64",
		base + "/checksums.sha256.txt",
		"https://raw.githubusercontent.com/project-zot/zot/" + ZotPinnedVersion + "/LICENSE"
}

func PackageZot(ctx context.Context, opts ZotPackageOptions) (*ZotPackageResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Format == "" {
		opts.Format = ToolsFormatTarXz
	}
	format, err := NormalizeToolsFormat(opts.Format)
	if err != nil {
		return nil, err
	}
	if opts.KodVersion == "" {
		opts.KodVersion = "v0.0.0"
	}
	if opts.Fetch == nil {
		opts.Fetch = defaultToolsFetch
	}
	if opts.LookPath == nil {
		opts.LookPath = exec.LookPath
	}
	if opts.ValidateBinary == nil {
		opts.ValidateBinary = validateToolsBinaryPlatform
	}
	if opts.SigningKeys == nil {
		keys, err := supplychain.PrepareSigning(opts.SignatureAlgorithm)
		if err != nil {
			return nil, err
		}
		opts.SigningKeys = keys
	}

	rootName := fmt.Sprintf("%s%s-linux-amd64", zotArchivePrefix, sanitiseToolsVersion(opts.KodVersion))
	outputPath := opts.Output
	if outputPath == "" {
		outputPath = "./" + rootName + "." + format
	}
	if info, statErr := os.Stat(outputPath); statErr == nil && info.IsDir() {
		return nil, fmt.Errorf("output path %q is a directory; provide a file path", outputPath)
	}

	stageParent, err := os.MkdirTemp("", "kod-package-zot-")
	if err != nil {
		return nil, fmt.Errorf("creating staging directory: %w", err)
	}
	defer os.RemoveAll(stageParent)
	stageRoot := filepath.Join(stageParent, rootName)
	for _, dir := range []string{filepath.Join(stageRoot, "bin"), filepath.Join(stageRoot, "config"), filepath.Join(stageRoot, "licences", "zot")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("creating staging layout: %w", err)
		}
	}

	serverURL, cliURL, checksumsURL, licenceURL := zotAssetURLs()
	needDownload := (!opts.Local && opts.ZotPath == "") || (!opts.Local && opts.ZliPath == "")
	var checksumData []byte
	if needDownload {
		checksumData, err = opts.Fetch(ctx, checksumsURL)
		if err != nil {
			return nil, fmt.Errorf("downloading Zot checksums from %s: %w", checksumsURL, err)
		}
	}

	serverBinary, serverWarnings, err := stageZotBinary(ctx, opts, "zot", "bin/zot", opts.ZotPath, serverURL, "zot-linux-amd64", checksumData, stageRoot)
	if err != nil {
		return nil, err
	}
	cliBinary, cliWarnings, err := stageZotBinary(ctx, opts, "zli", "bin/zli", opts.ZliPath, cliURL, "zli-linux-amd64", checksumData, stageRoot)
	if err != nil {
		return nil, err
	}

	templateData, err := zotAssetFS.ReadFile("zotconfig.json.tmpl")
	if err != nil {
		return nil, fmt.Errorf("reading embedded Zot config template: %w", err)
	}
	if err := writeStagedToolsFile(stageRoot, zotConfigTemplate, templateData, 0o644); err != nil {
		return nil, err
	}
	installData, err := zotAssetFS.ReadFile("zotinstall.sh")
	if err != nil {
		return nil, fmt.Errorf("reading embedded Zot installer: %w", err)
	}
	installScript := strings.ReplaceAll(string(installData), "@ZOT_VERSION@", ZotPinnedVersion)
	if err := writeStagedToolsFile(stageRoot, zotInstallName, []byte(installScript), 0o755); err != nil {
		return nil, err
	}

	var licenceRel string
	var licenceWarnings []string
	if opts.Local || (opts.ZotPath != "" && opts.ZliPath != "") {
		licenceRel, err = stageEmbeddedToolsLicence(stageRoot, "zot", "Apache-2.0")
		if err != nil {
			return nil, err
		}
	} else {
		licenceData, fetchErr := opts.Fetch(ctx, licenceURL)
		if fetchErr == nil && len(strings.TrimSpace(string(licenceData))) > 0 {
			licenceRel, err = writeStagedToolsLicence(stageRoot, "zot", "LICENSE", licenceData)
			if err != nil {
				return nil, err
			}
		} else {
			licenceRel, err = stageEmbeddedToolsLicence(stageRoot, "zot", "Apache-2.0")
			if err != nil {
				return nil, err
			}
			licenceWarnings = append(licenceWarnings, "upstream Zot licence URL was unavailable; embedded canonical Apache-2.0 text used")
		}
	}

	manifest := types.ZotManifest{
		Format:             types.KodZotFormat,
		FormatVersion:      types.KodZotFormatVersion,
		Platform:           types.ZotPlatform{OS: "linux", Arch: "amd64"},
		SignatureAlgorithm: opts.SigningKeys.Scheme,
		Zot: types.ZotVersion{
			Version: ZotPinnedVersion,
			Server:  serverBinary,
			CLI:     cliBinary,
		},
		Config: types.ZotConfig{
			Template: zotConfigTemplate,
			Defaults: types.ZotConfigDefaults{
				ListenAddress: zotDefaultListen,
				Port:          zotDefaultPort,
				StorageRoot:   zotDefaultData,
				TLSCert:       "/etc/zot/tls/server.crt",
				TLSKey:        "/etc/zot/tls/server.key",
			},
		},
		Licences: types.ZotLicences{
			Detected: []string{"Apache-2.0"},
			Files:    []string{licenceRel},
			Warnings: append(append([]string(nil), serverWarnings...), append(cliWarnings, licenceWarnings...)...),
		},
	}
	manifestBytes, err := yaml.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encoding Zot manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stageRoot, zotManifestName), manifestBytes, 0o644); err != nil {
		return nil, fmt.Errorf("writing Zot manifest: %w", err)
	}
	components := []supplychain.SBOMComponent{
		{Kind: "tool", Name: "zot", Version: ZotPinnedVersion, License: "Apache-2.0", PURL: "pkg:generic/zot@" + ZotPinnedVersion, SHA256: serverBinary.SHA256, Comment: "source=" + serverBinary.Source},
		{Kind: "tool", Name: "zli", Version: ZotPinnedVersion, License: "Apache-2.0", PURL: "pkg:generic/zli@" + ZotPinnedVersion, SHA256: cliBinary.SHA256, Comment: "source=" + cliBinary.Source},
	}
	sbomPath, sbomBytes, err := supplychain.WriteSPDXSBOM(stageRoot, supplychain.SBOMInput{
		Name:               "kod-zot",
		Version:            opts.KodVersion,
		Platform:           "linux-amd64",
		PackageType:        types.KodZotFormat,
		GenerationContext:  "zot",
		ToolVersion:        opts.KodVersion,
		SignatureAlgorithm: opts.SigningKeys.Scheme,
		Components:         components,
		KnownUnknowns:      []string{"upstream-release-signatures"},
	})
	if err != nil {
		return nil, fmt.Errorf("writing Zot SBOM: %w", err)
	}
	if _, err := supplychain.WriteSumfile(stageRoot); err != nil {
		return nil, fmt.Errorf("writing Zot sumfile: %w", err)
	}
	if err := writeToolsArchive(ctx, stageRoot, rootName, outputPath, format); err != nil {
		return nil, err
	}
	if err := supplychain.SignArchiveArtifacts(outputPath, sbomPath, sbomBytes, opts.SigningKeys, time.Now().UTC()); err != nil {
		_ = os.Remove(outputPath)
		_ = os.Remove(outputPath + ".sha256")
		_ = os.Remove(outputPath + ".sig.json")
		_ = os.Remove(outputPath + ".sbom.sig.json")
		return nil, fmt.Errorf("signing Zot archive: %w", err)
	}
	return &ZotPackageResult{OutputPath: outputPath, RootName: rootName, Manifest: manifest}, nil
}

func stageZotBinary(ctx context.Context, opts ZotPackageOptions, name, stagedPath, explicitPath, downloadURL, assetName string, checksumData []byte, stageRoot string) (types.ZotBinary, []string, error) {
	useLocal := opts.Local || explicitPath != ""
	if useLocal {
		src := explicitPath
		if src == "" {
			resolved, err := opts.LookPath(name)
			if err != nil {
				return types.ZotBinary{}, nil, fmt.Errorf("required local Zot binary %q was not found on PATH: %w", name, err)
			}
			src = resolved
		}
		info, err := os.Stat(src)
		if err != nil {
			return types.ZotBinary{}, nil, fmt.Errorf("inspecting local Zot binary %q at %s: %w", name, src, err)
		}
		if !info.Mode().IsRegular() {
			return types.ZotBinary{}, nil, fmt.Errorf("local Zot binary %q at %s is not a regular file", name, src)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return types.ZotBinary{}, nil, fmt.Errorf("reading local Zot binary %q: %w", name, err)
		}
		if err := opts.ValidateBinary(data, "linux", "amd64"); err != nil {
			return types.ZotBinary{}, nil, fmt.Errorf("local Zot binary %q at %s is not a valid linux-amd64 binary: %w", name, src, err)
		}
		if err := writeStagedToolsFile(stageRoot, stagedPath, data, 0o755); err != nil {
			return types.ZotBinary{}, nil, err
		}
		return types.ZotBinary{
			Path:             stagedPath,
			Source:           "local",
			ChecksumVerified: false,
			SHA256:           sha256Hex(data),
			Licence:          "Apache-2.0",
		}, nil, nil
	}

	payload, err := opts.Fetch(ctx, downloadURL)
	if err != nil {
		return types.ZotBinary{}, nil, fmt.Errorf("downloading Zot %s from %s: %w", name, downloadURL, err)
	}
	expected, err := parseToolsChecksum(checksumData, assetName)
	if err != nil {
		return types.ZotBinary{}, nil, fmt.Errorf("reading Zot checksum for %s: %w", name, err)
	}
	actual := sha256Hex(payload)
	if !strings.EqualFold(actual, expected) {
		return types.ZotBinary{}, nil, fmt.Errorf("checksum mismatch for Zot %s: expected %s, got %s", name, expected, actual)
	}
	if err := opts.ValidateBinary(payload, "linux", "amd64"); err != nil {
		return types.ZotBinary{}, nil, fmt.Errorf("downloaded Zot %s is not a valid linux-amd64 binary: %w", name, err)
	}
	if err := writeStagedToolsFile(stageRoot, stagedPath, payload, 0o755); err != nil {
		return types.ZotBinary{}, nil, err
	}
	return types.ZotBinary{
		Path:             stagedPath,
		Source:           "download",
		SourceURL:        downloadURL,
		SourceChecksum:   strings.ToLower(expected),
		ChecksumVerified: true,
		SHA256:           actual,
		Licence:          "Apache-2.0",
	}, nil, nil
}

func UnpackZot(packagePath, outputDir string) (string, error) {
	return UnpackZotWithTrustAnchor(packagePath, outputDir, "")
}

func UnpackZotWithTrustAnchor(packagePath, outputDir, trustAnchorPath string) (string, error) {
	if strings.TrimSpace(packagePath) == "" {
		return "", fmt.Errorf("Zot package path must not be empty")
	}
	if _, err := DetectToolsArchive(packagePath); err != nil {
		return "", err
	}
	if _, err := VerifyZotArchive(packagePath, trustAnchorPath); err != nil {
		return "", err
	}
	if outputDir == "" {
		outputDir = "."
	}
	if info, err := os.Stat(outputDir); err == nil && !info.IsDir() {
		return "", fmt.Errorf("output path %q is not a directory", outputDir)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", fmt.Errorf("creating output directory: %w", err)
	}
	tempDir, err := os.MkdirTemp("", "kod-unpack-zot-")
	if err != nil {
		return "", fmt.Errorf("creating temporary directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if err := extractToolsArchiveSafe(context.Background(), packagePath, tempDir); err != nil {
		return "", err
	}
	rootPath, _, err := findAndValidateZotRoot(tempDir)
	if err != nil {
		return "", err
	}
	rootName := filepath.Base(rootPath)
	dest := filepath.Join(outputDir, rootName)
	if _, err := os.Lstat(dest); err == nil {
		return "", fmt.Errorf("destination %q already exists; refusing to overwrite", dest)
	}
	if err := copyToolsTree(rootPath, dest); err != nil {
		return "", fmt.Errorf("copying extracted Zot package: %w", err)
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	return absDest, nil
}

func DeployZot(ctx context.Context, packagePath string, opts ZotDeployOptions, stdout, stderr io.Writer) error {
	return DeployZotWithTrustAnchor(ctx, packagePath, opts, "", stdout, stderr)
}

func DeployZotWithTrustAnchor(ctx context.Context, packagePath string, opts ZotDeployOptions, trustAnchorPath string, stdout, stderr io.Writer) error {
	if strings.TrimSpace(packagePath) == "" {
		return fmt.Errorf("Zot package path must not be empty")
	}
	if _, err := DetectToolsArchive(packagePath); err != nil {
		return err
	}
	if _, err := VerifyZotArchive(packagePath, trustAnchorPath); err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp("", "kod-deploy-zot-")
	if err != nil {
		return fmt.Errorf("creating temporary directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if err := extractToolsArchiveSafe(ctx, packagePath, tempDir); err != nil {
		return err
	}
	rootPath, _, err := findAndValidateZotRoot(tempDir)
	if err != nil {
		return err
	}
	scriptPath := filepath.Join(rootPath, zotInstallName)
	var args []string
	if opts.Prefix != "" {
		args = append(args, "--prefix", opts.Prefix)
	}
	if opts.Listen != "" {
		args = append(args, "--listen", opts.Listen)
	}
	if opts.Port != 0 {
		args = append(args, "--port", fmt.Sprintf("%d", opts.Port))
	}
	if opts.ConfigDir != "" {
		args = append(args, "--config-dir", opts.ConfigDir)
	}
	if opts.DataDir != "" {
		args = append(args, "--data-dir", opts.DataDir)
	}
	if opts.TLSDir != "" {
		args = append(args, "--tls-dir", opts.TLSDir)
	}
	for _, san := range opts.SANs {
		args = append(args, "--san", san)
	}
	if opts.CertFile != "" {
		args = append(args, "--cert", opts.CertFile)
	}
	if opts.KeyFile != "" {
		args = append(args, "--key", opts.KeyFile)
	}
	if opts.HtpasswdFile != "" {
		args = append(args, "--htpasswd", opts.HtpasswdFile)
	}
	if opts.ValidityDays != 0 {
		args = append(args, "--validity-days", fmt.Sprintf("%d", opts.ValidityDays))
	}
	if opts.RegenerateCert {
		args = append(args, "--regenerate-cert")
	}
	if opts.Upgrade {
		args = append(args, "--upgrade")
	}
	cmd := exec.CommandContext(ctx, scriptPath, args...)
	cmd.Dir = rootPath
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	ConfigureHookCommand(cmd)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running %s: %w", zotInstallName, err)
	}
	return nil
}

func findAndValidateZotRoot(destDir string) (string, *types.ZotManifest, error) {
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return "", nil, err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return "", nil, fmt.Errorf("Zot package must contain exactly one top-level directory")
	}
	rootName := entries[0].Name()
	if !strings.HasPrefix(rootName, zotArchivePrefix) {
		return "", nil, fmt.Errorf("Zot package top-level directory %q does not start with %s", rootName, zotArchivePrefix)
	}
	rootPath := filepath.Join(destDir, rootName)
	manifest, err := validateZotRoot(rootPath)
	if err != nil {
		return "", nil, err
	}
	return rootPath, manifest, nil
}

func validateZotRoot(rootPath string) (*types.ZotManifest, error) {
	installInfo, err := os.Lstat(filepath.Join(rootPath, zotInstallName))
	if err != nil {
		return nil, fmt.Errorf("Zot package is missing %s: %w", zotInstallName, err)
	}
	if !installInfo.Mode().IsRegular() || installInfo.Mode().Perm()&0o111 == 0 {
		return nil, fmt.Errorf("%s must be a regular executable file", zotInstallName)
	}
	manifestData, err := os.ReadFile(filepath.Join(rootPath, zotManifestName))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", zotManifestName, err)
	}
	var manifest types.ZotManifest
	if err := yaml.Unmarshal(manifestData, &manifest); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", zotManifestName, err)
	}
	if manifest.Format != types.KodZotFormat {
		return nil, fmt.Errorf("unexpected Zot manifest format %q", manifest.Format)
	}
	if manifest.FormatVersion != types.KodZotFormatVersion {
		return nil, fmt.Errorf("unsupported Zot manifest formatVersion %q", manifest.FormatVersion)
	}
	if manifest.Platform.OS != "linux" || manifest.Platform.Arch != "amd64" {
		return nil, fmt.Errorf("unsupported Zot package platform %s-%s (supported: linux-amd64)", manifest.Platform.OS, manifest.Platform.Arch)
	}
	if manifest.Zot.Version == "" {
		return nil, fmt.Errorf("Zot manifest is missing the pinned version")
	}
	for label, binary := range map[string]types.ZotBinary{"server": manifest.Zot.Server, "cli": manifest.Zot.CLI} {
		expectedPath := "bin/zot"
		if label == "cli" {
			expectedPath = "bin/zli"
		}
		if binary.Path != expectedPath {
			return nil, fmt.Errorf("Zot %s has unexpected path %q", label, binary.Path)
		}
		binaryPath, err := toolsDestPath(rootPath, binary.Path)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(binaryPath)
		if err != nil {
			return nil, fmt.Errorf("Zot %s binary is missing: %w", label, err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return nil, fmt.Errorf("Zot %s binary must be a regular executable file", label)
		}
		hash, err := hashToolsFile(binaryPath)
		if err != nil {
			return nil, fmt.Errorf("hashing Zot %s binary: %w", label, err)
		}
		if !strings.EqualFold(hash, binary.SHA256) {
			return nil, fmt.Errorf("Zot %s SHA-256 mismatch: manifest %s, file %s", label, binary.SHA256, hash)
		}
	}
	templatePath, err := toolsDestPath(rootPath, zotConfigTemplate)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(templatePath); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("Zot config template is missing or not regular")
	}
	for _, licenceFile := range manifest.Licences.Files {
		clean, err := cleanToolsArchivePath(licenceFile)
		if err != nil {
			return nil, err
		}
		if clean != licenceFile || !strings.HasPrefix(clean, "licences/zot/") {
			return nil, fmt.Errorf("unexpected Zot licence path %q", licenceFile)
		}
		licencePath, err := toolsDestPath(rootPath, clean)
		if err != nil {
			return nil, err
		}
		if info, err := os.Lstat(licencePath); err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Zot licence file is missing or not regular: %q", licenceFile)
		}
	}
	err = filepath.WalkDir(rootPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		base := strings.ToLower(d.Name())
		if strings.HasSuffix(base, ".key") || base == "htpasswd" || base == "ca.crt" || base == "server.crt" {
			return fmt.Errorf("Zot package must not contain certificate, key or credential material: %s", filepath.Base(p))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &manifest, nil
}
