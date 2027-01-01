/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"
)

func TestHelmAuthFailureDetectionAndGuidance(t *testing.T) {
	for _, output := range []string{
		"Error: looks like \"https://registry.example.com\" is not a valid chart repository or cannot be reached: failed to fetch ... 401 Unauthorized",
		"Error: failed to pull: HEAD \"...\": 403 Forbidden",
		"Error: login required: invalid username/password",
		"Error: repository not found: denied: requested access to the resource is denied",
	} {
		if !helmAuthFailureOutput(output) {
			t.Fatalf("expected auth detection for output %q", output)
		}
		wrapped := wrapHelmFetchError("pull", "registry.example.com", errors.New("exit status 1"), output)
		if !strings.Contains(wrapped.Error(), "Helm authentication appears to be required") {
			t.Fatalf("missing auth guidance: %v", wrapped)
		}
		if !strings.Contains(wrapped.Error(), "helm registry login") && !strings.Contains(wrapped.Error(), "helm repo add") {
			t.Fatalf("missing preconfiguration guidance: %v", wrapped)
		}
	}
	for _, output := range []string{"Error: chart not found", "Error: invalid chart archive", "404 not found"} {
		if helmAuthFailureOutput(output) {
			t.Fatalf("unexpected auth detection for output %q", output)
		}
		wrapped := wrapHelmFetchError("pull", "registry.example.com", errors.New("exit status 1"), output)
		if strings.Contains(wrapped.Error(), "Helm authentication appears to be required") {
			t.Fatalf("unexpected auth guidance for %q: %v", output, wrapped)
		}
	}
}

func TestHelmProjectFlagsAndValidation(t *testing.T) {
	populateFlag := populateCmd.Flags().Lookup("helm-project")
	if populateFlag == nil || populateFlag.DefValue != internal.DefaultHelmChartProject || populateFlag.Shorthand != "" {
		t.Fatalf("unexpected populate --helm-project flag: %#v", populateFlag)
	}
	deployFlag := deployCmd.Flags().Lookup("helm-project")
	if deployFlag == nil || deployFlag.DefValue != internal.DefaultHelmChartProject || deployFlag.Shorthand != "" {
		t.Fatalf("unexpected deploy --helm-project flag: %#v", deployFlag)
	}
	if err := validateProjectPathValue("team/charts", "--helm-project"); err != nil {
		t.Fatalf("valid helm project rejected: %v", err)
	}
	for _, bad := range []string{"", "/", "a/../b", "a b", "https://host/charts", "bad:name"} {
		if err := validateProjectPathValue(bad, "--helm-project"); err == nil {
			t.Fatalf("expected invalid helm project %q to be rejected", bad)
		}
	}
}

func makeChartOCIMetadataPackage(t *testing.T, project string) (string, *types.Package) {
	t.Helper()
	pkg := &types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          "amd64",
		Type:          "helm",
		Name:          "demo",
		Version:       "1.0.0",
	}
	root := t.TempDir()
	data := []byte("format: kod-oci-charts\nformatVersion: \"1\"\nregistry:\n  host: registry.example.test\n  helmProject: " + project + "\ncharts:\n  - key: demo-1.0.0\n    name: demo\n    version: 1.0.0\n    ref: oci://registry.example.test/" + project + "/demo\n")
	writeCmdTestFile(t, filepath.Join(root, types.KodOCiChartsFileName), string(data))
	return root, pkg
}

func TestValidateDeployHelmProject(t *testing.T) {
	root, pkg := makeChartOCIMetadataPackage(t, "team/charts")
	if err := validateDeployHelmProject("team/charts", true, true, root, pkg); err != nil {
		t.Fatalf("matching helm project rejected: %v", err)
	}
	if err := validateDeployHelmProject("/team/charts/", true, true, root, pkg); err != nil {
		t.Fatalf("normalised matching helm project rejected: %v", err)
	}
	if err := validateDeployHelmProject("other/charts", true, true, root, pkg); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected mismatch error, got %v", err)
	}
	if err := validateDeployHelmProject("team/charts", false, true, root, pkg); err != nil {
		t.Fatalf("unchanged flag should not validate metadata: %v", err)
	}
	if err := validateDeployHelmProject("team/charts", true, false, "", pkg); err == nil || !strings.Contains(err.Error(), ".kodapp") {
		t.Fatalf("expected non-kodapp rejection, got %v", err)
	}
	noMeta := t.TempDir()
	if err := validateDeployHelmProject("team/charts", true, true, noMeta, pkg); err == nil || !strings.Contains(err.Error(), "requires .kodapp OCI Helm chart references") {
		t.Fatalf("expected missing metadata rejection, got %v", err)
	}
}

func TestHelm4ModeResolutionAndFlags(t *testing.T) {
	if err := configureHelmMode(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configureHelmMode(false) })
	for name, flag := range map[string]bool{
		"package":  packageCmd.Flags().Lookup("helm4") != nil,
		"populate": populateCmd.Flags().Lookup("helm4") != nil,
		"deploy":   deployCmd.Flags().Lookup("helm4") != nil,
		"destroy":  destroyCmd.Flags().Lookup("helm4") != nil,
	} {
		if !flag {
			t.Fatalf("expected --helm4 flag on %s", name)
		}
	}
	for _, cmd := range []struct {
		name string
		def  string
	}{
		{"package", packageCmd.Flags().Lookup("helm4").DefValue},
		{"populate", populateCmd.Flags().Lookup("helm4").DefValue},
		{"deploy", deployCmd.Flags().Lookup("helm4").DefValue},
		{"destroy", destroyCmd.Flags().Lookup("helm4").DefValue},
	} {
		if cmd.def != "false" {
			t.Fatalf("expected %s --helm4 default false, got %q", cmd.name, cmd.def)
		}
	}
	binDir := t.TempDir()
	writeCmdTestFile(t, filepath.Join(binDir, "helm4"), "#!/bin/sh\nif [ \"$1\" = version ]; then echo v4.0.0; exit 0; fi\nexit 0\n")
	if err := os.Chmod(filepath.Join(binDir, "helm4"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("KOD_HELM4_BIN", "")
	path, err := resolveHelmExecutable(true)
	if err != nil {
		t.Fatalf("helm4 resolution failed: %v", err)
	}
	if filepath.Base(path) != "helm4" {
		t.Fatalf("unexpected helm4 path: %q", path)
	}
	if defaultPath, err := resolveHelmExecutable(false); err != nil || defaultPath != "helm" {
		t.Fatalf("default Helm 3 mode changed: %q, %v", defaultPath, err)
	}
	if err := configureHelmMode(true); err != nil {
		t.Fatalf("configureHelmMode(true) failed: %v", err)
	}
	if got := helmBinary(); filepath.Base(got) != "helm4" {
		t.Fatalf("helmBinary did not select helm4: %q", got)
	}
	if got := internal.HelmBinary(); got != path {
		t.Fatalf("internal Helm binary not updated: %q, want %q", got, path)
	}
	if err := configureHelmMode(false); err != nil {
		t.Fatal(err)
	}
	if got := helmBinary(); got != "helm" {
		t.Fatalf("helmBinary did not reset to helm: %q", got)
	}
	if _, err := resolveHelmExecutable(true); err != nil {
		// expected to work while helm4 exists; missing case tested below with empty PATH
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, err := resolveHelmExecutable(true); err == nil || !strings.Contains(err.Error(), "Helm 4") {
		t.Fatalf("expected missing helm4 error, got %v", err)
	}
}

func TestHelmfileWaitPassThrough(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait bool
		want bool
	}{
		{"default no wait", false, false},
		{"wait enabled", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binDir := t.TempDir()
			logPath := filepath.Join(t.TempDir(), "helmfile.log")
			installFakeCommand(t, binDir, "helmfile", "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$HELMFILE_LOG\"\nexit 0\n")
			t.Setenv("PATH", binDir+":/usr/bin:/bin")
			t.Setenv("HELMFILE_LOG", logPath)
			oldWait := helmWait
			helmWait = tc.wait
			defer func() { helmWait = oldWait }()
			statePath := filepath.Join(t.TempDir(), "deploy-helmfile.yaml")
			writeCmdTestFile(t, statePath, "releases: []\n")
			if err := runHelmfileSync(statePath, nil); err != nil {
				t.Fatalf("runHelmfileSync failed: %v", err)
			}
			logged, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			hasWait := strings.Contains(string(logged), " --wait")
			if hasWait != tc.want {
				t.Fatalf("helmfile sync args = %q, want --wait=%v", string(logged), tc.want)
			}
		})
	}
}

func TestHelm4ProbeRequiresWorkingVersionReport(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"wrong major", "#!/bin/sh\necho v3.20.0\nexit 0\n", "reports"},
		{"empty version", "#!/bin/sh\nexit 0\n", "reports"},
		{"probe failure", "#!/bin/sh\necho probe-failed >&2\nexit 1\n", "could not verify version"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binDir := t.TempDir()
			scriptPath := filepath.Join(binDir, "helm4")
			if err := os.WriteFile(scriptPath, []byte(tc.script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", binDir+":/usr/bin:/bin")
			t.Setenv("KOD_HELM4_BIN", "")
			if _, err := resolveHelmExecutable(true); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestEmitCommandsMirrorHelm4Mode(t *testing.T) {
	if err := configureHelmMode(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = configureHelmMode(false) })
	if got := helmEmitArgs("upgrade", "--install", "demo"); len(got) < 1 || got[0] != "helm" {
		t.Fatalf("default helm emit args changed: %#v", got)
	}
	if got := helmfileEmitBaseArgs("sync", "--file", "state.yaml"); len(got) != 4 || strings.Contains(strings.Join(got, " "), "--helm-binary") {
		t.Fatalf("default helmfile emit args changed: %#v", got)
	}
	binDir := t.TempDir()
	helm4Path := filepath.Join(binDir, "helm4")
	if err := os.WriteFile(helm4Path, []byte("#!/bin/sh\nif [ \"$1\" = version ]; then echo v4.0.0; exit 0; fi\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("KOD_HELM4_BIN", "")
	if err := configureHelmMode(true); err != nil {
		t.Fatalf("configureHelmMode(true) failed: %v", err)
	}
	got := helmEmitArgs("upgrade", "--install", "demo")
	if got[0] != helm4Path || !strings.Contains(strings.Join(got, " "), "upgrade --install demo") {
		t.Fatalf("helm emit args did not mirror helm4: %#v", got)
	}
	hf := helmfileEmitBaseArgs("sync", "--file", "state.yaml")
	joined := strings.Join(hf, " ")
	if !strings.Contains(joined, "helmfile sync --file state.yaml --helm-binary "+helm4Path) {
		t.Fatalf("helmfile emit args did not mirror --helm-binary: %#v", hf)
	}
	// Chart deploy emit must use the active Helm 4 executable.
	t.Setenv("TMPDIR", t.TempDir())
	work := t.TempDir()
	oldDir, _ := os.Getwd()
	emitDir := t.TempDir()
	if err := os.Chdir(emitDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldDir) })
	pkgPath := makeCmdTestKodpkg(t, work)
	out, errOut, err := captureEmit(t, func() error {
		return runDeployEmit(deployInputs{
			PackagePath:    pkgPath,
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
	if err != nil {
		t.Fatalf("deploy emit failed: %v %s", err, errOut)
	}
	if !strings.Contains(out, helm4Path+" upgrade --install demo ") {
		t.Fatalf("deploy emit did not use helm4 binary:\n%s", out)
	}
}
