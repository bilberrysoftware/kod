/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureNamespaceExistsOrCreatable(t *testing.T) {
	writeScript := func(t *testing.T, dir, script string) string {
		t.Helper()
		path := filepath.Join(dir, "kubectl")
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("namespace exists", func(t *testing.T) {
		binDir := t.TempDir()
		logPath := filepath.Join(t.TempDir(), "kubectl.log")
		writeScript(t, binDir, "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$KUBECTL_LOG\"\nexit 0\n")
		t.Setenv("PATH", binDir+":/usr/bin:/bin")
		t.Setenv("KUBECTL_LOG", logPath)
		if err := EnsureNamespaceExistsOrCreatable("demo"); err != nil {
			t.Fatalf("existing namespace should pass: %v", err)
		}
		data, _ := os.ReadFile(logPath)
		if !strings.Contains(string(data), "get\nnamespace\ndemo") {
			t.Fatalf("expected kubectl get namespace check, got: %s", data)
		}
		if strings.Contains(string(data), "auth") || strings.Contains(string(data), "create") {
			t.Fatalf("existing namespace should not need create permission check: %s", data)
		}
	})

	t.Run("missing namespace with create permission", func(t *testing.T) {
		binDir := t.TempDir()
		logPath := filepath.Join(t.TempDir(), "kubectl.log")
		writeScript(t, binDir, "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$KUBECTL_LOG\"\nif [ \"$1\" = \"get\" ]; then exit 1; fi\nif [ \"$1\" = \"auth\" ]; then printf 'yes\\n'; exit 0; fi\nexit 1\n")
		t.Setenv("PATH", binDir+":/usr/bin:/bin")
		t.Setenv("KUBECTL_LOG", logPath)
		if err := EnsureNamespaceExistsOrCreatable("demo"); err != nil {
			t.Fatalf("creatable namespace should pass: %v", err)
		}
		data, _ := os.ReadFile(logPath)
		if !strings.Contains(string(data), "auth\ncan-i\ncreate\nnamespaces") {
			t.Fatalf("expected permission check for missing namespace, got: %s", data)
		}
		if strings.Contains(string(data), "create\nnamespace\n") {
			t.Fatalf("namespace permission check must not create the namespace itself: %s", data)
		}
	})

	t.Run("missing namespace without permission", func(t *testing.T) {
		binDir := t.TempDir()
		logPath := filepath.Join(t.TempDir(), "kubectl.log")
		writeScript(t, binDir, "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$KUBECTL_LOG\"\nif [ \"$1\" = \"get\" ]; then printf 'Error from server (NotFound)\\n' >&2; exit 1; fi\nif [ \"$1\" = \"auth\" ]; then printf 'no\\n'; exit 1; fi\nexit 1\n")
		t.Setenv("PATH", binDir+":/usr/bin:/bin")
		t.Setenv("KUBECTL_LOG", logPath)
		err := EnsureNamespaceExistsOrCreatable("demo")
		if err == nil {
			t.Fatal("expected namespace permission failure")
		}
		for _, want := range []string{"namespace \"demo\"", "cannot create namespaces", "grant permission"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q missing %q", err, want)
			}
		}
		data, _ := os.ReadFile(logPath)
		if strings.Contains(string(data), "create\nnamespace\n") {
			t.Fatalf("permission check must not attempt namespace creation: %s", data)
		}
	})

	t.Run("kubectl missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		err := EnsureNamespaceExistsOrCreatable("demo")
		if err == nil || !strings.Contains(err.Error(), "kubectl is required") {
			t.Fatalf("expected clear kubectl error, got %v", err)
		}
	})
}

func TestCreateSecretUsesDirectKubectlArgvAndDockerConfigKey(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home with 'quote' & space")
	configPath := filepath.Join(home, ".docker", "config.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(`{"auths":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "kubectl.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$KUBECTL_LOG\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("KUBECTL_LOG", logPath)
	if err := CreateSecretFromDockerJsonInHomeLocation("demo", "pull-secret"); err != nil {
		t.Fatalf("secret creation failed: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	want := []string{"create", "secret", "docker-registry", "pull-secret", "--from-file=.dockerconfigjson=" + configPath, "-n", "demo"}
	if len(args) != len(want) {
		t.Fatalf("kubectl args = %#v, want %#v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("kubectl arg %d = %q, want %q (all: %#v)", i, args[i], want[i], args)
		}
	}
	for _, arg := range args {
		if arg == "bash" || arg == "-c" {
			t.Fatalf("secret creation must not use bash -c: %#v", args)
		}
	}
}

func TestNamespaceExistsUsesDirectArgvForShellMetacharacters(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "kubectl.log")
	marker := filepath.Join(t.TempDir(), "pwned")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$KUBECTL_LOG"
printf 'metadata:\n  creationTimestamp: "2026-01-01T00:00:00Z"\nstatus:\n  phase: Active\n'
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("KUBECTL_LOG", logPath)
	namespace := "demo; touch " + marker
	exists, err := NamespaceExists(namespace)
	if err != nil || !exists {
		t.Fatalf("NamespaceExists(%q) = %v, %v", namespace, exists, err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	want := []string{"get", "ns", "-oyaml", namespace}
	if len(args) != len(want) {
		t.Fatalf("kubectl args = %#v, want %#v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("kubectl arg %d = %q, want %q", i, args[i], want[i])
		}
	}
	for _, arg := range args {
		if arg == "bash" || arg == "-c" || arg == "sh" {
			t.Fatalf("NamespaceExists must not use a shell: %#v", args)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("shell injection created marker file: %v", err)
	}
}

func TestWaitForNamespaceToExistPollsUntilNamespaceAppears(t *testing.T) {
	binDir := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "count")
	script := `#!/bin/sh
count=0
[ -f "$STATE" ] && count=$(cat "$STATE")
count=$((count+1))
printf '%s' "$count" > "$STATE"
if [ "$count" -lt 2 ]; then
  printf 'Error from server (NotFound): namespaces "demo" not found\n' >&2
  exit 1
fi
printf 'metadata:\n  creationTimestamp: "2026-01-01T00:00:00Z"\nstatus:\n  phase: Active\n'
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "kubectl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("STATE", statePath)
	exists, err := WaitForNamespaceToExist("demo", 0, 3)
	if err != nil || !exists {
		t.Fatalf("expected namespace wait to poll until present, exists=%v err=%v", exists, err)
	}
}
