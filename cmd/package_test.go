package cmd

import "testing"

func TestHideRegistriesFlagRegistration(t *testing.T) {
	flag := packageCmd.Flags().Lookup("hide-registries")
	if flag == nil {
		t.Fatal("expected --hide-registries flag to be registered on the package command")
	}
	if flag.Shorthand != "H" {
		t.Fatalf("expected --hide-registries shorthand %q, got %q", "H", flag.Shorthand)
	}
	if got := packageCmd.Flags().ShorthandLookup("H"); got == nil || got.Name != "hide-registries" {
		t.Fatal("expected -H shorthand to resolve to the hide-registries flag")
	}
}

func TestCompileHideRegistryRegexps(t *testing.T) {
	regexps, errs := compileHideRegistryRegexps([]string{"myinternalregistry.local"})
	if len(errs) != 0 {
		t.Fatalf("expected no errors for a valid registry pattern, got %v", errs)
	}
	if len(regexps) != 1 || !regexps[0].MatchString("myinternalregistry.local") {
		t.Fatal("expected compiled regexp to match the registry")
	}

	_, errs = compileHideRegistryRegexps([]string{"["})
	if len(errs) != 1 {
		t.Fatalf("expected one error for an invalid regexp, got %v", errs)
	}

	_, errs = compileHideRegistryRegexps([]string{"https://myinternalregistry.local"})
	if len(errs) != 1 {
		t.Fatalf("expected one error for a URL scheme prefix, got %v", errs)
	}
}

func TestOCIFlagRegistered(t *testing.T) {
	flag := packageCmd.Flags().Lookup("oci")
	if flag == nil {
		t.Fatal("expected --oci flag to be registered on the package command")
	}
	if flag.DefValue != "false" {
		t.Fatalf("expected --oci default false, got %q", flag.DefValue)
	}
}
