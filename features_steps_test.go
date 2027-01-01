/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"kod/internal"
	"kod/internal/archiveutil"
	"kod/types"

	"github.com/cucumber/godog"
	"gopkg.in/yaml.v3"
)

type workflowScenarioState struct {
	fixture          string
	chartRoot        string
	hints            types.HintsFile
	containers       []types.ContainerImage
	imageRegistry    string
	imageRepo        string
	imageTag         string
	imageDigest      string
	allowLatest      bool
	validationErr    error
	archiveName      string
	recordedOS       string
	recordedArch     string
	deployTargetOS   string
	deployTargetArch string
	recordedName     string
	recordedPkgArch  string
	kodociPath       string
	layoutDir        string
	pkgBytes         []byte
	inspect          internal.OCIInspectResult
	layerDigest      string
	manifestDigest   string
	restoredPath     string
	archivePath      string
	appExtracted     internal.ExtractedKodApp
	appRoot          string
	registryRef      string
	targetOSValue    string
	malformedPath    string
	cleanup          []string
	orasPkgPath      string
	orasOutPath      string
}

var workflowState workflowScenarioState

func (s *workflowScenarioState) tempDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	s.cleanup = append(s.cleanup, dir)
	return dir, nil
}

func resetWorkflowState() {
	for _, path := range workflowState.cleanup {
		_ = os.RemoveAll(path)
	}
	workflowState = workflowScenarioState{}
}

func InitializeWorkflowSteps(ctx *godog.ScenarioContext) {
	ctx.BeforeScenario(func(*godog.Scenario) { resetWorkflowState() })
	ctx.AfterScenario(func(*godog.Scenario, error) { resetWorkflowState() })

	ctx.Step(`^the repository chart fixture "([^"]*)"$`, theRepositoryChartFixture)
	ctx.Step(`^I process the chart fixture into hints$`, iProcessChartFixtureIntoHints)
	ctx.Step(`^the processed hints file has format metadata$`, processedHintsHaveFormatMetadata)
	ctx.Step(`^the processed chart has at least (\d+) containers?$`, processedChartHasAtLeastContainers)
	ctx.Step(`^a container image "([^"]*)" "([^"]*)" tag "([^"]*)" digest "([^"]*)"$`, aContainerImage)
	ctx.Step(`^I validate the container tag policy without override$`, validateLatestPolicyWithoutOverride)
	ctx.Step(`^I validate the container tag policy with override$`, validateLatestPolicyWithOverride)
	ctx.Step(`^validation fails mentioning "([^"]*)"$`, validationFailsMentioning)
	ctx.Step(`^validation succeeds$`, validationSucceeds)
	ctx.Step(`^a container digest conflict from "([^"]*)" to "([^"]*)"$`, aContainerDigestConflict)
	ctx.Step(`^I validate the container digest conflict$`, validateContainerDigestConflictStep)
	ctx.Step(`^a package archive name "([^"]*)" for platform "([^"]*)" "([^"]*)"$`, aPackageArchiveNameForPlatform)
	ctx.Step(`^I apply the platform filename suffix$`, applyPlatformFilenameSuffix)
	ctx.Step(`^the archive filename is "([^"]*)"$`, archiveFilenameIs)
	ctx.Step(`^I validate deploy target "([^"]*)" "([^"]*)" for package "([^"]*)" "([^"]*)"$`, validateDeployTargetForPackage)
	ctx.Step(`^a deterministic \.kodoci fixture$`, aDeterministicKodociFixture)
	ctx.Step(`^I inspect the \.kodoci fixture$`, inspectKodociFixture)
	ctx.Step(`^the wrapper package is "([^"]*)" version "([^"]*)" architecture "([^"]*)"$`, wrapperPackageIs)
	ctx.Step(`^the wrapper layer digest matches$`, wrapperLayerDigestMatches)
	ctx.Step(`^I unpack the \.kodoci fixture$`, unpackKodociFixture)
	ctx.Step(`^the restored \.kodpkg bytes match the fixture$`, restoredBytesMatchFixture)
	ctx.Step(`^I tamper with the \.kodoci layer$`, tamperKodociLayer)
	ctx.Step(`^inspecting the \.kodoci fails$`, inspectingKodociFails)
	ctx.Step(`^a \.kodapp provenance fixture$`, aKodappProvenanceFixture)
	ctx.Step(`^I archive and extract the \.kodapp fixture$`, archiveAndExtractKodappFixture)
	ctx.Step(`^the extracted \.kodapp has arch "([^"]*)"$`, extractedKodappHasArch)
	ctx.Step(`^the local overlay maps "([^"]*)" to "([^"]*)"$`, localOverlayMaps)
	ctx.Step(`^the extracted provenance validates$`, extractedProvenanceValidates)
	ctx.Step(`^a registry reference "([^"]*)"$`, aRegistryReference)
	ctx.Step(`^I validate the OCI push reference$`, validateOCIPushReference)
	ctx.Step(`^I validate the OCI pull reference$`, validateOCIPullReference)
	ctx.Step(`^an invalid target OS "([^"]*)"$`, anInvalidTargetOS)
	ctx.Step(`^I validate the target OS$`, validateTargetOS)
	ctx.Step(`^a malformed \.kodoci file$`, aMalformedKodociFile)
	ctx.Step(`^I inspect the malformed \.kodoci file$`, inspectMalformedKodociFile)
	ctx.Step(`^inspection fails$`, inspectionFails)
	ctx.Step(`^a deterministic package fixture for ORAS$`, aDeterministicPackageFixtureForORAS)
	ctx.Step(`^I pack the package using ORAS$`, iPackThePackageUsingORAS)
	ctx.Step(`^the ORAS wrapper inspects as valid$`, theORASWrapperInspectsAsValid)
}

func theRepositoryChartFixture(name string) error {
	workflowState.fixture = name
	return nil
}

func iProcessChartFixtureIntoHints() error {
	chartRoot := filepath.Join("internal", "testdata", "charts", workflowState.fixture)
	abs, err := filepath.Abs(chartRoot)
	if err != nil {
		return err
	}
	result := types.HelmChartProcessingResult{}
	rootPackageFolder, _, err := internal.ProcessChartFolder(nil, "", true, abs, true, &result)
	if err != nil {
		return err
	}
	workflowState.chartRoot = rootPackageFolder
	workflowState.hints = result.HintsFile
	containerList := types.ContainerImageList{}
	internal.PopulateContainerList(&containerList, &result)
	workflowState.containers = containerList.Containers
	return nil
}

func processedHintsHaveFormatMetadata() error {
	if workflowState.hints.Format != types.KodHintsFormat || workflowState.hints.FormatVersion != types.KodHintsFormatVersion {
		return fmt.Errorf("hints format metadata = %q/%q, want %q/%q", workflowState.hints.Format, workflowState.hints.FormatVersion, types.KodHintsFormat, types.KodHintsFormatVersion)
	}
	return nil
}

func processedChartHasAtLeastContainers(min int) error {
	if len(workflowState.containers) < min {
		return fmt.Errorf("processed chart has %d containers, want at least %d", len(workflowState.containers), min)
	}
	return nil
}

func aContainerImage(registry, repository, tag, digest string) error {
	workflowState.imageRegistry = registry
	workflowState.imageRepo = repository
	workflowState.imageTag = tag
	workflowState.imageDigest = digest
	return nil
}

func imageRef() string {
	ref := workflowState.imageRegistry + "/" + workflowState.imageRepo
	if workflowState.imageTag != "" {
		ref += ":" + workflowState.imageTag
	}
	return ref
}

func validateLatestPolicyWithoutOverride() error {
	workflowState.validationErr = internal.ValidateContainerTagPolicy(imageRef(), workflowState.imageTag, workflowState.imageDigest, "1.37.0", false)
	return nil
}

func validateLatestPolicyWithOverride() error {
	workflowState.validationErr = internal.ValidateContainerTagPolicy(imageRef(), workflowState.imageTag, workflowState.imageDigest, "1.37.0", true)
	return nil
}

func validationFailsMentioning(text string) error {
	if workflowState.validationErr == nil {
		return fmt.Errorf("expected validation error mentioning %q, got nil", text)
	}
	if !strings.Contains(workflowState.validationErr.Error(), text) {
		return fmt.Errorf("error %q does not mention %q", workflowState.validationErr, text)
	}
	return nil
}

func validationSucceeds() error {
	if workflowState.validationErr != nil {
		return fmt.Errorf("expected validation success, got %v", workflowState.validationErr)
	}
	return nil
}

func aContainerDigestConflict(sourceDigest, destinationDigest string) error {
	workflowState.imageDigest = sourceDigest
	workflowState.recordedOS = destinationDigest
	return nil
}

func validateContainerDigestConflictStep() error {
	workflowState.validationErr = internal.ValidateContainerDigestConflict("docker.io/example/app:1.0.0", "registry.example/kod/containers/docker.io/example/app:1.0.0", workflowState.imageDigest, workflowState.recordedOS)
	return nil
}

func aPackageArchiveNameForPlatform(name, osName, arch string) error {
	workflowState.archiveName = name
	workflowState.recordedOS = osName
	workflowState.recordedArch = arch
	return nil
}

func applyPlatformFilenameSuffix() error {
	workflowState.archiveName = internal.ArchiveFilenameForPlatform(workflowState.archiveName, workflowState.recordedOS, workflowState.recordedArch)
	return nil
}

func archiveFilenameIs(expected string) error {
	if workflowState.archiveName != expected {
		return fmt.Errorf("archive filename = %q, want %q", workflowState.archiveName, expected)
	}
	return nil
}

func validateDeployTargetForPackage(targetOS, targetArch, packageArch, filename string) error {
	workflowState.validationErr = internal.ValidateDeployPlatform(packageArch, filename, targetOS, targetArch)
	return nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func buildMinimalKodpkgBytes() ([]byte, error) {
	dir, err := os.MkdirTemp("", "kod-minimal-kodpkg-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	top := "kod-demo-1.0.0"
	stageParent := filepath.Join(dir, "stage")
	root := filepath.Join(stageParent, top)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	content := []byte("format: kod-package\nformatVersion: \"1\"\narch: amd64\ntype: helm\nname: demo\nversion: 1.0.0\n")
	if err := os.WriteFile(filepath.Join(root, "kod-package.yaml"), content, 0o644); err != nil {
		return nil, err
	}
	archivePath := filepath.Join(dir, "minimal.kodpkg")
	if err := archiveutil.Create(context.Background(), archivePath, stageParent, top, "tar.xz"); err != nil {
		return nil, err
	}
	return os.ReadFile(archivePath)
}

func tarDirectoryToFile(sourceDir, outputPath string) error {
	file, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer file.Close()
	tw := tar.NewWriter(file)
	err = filepath.Walk(sourceDir, func(pathName string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(sourceDir, pathName)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() {
			return tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o755, Typeflag: tar.TypeDir})
		}
		data, err := os.ReadFile(pathName)
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

func buildDeterministicKodoci() error {
	dir, err := workflowState.tempDir("kod-godog-oci-*")
	if err != nil {
		return err
	}
	pkgBytes, err := buildMinimalKodpkgBytes()
	if err != nil {
		return err
	}
	layerHash := sha256.Sum256(pkgBytes)
	layerDigest := "sha256:" + hex.EncodeToString(layerHash[:])
	filename := "kod-demo-1.0.0-linux-amd64.kodpkg"
	annotations := map[string]string{
		"org.opencontainers.image.title":                      "kod-demo-1.0.0",
		"org.opencontainers.image.version":                    "1.0.0",
		"org.opencontainers.image.created":                    "2026-12-29T00:00:00Z",
		"com.bilberrysoftware.kod.oci.wrapperVersion":         internal.OCIWrapperVersion,
		"com.bilberrysoftware.kod.kodpkg.format":              "kodpkg",
		"com.bilberrysoftware.kod.kodpkg.formatVersion":       "1",
		"com.bilberrysoftware.kod.kodpkg.filename":            filename,
		"com.bilberrysoftware.kod.kodpkg.digest":              layerDigest,
		"com.bilberrysoftware.kod.kodpkg.size":                fmt.Sprintf("%d", len(pkgBytes)),
		"com.bilberrysoftware.kod.package.name":               "demo",
		"com.bilberrysoftware.kod.package.version":            "1.0.0",
		"com.bilberrysoftware.kod.package.type":               "helm",
		"com.bilberrysoftware.kod.package.architecture":       "amd64",
		"com.bilberrysoftware.kod.package.architectureSource": "flag",
		"com.bilberrysoftware.kod.creator.name":               "kod",
		"com.bilberrysoftware.kod.creator.version":            "test",
	}
	manifest := internal.OCIManifest{
		SchemaVersion: 2,
		MediaType:     internal.OCIManifestMediaType,
		ArtifactType:  internal.OCIArtifactTypeKodPackage,
		Config: internal.OCIDescriptor{
			MediaType: internal.OCIConfigMediaTypeEmpty,
			Digest:    internal.OCIConfigEmptyDigest,
			Size:      internal.OCIConfigEmptySize,
		},
		Layers: []internal.OCIDescriptor{{
			MediaType:   internal.OCILayerMediaTypeKodpkg,
			Digest:      layerDigest,
			Size:        int64(len(pkgBytes)),
			Annotations: map[string]string{"org.opencontainers.image.title": filename},
		}},
		Annotations: annotations,
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	manifestHash := sha256.Sum256(manifestBytes)
	manifestDigest := "sha256:" + hex.EncodeToString(manifestHash[:])
	index := internal.OCIIndex{
		SchemaVersion: 2,
		MediaType:     internal.OCIIndexMediaType,
		Manifests: []internal.OCIDescriptor{{
			MediaType:    internal.OCIManifestMediaType,
			Digest:       manifestDigest,
			Size:         int64(len(manifestBytes)),
			ArtifactType: manifest.ArtifactType,
			Annotations:  map[string]string{"org.opencontainers.image.ref.name": "kod-demo-1.0.0"},
		}},
	}
	indexBytes, err := json.Marshal(index)
	if err != nil {
		return err
	}
	layoutDir := filepath.Join(dir, "layout")
	if err := writeFile(filepath.Join(layoutDir, "oci-layout"), []byte(`{"imageLayoutVersion":"1.0.0"}`)); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(layoutDir, "index.json"), indexBytes); err != nil {
		return err
	}
	configBytes := []byte("{}")
	if err := writeFile(filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(internal.OCIConfigEmptyDigest, "sha256:")), configBytes); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(layerDigest, "sha256:")), pkgBytes); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(manifestDigest, "sha256:")), manifestBytes); err != nil {
		return err
	}
	outputPath := filepath.Join(dir, "kod-demo-1.0.0-linux-amd64.kodoci")
	if err := tarDirectoryToFile(layoutDir, outputPath); err != nil {
		return err
	}
	workflowState.layoutDir = layoutDir
	workflowState.kodociPath = outputPath
	workflowState.pkgBytes = pkgBytes
	workflowState.layerDigest = layerDigest
	workflowState.manifestDigest = manifestDigest
	return nil
}

func aDeterministicKodociFixture() error {
	return buildDeterministicKodoci()
}

func inspectKodociFixture() error {
	result, err := internal.InspectOCIKodoci(workflowState.kodociPath)
	if err != nil {
		return err
	}
	workflowState.inspect = result
	return nil
}

func wrapperPackageIs(name, version, arch string) error {
	if workflowState.inspect.Package.Name != name || workflowState.inspect.Package.Version != version || workflowState.inspect.Package.Architecture != arch {
		return fmt.Errorf("wrapped package = %s/%s/%s, want %s/%s/%s", workflowState.inspect.Package.Name, workflowState.inspect.Package.Version, workflowState.inspect.Package.Architecture, name, version, arch)
	}
	return nil
}

func wrapperLayerDigestMatches() error {
	if workflowState.inspect.Layer.Digest != workflowState.layerDigest {
		return fmt.Errorf("layer digest = %s, want %s", workflowState.inspect.Layer.Digest, workflowState.layerDigest)
	}
	return nil
}

func unpackKodociFixture() error {
	target, err := workflowState.tempDir("kod-godog-unpack-*")
	if err != nil {
		return err
	}
	restored, err := internal.UnpackOCIKodoci(workflowState.kodociPath, target)
	if err != nil {
		return err
	}
	workflowState.restoredPath = restored
	return nil
}

func restoredBytesMatchFixture() error {
	restored, err := os.ReadFile(workflowState.restoredPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(restored, workflowState.pkgBytes) {
		return fmt.Errorf("restored .kodpkg bytes do not match fixture")
	}
	return nil
}

func tamperKodociLayer() error {
	layerPath := filepath.Join(workflowState.layoutDir, "blobs", "sha256", strings.TrimPrefix(workflowState.layerDigest, "sha256:"))
	file, err := os.OpenFile(layerPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write([]byte("tampered")); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	tampered := workflowState.kodociPath + ".tampered"
	if err := tarDirectoryToFile(workflowState.layoutDir, tampered); err != nil {
		return err
	}
	workflowState.kodociPath = tampered
	return nil
}

func inspectingKodociFails() error {
	if _, err := internal.InspectOCIKodoci(workflowState.kodociPath); err == nil {
		return fmt.Errorf("expected tampered .kodoci inspection to fail")
	}
	return nil
}

func buildKodappProvenanceFixture() error {
	root, err := workflowState.tempDir("kod-godog-app-*")
	if err != nil {
		return err
	}
	appDir := filepath.Join(root, "kod-app-demo-1.0.0")
	pkg := types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          "amd64",
		Type:          "helm",
		Name:          "demo",
		Version:       "1.0.0",
		Containers: []types.ContainerImage{{
			Registry:   "docker.io",
			Repository: "example/app",
			Tag:        "1.0.0",
			Digest:     "sha256:" + strings.Repeat("a", 64),
		}},
	}
	local := types.KodPackageLocal{
		Format:        types.KodPackageLocalFormat,
		FormatVersion: types.KodPackageLocalFormatVersion,
		Arch:          "amd64",
		Type:          "helm",
		Name:          "demo",
		Version:       "1.0.0",
		Containers: []types.KodPackageLocalContainer{{
			Registry:   "docker.io",
			Repository: "example/app",
			Tag:        "1.0.0",
			Digest:     "sha256:" + strings.Repeat("a", 64),
			Local: types.ContainerImage{
				Registry:   "registry.example",
				Repository: "kod/containers/docker.io/example/app",
				Tag:        "1.0.0",
				Digest:     "sha256:" + strings.Repeat("b", 64),
			},
		}},
	}
	metadata := types.KodAppMetadata{
		Format:        types.KodAppFormat,
		FormatVersion: types.KodAppFormatVersion,
		Arch:          "amd64",
		Created:       "2026-12-29T00:00:00Z",
		Creator:       types.KodAppCreator{Name: "kod", Version: "test"},
		Package: types.KodAppMetadataPackage{
			Filename:      "kod-demo-1.0.0-linux-amd64.kodpkg",
			FormatVersion: types.KodpkgFormatVersion,
			SHA256:        internal.HashBytes([]byte("demo-package")),
		},
		Registry: types.KodAppRegistry{Host: "registry.example", Project: "kod/containers"},
		Values:   types.KodAppValues{File: "kod-values.yaml"},
	}
	for name, value := range map[string]interface{}{
		"kod-package.yaml":       pkg,
		"kod-package-local.yaml": local,
		"kod-app.yaml":           metadata,
	} {
		data, err := yaml.Marshal(value)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(appDir, name), data); err != nil {
			return err
		}
	}
	if err := writeFile(filepath.Join(appDir, "kod-values.yaml"), []byte("image: {}\n")); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(appDir, "charts", "demo-1.0.0", "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 1.0.0\n")); err != nil {
		return err
	}
	workflowState.appRoot = appDir
	workflowState.archivePath = filepath.Join(root, "kod-app-demo-1.0.0-linux-amd64.kodapp")
	return nil
}

func aKodappProvenanceFixture() error {
	return buildKodappProvenanceFixture()
}

func archiveAndExtractKodappFixture() error {
	if err := internal.ArchiveKodApp(workflowState.appRoot, workflowState.archivePath); err != nil {
		return err
	}
	target, err := workflowState.tempDir("kod-godog-extract-*")
	if err != nil {
		return err
	}
	extracted, err := internal.ExtractKodApp(workflowState.archivePath, target)
	if err != nil {
		return err
	}
	workflowState.appExtracted = extracted
	return nil
}

func extractedKodappHasArch(arch string) error {
	if workflowState.appExtracted.Package.Arch != arch || workflowState.appExtracted.Local.Arch != arch || workflowState.appExtracted.Metadata.Arch != arch {
		return fmt.Errorf("extracted arch = package:%q local:%q metadata:%q, want %q", workflowState.appExtracted.Package.Arch, workflowState.appExtracted.Local.Arch, workflowState.appExtracted.Metadata.Arch, arch)
	}
	return nil
}

func localOverlayMaps(original, localRef string) error {
	if len(workflowState.appExtracted.Local.Containers) != 1 {
		return fmt.Errorf("expected one local overlay container, got %d", len(workflowState.appExtracted.Local.Containers))
	}
	ctr := workflowState.appExtracted.Local.Containers[0]
	if ctr.Registry+"/"+ctr.Repository+":"+ctr.Tag != original {
		return fmt.Errorf("overlay original = %s/%s:%s, want %s", ctr.Registry, ctr.Repository, ctr.Tag, original)
	}
	gotLocal := ctr.Local.Registry + "/" + ctr.Local.Repository + ":" + ctr.Local.Tag
	if gotLocal != localRef {
		return fmt.Errorf("overlay local = %q, want %q", gotLocal, localRef)
	}
	return nil
}

func extractedProvenanceValidates() error {
	if err := internal.ValidateKodAppMetadataAgainstPackage(&workflowState.appExtracted.Metadata, &workflowState.appExtracted.Package); err != nil {
		return err
	}
	return internal.ValidateKodPackageLocalAgainstPackage(&workflowState.appExtracted.Local, &workflowState.appExtracted.Package)
}

func aRegistryReference(ref string) error {
	workflowState.registryRef = ref
	return nil
}

func validateOCIPushReference() error {
	workflowState.validationErr = internal.ValidateOCIPushReference(workflowState.registryRef)
	return nil
}

func validateOCIPullReference() error {
	workflowState.validationErr = internal.ValidateOCIPullReference(workflowState.registryRef)
	return nil
}

func anInvalidTargetOS(osName string) error {
	workflowState.targetOSValue = osName
	return nil
}

func validateTargetOS() error {
	_, workflowState.validationErr = internal.ValidateTargetOS(workflowState.targetOSValue)
	return nil
}

func aMalformedKodociFile() error {
	dir, err := workflowState.tempDir("kod-godog-malformed-*")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "malformed.kodoci")
	if err := os.WriteFile(path, []byte("not a tar archive"), 0o644); err != nil {
		return err
	}
	workflowState.malformedPath = path
	return nil
}

func inspectMalformedKodociFile() error {
	_, workflowState.validationErr = internal.InspectOCIKodoci(workflowState.malformedPath)
	return nil
}

func inspectionFails() error {
	if workflowState.validationErr == nil {
		return fmt.Errorf("expected inspection failure, got nil")
	}
	return nil
}

func aDeterministicPackageFixtureForORAS() error {
	if _, err := exec.LookPath("oras"); err != nil {
		return godog.ErrSkip
	}
	root, err := workflowState.tempDir("kod-godog-oras-*")
	if err != nil {
		return err
	}
	pkgPath := filepath.Join(root, "kod-demo-1.0.0-linux-amd64.kodpkg")
	pkgBytes, err := buildMinimalKodpkgBytes()
	if err != nil {
		return err
	}
	if err := os.WriteFile(pkgPath, pkgBytes, 0o644); err != nil {
		return err
	}
	workflowState.orasPkgPath = pkgPath
	workflowState.orasOutPath = filepath.Join(root, "packed.kodoci")
	return nil
}

func iPackThePackageUsingORAS() error {
	result, err := internal.PackOCIFromKodpkg(workflowState.orasPkgPath, workflowState.orasOutPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test", PlatformFilename: true})
	workflowState.validationErr = err
	if err == nil {
		workflowState.orasOutPath = result.OutputPath
	}
	return nil
}

func theORASWrapperInspectsAsValid() error {
	if workflowState.validationErr != nil {
		return workflowState.validationErr
	}
	result, err := internal.InspectOCIKodoci(workflowState.orasOutPath)
	if err != nil {
		return err
	}
	if result.Package.Name != "demo" || result.Package.Architecture != "amd64" {
		return fmt.Errorf("unexpected ORAS wrapper inspect result: %#v", result)
	}
	return nil
}
