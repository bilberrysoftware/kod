/*
Copyright © 2026 Kod project Contributors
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
