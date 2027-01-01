/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"kod/internal"
	"kod/internal/supplychain"

	"gopkg.in/yaml.v3"
)

func captureEmit(t *testing.T, fn func() error) (string, string, error) {
	t.Helper()
	outFile, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.CreateTemp(t.TempDir(), "stderr-*")
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outFile, errFile
	fnErr := fn()
	os.Stdout, os.Stderr = oldOut, oldErr
	_ = outFile.Close()
	_ = errFile.Close()
	out, _ := os.ReadFile(outFile.Name())
	errOut, _ := os.ReadFile(errFile.Name())
	return string(out), string(errOut), fnErr
}

func setEmitNoToolPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "tools.log")
	realTar, err := exec.LookPath("tar")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s %s\\n' \"$(basename \"$0\")\" \"$*\" >> \"$EMIT_TOOL_LOG\"\nexit 99\n"
	for _, name := range []string{"skopeo", "helm", "kubectl", "helmfile"} {
		installFakeCommand(t, dir, name, script)
	}
	// S12 contract: --output-commands-only may invoke read-only external tar
	// for input archive listing/extraction/verification staging, but no other
	// external tool. The wrapper logs invocations and delegates to real tar.
	tarScript := "#!/bin/sh\nprintf 'tar %s\\n' \"$*\" >> \"$EMIT_TOOL_LOG\"\nexec " + realTar + " \"$@\"\n"
	installFakeCommand(t, dir, "tar", tarScript)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("EMIT_TOOL_LOG", logPath)
	return logPath
}

func requireEmptyFile(t *testing.T, path, label string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, "tar ") {
			t.Fatalf("%s recorded unexpected non-read-only-tar tool call: %s", label, line)
		}
	}
}

func setupEmitHomeWithDockerConfig(t *testing.T) (string, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home with 'quote' & space")
	configPath := filepath.Join(home, ".docker", "config.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	secretMarker := "SECRET-MARKER-DO-NOT-EMIT"
	if err := os.WriteFile(configPath, []byte(`{"auths":{"registry.example":{"auth":"`+secretMarker+`"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	return home, secretMarker
}

const emitNamespaceFixture = `format: kod-namespaces
formatVersion: "1"
namespaces:
  - name: demo
    labels:
      istio-injection: enabled
    annotations:
      example.com/owner: "team & ops"
`

func TestPopulateEmitGoldenAndNoTools(t *testing.T) {
	t.Chdir(t.TempDir())
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	logPath := setEmitNoToolPath(t)
	outPath := filepath.Join(work, "should-not-exist.kodapp")
	out, errOut, err := captureEmit(t, func() error {
		return runPopulateEmit(populateInputs{
			PackagePath:   pkgPath,
			RegistryURL:   "https://registry.example",
			ProjectFolder: "kod/containers",
			OutputPath:    outPath,
		}, false, false)
	})
	if err != nil {
		t.Fatalf("populate emit failed: %v\n%s", err, errOut)
	}
	if errOut != "" {
		t.Fatalf("populate emit wrote stderr: %s", errOut)
	}
	cwd, _ := os.Getwd()
	staging := filepath.Join(cwd, ".kod-commands", "demo-1.0.0-"+runtime.GOOS+"-amd64")
	want := "skopeo copy docker-archive:" + filepath.Join(staging, "containers", "docker.io", "example", "app", "1.0.0.tar") +
		" docker://registry.example/kod/containers/docker.io/example/app:1.0.0 --retry-times 5\n"
	if out != want {
		t.Fatalf("populate emit output mismatch:\ngot:  %q\nwant: %q", out, want)
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("populate emit wrote .kodapp output: %v", err)
	}
	if _, err := os.Stat(filepath.Join(staging, "containers", "docker.io", "example", "app", "1.0.0.tar")); err != nil {
		t.Fatalf("staging container archive missing: %v", err)
	}
	info, err := os.Stat(staging)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("staging permissions = %v, %v; want 0700", info.Mode().Perm(), err)
	}
	requireEmptyFile(t, logPath, "populate emit")
}

func TestDeployChartEmitGoldenSecretSafetyAndStaging(t *testing.T) {
	t.Chdir(t.TempDir())
	work := t.TempDir()
	_, secretMarker := setupEmitHomeWithDockerConfig(t)
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(emitNamespaceFixture))
	logPath := setEmitNoToolPath(t)
	out, errOut, err := captureEmit(t, func() error {
		return runDeployEmit(deployInputs{
			PackagePath:                pkgPath,
			DeploymentName:             "demo",
			Namespace:                  "default",
			RegistryURL:                "https://registry.example",
			ProjectFolder:              "kod/containers",
			AdditionalImagePullSecrets: []string{"demo-pull"},
			TargetOS:                   "linux",
			TargetArch:                 "amd64",
			TargetOSSet:                true,
			TargetArchSet:              true,
		}, deployEmitOptions{CreateSecret: true, HelmWait: true})
	})
	if err != nil {
		t.Fatalf("deploy emit failed: %v\n%s", err, errOut)
	}
	if errOut != "" {
		t.Fatalf("deploy emit wrote stderr: %s", errOut)
	}
	if strings.Contains(out, secretMarker) {
		t.Fatal("deploy emit leaked Docker config credential bytes")
	}
	cwd, _ := os.Getwd()
	staging := filepath.Join(cwd, ".kod-commands", "demo-1.0.0-linux-amd64")
	home, _ := os.UserHomeDir()
	dockerConfig := filepath.Join(home, ".docker", "config.json")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	wantLines := []string{
		"skopeo copy docker-archive:" + filepath.Join(staging, "containers", "docker.io", "example", "app", "1.0.0.tar") + " docker://registry.example/kod/containers/docker.io/example/app:1.0.0 --retry-times 5",
		"kubectl create namespace demo",
		"kubectl label namespace demo istio-injection=enabled --overwrite",
		"kubectl annotate namespace demo 'example.com/owner=team & ops' --overwrite",
		"kubectl label namespace demo app.kubernetes.io/managed-by=kod app.kubernetes.io/name=demo app.kubernetes.io/instance=demo --overwrite",
		"kubectl annotate namespace demo kod.bilberrysoftware.com/package-version=1.0.0 --overwrite",
		"kubectl create secret docker-registry demo-pull " + internal.ShellQuote("--from-file=.dockerconfigjson="+dockerConfig) + " -n default",
		"helm upgrade --install demo " + filepath.Join(staging, "charts", "demo-1.0.0") + " -n default --create-namespace -f " + filepath.Join(staging, "charts", "demo-1.0.0-values-001.yaml") + " -f " + filepath.Join(staging, "charts", "demo-1.0.0-values.yaml") + " --wait",
	}
	if len(lines) != len(wantLines) {
		t.Fatalf("deploy emit line count %d, want %d:\n%s", len(lines), len(wantLines), out)
	}
	for idx := range wantLines {
		if lines[idx] != wantLines[idx] {
			t.Fatalf("deploy emit line %d mismatch:\ngot:  %s\nwant: %s", idx+1, lines[idx], wantLines[idx])
		}
	}
	if _, err := os.Stat(filepath.Join(staging, "charts", "demo-1.0.0-values.yaml")); err != nil {
		t.Fatalf("staged generated values missing: %v", err)
	}
	requireEmptyFile(t, logPath, "deploy emit")
}

func TestDeployKodappEmitOmitsSkopeo(t *testing.T) {
	t.Chdir(t.TempDir())
	work := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("SKOPEO_LOG", skopeoLog)
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(emitNamespaceFixture))
	rawAppPath := filepath.Join(work, "kod-demo-1.0.0.kodapp")
	restore := savePopulateGlobals()
	defer restore()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateAllowLatestTag = false
	populateOutputCommandsOnly = false
	if _, _, err := captureEmit(t, func() error { populateCmd.Run(populateCmd, nil); return nil }); err != nil {
		t.Fatalf("populate setup failed: %v", err)
	}
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	logPath := setEmitNoToolPath(t)
	out, errOut, err := captureEmit(t, func() error {
		return runDeployEmit(deployInputs{
			PackagePath:    appPath,
			DeploymentName: "demo",
			Namespace:      "default",
			TargetOS:       "linux",
			TargetArch:     "amd64",
			TargetOSSet:    true,
			TargetArchSet:  true,
		}, deployEmitOptions{})
	})
	if err != nil || errOut != "" {
		t.Fatalf("kodapp deploy emit failed: %v %s", err, errOut)
	}
	if strings.Contains(out, "skopeo ") {
		t.Fatalf("kodapp deploy emit must not emit skopeo copy:\n%s", out)
	}
	if !strings.Contains(out, "kubectl create namespace demo\n") || !strings.Contains(out, "helm upgrade --install demo ") {
		t.Fatalf("kodapp deploy emit missing expected commands:\n%s", out)
	}
	cwd, _ := os.Getwd()
	staging := filepath.Join(cwd, ".kod-commands", "demo-1.0.0-linux-amd64")
	if !strings.Contains(out, "-f "+filepath.Join(staging, "charts", "demo-1.0.0-values.yaml")) {
		t.Fatalf("kodapp deploy emit missing staged generated values:\n%s", out)
	}
	requireEmptyFile(t, logPath, "kodapp deploy emit")
}

func writeEmitKodociFixture(t *testing.T, pkgPath, outPath string) {
	t.Helper()
	keys, err := supplychain.PrepareSigning(supplychain.DefaultSignatureAlgorithm)
	if err != nil {
		t.Fatalf("prepare test signing: %v", err)
	}
	recordedAlgorithm, err := supplychain.RecordedSignatureAlgorithm(pkgPath)
	if err != nil {
		t.Fatalf("read recorded algorithm: %v", err)
	}
	pkgBytes, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	layerSum := sha256.Sum256(pkgBytes)
	layerDigest := "sha256:" + hex.EncodeToString(layerSum[:])
	filename := filepath.Base(pkgPath)
	created := "2026-12-31T00:00:00Z"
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
			MediaType: internal.OCILayerMediaTypeKodpkg,
			Digest:    layerDigest,
			Size:      int64(len(pkgBytes)),
			Annotations: map[string]string{
				"org.opencontainers.image.title": filename,
			},
		}},
		Annotations: map[string]string{
			"org.opencontainers.image.title":                      "kod-demo-1.0.0",
			"org.opencontainers.image.version":                    "1.0.0",
			"org.opencontainers.image.created":                    created,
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
			"com.bilberrysoftware.kod.package.containerCount":     "1",
			supplychain.OCIAnnotationSignatureAlgorithm:           recordedAlgorithm,
		},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestSum := sha256.Sum256(manifestBytes)
	manifestDigest := "sha256:" + hex.EncodeToString(manifestSum[:])
	index := internal.OCIIndex{
		SchemaVersion: 2,
		MediaType:     internal.OCIIndexMediaType,
		Manifests: []internal.OCIDescriptor{{
			MediaType:    internal.OCIManifestMediaType,
			Digest:       manifestDigest,
			Size:         int64(len(manifestBytes)),
			ArtifactType: internal.OCIArtifactTypeKodPackage,
		}},
	}
	indexBytes, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	configBytes := []byte("{}")
	configSum := sha256.Sum256(configBytes)
	configHex := hex.EncodeToString(configSum[:])
	layerHex := hex.EncodeToString(layerSum[:])
	manifestHex := hex.EncodeToString(manifestSum[:])
	entries := map[string][]byte{
		"oci-layout":                  []byte(`{"imageLayoutVersion":"1.0.0"}`),
		"index.json":                  indexBytes,
		"blobs/sha256/" + layerHex:    pkgBytes,
		"blobs/sha256/" + manifestHex: manifestBytes,
		"blobs/sha256/" + configHex:   configBytes,
	}
	var paths []string
	for name := range entries {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	sumfile := supplychain.Sumfile{
		Format:        supplychain.SumfileFormat,
		FormatVersion: supplychain.SumfileFormatVer,
		Algorithm:     supplychain.SumfileAlgorithm,
		Coverage:      "all-archive-files-except-" + supplychain.SumfileName,
	}
	for _, name := range paths {
		data := entries[name]
		sum := sha256.Sum256(data)
		sumfile.Files = append(sumfile.Files, supplychain.SumfileEntry{
			Path:   name,
			SHA256: hex.EncodeToString(sum[:]),
			Size:   int64(len(data)),
			Type:   "file",
		})
	}
	sumfileBytes, err := json.MarshalIndent(sumfile, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	sumfileBytes = append(sumfileBytes, '\n')
	entries[supplychain.SumfileName] = sumfileBytes
	paths = append(paths, supplychain.SumfileName)
	sort.Strings(paths)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for _, name := range paths {
		data := entries[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	sbomPath, sbomBytes, err := supplychain.ReadPackageSBOM(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := supplychain.SignArchiveArtifacts(outPath, sbomPath, sbomBytes, keys, time.Now().UTC()); err != nil {
		t.Fatalf("sign test .kodoci: %v", err)
	}
}

func TestPopulateAndDeployKodociEmit(t *testing.T) {
	t.Chdir(t.TempDir())
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	ociPath := filepath.Join(work, "kod-demo-1.0.0.kodoci")
	writeEmitKodociFixture(t, pkgPath, ociPath)
	logPath := setEmitNoToolPath(t)
	out, errOut, err := captureEmit(t, func() error {
		return runPopulateEmit(populateInputs{
			PackagePath:   ociPath,
			RegistryURL:   "https://registry.example",
			ProjectFolder: "kod/containers",
		}, false, false)
	})
	if err != nil || errOut != "" {
		t.Fatalf("kodoci populate emit failed: %v %s", err, errOut)
	}
	if !strings.HasPrefix(out, "skopeo copy docker-archive:") || !strings.Contains(out, "docker://registry.example/kod/containers/docker.io/example/app:1.0.0 --retry-times 5\n") {
		t.Fatalf("unexpected kodoci populate output:\n%s", out)
	}
	out, errOut, err = captureEmit(t, func() error {
		return runDeployEmit(deployInputs{
			PackagePath:    ociPath,
			DeploymentName: "demo",
			Namespace:      "default",
			RegistryURL:    "https://registry.example",
			ProjectFolder:  "kod/containers",
			TargetOS:       "linux",
			TargetArch:     "amd64",
			TargetOSSet:    true,
			TargetArchSet:  true,
		}, deployEmitOptions{})
	})
	if err != nil || errOut != "" {
		t.Fatalf("kodoci deploy emit failed: %v %s", err, errOut)
	}
	if !strings.Contains(out, "skopeo copy docker-archive:") || !strings.Contains(out, "helm upgrade --install demo ") {
		t.Fatalf("unexpected kodoci deploy output:\n%s", out)
	}
	requireEmptyFile(t, logPath, "kodoci emit")
}

func makeEmitHelmfilePackage(t *testing.T, namespaces []byte) (string, string) {
	t.Helper()
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })
	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfileWithNamespaces(helmfilePath, nil, namespaces, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("packageHelmfileWithNamespaces failed: %v", err)
	}
	root := extractPackageRoot(t, result.PackagePath)
	metaBytes, err := os.ReadFile(filepath.Join(root, "kod-package.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	}
	if err := yaml.Unmarshal(metaBytes, &pkg); err != nil {
		t.Fatal(err)
	}
	return result.PackagePath, pkg.Name + "-" + pkg.Version
}

func TestDeployHelmfileEmitDedupesNamespacesAndResolvesStatePaths(t *testing.T) {
	t.Chdir(t.TempDir())
	_, secretMarker := setupEmitHomeWithDockerConfig(t)
	ns := []byte("format: kod-namespaces\nformatVersion: \"1\"\nnamespaces:\n  - name: one\n")
	pkgPath, pkgStem := makeEmitHelmfilePackage(t, ns)
	logPath := setEmitNoToolPath(t)
	out, errOut, err := captureEmit(t, func() error {
		return runDeployEmit(deployInputs{
			PackagePath:                pkgPath,
			Namespace:                  "default",
			RegistryURL:                "https://registry.example",
			ProjectFolder:              "kod/containers",
			AdditionalImagePullSecrets: []string{"demo-pull"},
			TargetOS:                   "linux",
			TargetArch:                 "amd64",
			TargetOSSet:                true,
			TargetArchSet:              true,
		}, deployEmitOptions{CreateSecret: true})
	})
	if err != nil {
		t.Fatalf("helmfile deploy emit failed: %v\n%s", err, errOut)
	}
	if strings.Contains(out, secretMarker) {
		t.Fatal("helmfile deploy emit leaked credential bytes")
	}
	if strings.Count(out, "kubectl create namespace one\n") != 1 {
		t.Fatalf("expected exactly one create namespace one:\n%s", out)
	}
	if strings.Count(out, "kubectl create namespace two\n") != 1 {
		t.Fatalf("expected one create namespace two:\n%s", out)
	}
	if strings.Contains(out, "kubectl create namespace default") {
		t.Fatalf("must not create default namespace:\n%s", out)
	}
	if strings.Count(out, "kubectl create secret docker-registry demo-pull ") != 2 {
		t.Fatalf("expected one secret per unique release namespace:\n%s", out)
	}
	if !strings.Contains(out, "helmfile sync --file ") || !strings.Contains(out, " --skip-deps --skip-refresh --concurrency 1\n") {
		t.Fatalf("missing helmfile sync command:\n%s", out)
	}
	cwd, _ := os.Getwd()
	staging := filepath.Join(cwd, ".kod-commands", pkgStem+"-linux-amd64")
	statePath := filepath.Join(staging, "helmfile", "deploy-helmfile.yaml")
	if !strings.Contains(out, statePath) {
		t.Fatalf("helmfile sync command does not reference staging state %s:\n%s", statePath, out)
	}
	stateData, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("staging Helmfile state missing: %v", err)
	}
	var state map[string]any
	if err := yaml.Unmarshal(stateData, &state); err != nil {
		t.Fatalf("staging Helmfile state invalid YAML: %v", err)
	}
	releases, ok := state["releases"].([]any)
	if !ok || len(releases) == 0 {
		t.Fatalf("staging Helmfile state has no releases: %v", state)
	}
	for _, raw := range releases {
		release := raw.(map[string]any)
		chart, _ := release["chart"].(string)
		if !filepath.IsAbs(chart) || !strings.HasPrefix(chart, staging+string(os.PathSeparator)) {
			t.Fatalf("Helmfile state chart path %q is not under staging %s", chart, staging)
		}
		if _, err := os.Stat(filepath.Join(chart, "Chart.yaml")); err != nil {
			t.Fatalf("Helmfile state chart path %q does not resolve to a chart: %v", chart, err)
		}
	}
	requireEmptyFile(t, logPath, "helmfile deploy emit")
}

func TestDestroyChartAndHelmfileEmit(t *testing.T) {
	t.Run("chart", func(t *testing.T) {
		t.Chdir(t.TempDir())
		work := t.TempDir()
		pkgPath := makeCmdTestKodpkg(t, work)
		logPath := setEmitNoToolPath(t)
		out, errOut, err := captureEmit(t, func() error {
			return runDestroyEmit(destroyInputs{PackagePath: pkgPath, DeploymentName: "demo", Namespace: "demo"})
		})
		if err != nil || errOut != "" {
			t.Fatalf("chart destroy emit failed: %v %s", err, errOut)
		}
		want := "helm uninstall demo --namespace demo --ignore-not-found\n" +
			"kubectl delete namespace -l 'app.kubernetes.io/managed-by=kod,app.kubernetes.io/name=demo,app.kubernetes.io/instance=demo' --wait=true\n"
		if out != want {
			t.Fatalf("chart destroy output mismatch:\ngot:  %q\nwant: %q", out, want)
		}
		requireEmptyFile(t, logPath, "chart destroy emit")
	})
	t.Run("helmfile", func(t *testing.T) {
		t.Chdir(t.TempDir())
		pkgPath, pkgStem := makeEmitHelmfilePackage(t, nil)
		logPath := setEmitNoToolPath(t)
		out, errOut, err := captureEmit(t, func() error {
			return runDestroyEmit(destroyInputs{PackagePath: pkgPath, Namespace: "default"})
		})
		if err != nil || errOut != "" {
			t.Fatalf("helmfile destroy emit failed: %v %s", err, errOut)
		}
		cwd, _ := os.Getwd()
		staging := filepath.Join(cwd, ".kod-commands", pkgStem+"-linux-amd64")
		statePath := filepath.Join(staging, "helmfile", "deploy-helmfile.yaml")
		if !strings.Contains(out, "helmfile destroy --file "+statePath+" --skip-deps --skip-refresh --concurrency 1\n") {
			t.Fatalf("unexpected helmfile destroy command:\n%s", out)
		}
		if _, err := os.Stat(statePath); err != nil {
			t.Fatalf("destroy staging state missing: %v", err)
		}
		if strings.Contains(out, "kubectl get") || strings.Contains(out, "for ") {
			t.Fatalf("destroy emit must not include read-only listing or loops:\n%s", out)
		}
		requireEmptyFile(t, logPath, "helmfile destroy emit")
	})
}

func TestEmitShellQuoteSafety(t *testing.T) {
	values := []string{"simple", "with space", "single'quote", "dollar$HOME", "semi;colon", "back`tick", "amp&ersand", "line\nbreak"}
	for _, value := range values {
		quoted := internal.ShellQuote(value)
		if strings.Contains(value, "\n") {
			continue
		}
		// Verify the quoted value is interpreted as one literal argument by the shell.
		cmd := exec.Command("sh", "-c", "set -- "+quoted+"; printf '%s' \"$1\"")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("shell quoting failed for %q (%s): %v", value, quoted, err)
		}
		if string(out) != value {
			t.Fatalf("shell quoting for %q produced %q via %s", value, out, quoted)
		}
	}
	plan := &internal.CommandPlan{}
	plan.Add("kubectl", "annotate", "namespace", "demo", "example.com/owner=team & ops", "--overwrite")
	if err := plan.Err(); err != nil {
		t.Fatalf("unexpected plan error: %v", err)
	}
	var buf bytes.Buffer
	if err := plan.WriteLines(&buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "'example.com/owner=team & ops'") {
		t.Fatalf("plan did not quote metacharacter argument: %s", buf.String())
	}
}

func TestEmitValidationFailureHasNoStdoutAndMissingDockerConfigFails(t *testing.T) {
	t.Chdir(t.TempDir())
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	logPath := setEmitNoToolPath(t)
	out, _, err := captureEmit(t, func() error {
		return runPopulateEmit(populateInputs{
			PackagePath:   filepath.Join(work, "missing.kodpkg"),
			RegistryURL:   "https://registry.example",
			ProjectFolder: "kod/containers",
		}, false, false)
	})
	if err == nil {
		t.Fatal("expected missing package validation error")
	}
	if out != "" {
		t.Fatalf("validation failure wrote stdout: %q", out)
	}
	t.Setenv("HOME", t.TempDir())
	out, _, err = captureEmit(t, func() error {
		return runDeployEmit(deployInputs{
			PackagePath:                pkgPath,
			DeploymentName:             "demo",
			Namespace:                  "default",
			RegistryURL:                "https://registry.example",
			ProjectFolder:              "kod/containers",
			AdditionalImagePullSecrets: []string{"demo-pull"},
			TargetOS:                   "linux",
			TargetArch:                 "amd64",
			TargetOSSet:                true,
			TargetArchSet:              true,
		}, deployEmitOptions{CreateSecret: true})
	})
	if err == nil || !strings.Contains(err.Error(), "Docker config") {
		t.Fatalf("expected missing Docker config error, got %v", err)
	}
	if out != "" {
		t.Fatalf("missing Docker config wrote stdout: %q", out)
	}
	if _, statErr := os.Stat(filepath.Join(".kod-commands", "demo-1.0.0-linux-amd64")); !os.IsNotExist(statErr) {
		t.Fatalf("staging should not be created on validation failure: %v", statErr)
	}
	requireEmptyFile(t, logPath, "validation failure emit")
}
