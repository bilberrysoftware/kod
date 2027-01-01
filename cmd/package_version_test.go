/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"reflect"
	"strings"
	"testing"

	"kod/types"
)

func TestChartVersionFlagRegistration(t *testing.T) {
	flag := packageCmd.Flags().Lookup("chart-version")
	if flag == nil {
		t.Fatal("expected --chart-version flag to be registered on the package command")
	}
	if flag.Shorthand != "v" {
		t.Fatalf("expected --chart-version shorthand %q, got %q", "v", flag.Shorthand)
	}
	if got := packageCmd.Flags().ShorthandLookup("v"); got == nil || got.Name != "chart-version" {
		t.Fatal("expected -v shorthand to resolve to the chart-version flag")
	}
	if !strings.Contains(packageCmd.UsageString(), "--chart-version") {
		t.Fatal("expected package help to document --chart-version")
	}
	if !strings.Contains(flag.Usage, "Helm chart version") {
		t.Fatalf("expected chart-version help text to describe Helm chart versions, got %q", flag.Usage)
	}
}

func TestChartVersionFlagParsing(t *testing.T) {
	flag := packageCmd.Flags().Lookup("chart-version")
	if flag == nil {
		t.Fatal("expected --chart-version flag")
	}
	originalVersion := chartVersion
	originalChanged := flag.Changed
	defer func() {
		chartVersion = originalVersion
		flag.Changed = originalChanged
	}()
	chartVersion = ""
	flag.Changed = false
	if err := packageCmd.Flags().Parse([]string{"--chart-version", "29.4.0"}); err != nil {
		t.Fatalf("chart-version flag failed to parse: %v", err)
	}
	if chartVersion != "29.4.0" {
		t.Fatalf("chartVersion = %q, want %q", chartVersion, "29.4.0")
	}
}

func TestAppendChartVersionArgs(t *testing.T) {
	base := []string{"pull", "repo/chart"}
	if got := appendChartVersionArgs(append([]string{}, base...), ""); !reflect.DeepEqual(got, base) {
		t.Fatalf("unpinned helm args = %#v, want %#v", got, base)
	}
	wantPinned := []string{"pull", "repo/chart", "--version", "29.4.0"}
	if got := appendChartVersionArgs(append([]string{}, base...), " 29.4.0 "); !reflect.DeepEqual(got, wantPinned) {
		t.Fatalf("pinned helm args = %#v, want %#v", got, wantPinned)
	}
}

func TestHelmPullArgsForLocalAndRemotePins(t *testing.T) {
	wantUnpinned := []string{"pull", "repo/chart", "--untar", "--untardir", "/tmp/chart"}
	if got := helmPullArgs("repo/chart", "/tmp/chart", ""); !reflect.DeepEqual(got, wantUnpinned) {
		t.Fatalf("helmPullArgs unpinned = %#v, want %#v", got, wantUnpinned)
	}
	wantPinned := []string{"pull", "oci://example/charts/prometheus", "--version", "29.4.0", "--untar", "--untardir", "/tmp/chart"}
	if got := helmPullArgs("oci://example/charts/prometheus", "/tmp/chart", "29.4.0"); !reflect.DeepEqual(got, wantPinned) {
		t.Fatalf("helmPullArgs pinned = %#v, want %#v", got, wantPinned)
	}
}

func TestChartDownloadKeyIncludesVersion(t *testing.T) {
	a := chartDownloadKey("oci://example/charts", "prometheus", "")
	b := chartDownloadKey("oci://example/charts", "prometheus", "29.4.0")
	c := chartDownloadKey("oci://example/charts", "prometheus", "29.4.1")
	if a == b || b == c {
		t.Fatalf("chart download keys must distinguish versions: %q %q %q", a, b, c)
	}
}

func TestValidatePackageChartVersion(t *testing.T) {
	chartDef := types.HelmChart{Name: "prometheus", Version: "29.4.0"}
	if err := validatePackageChartVersion("", chartDef); err != nil {
		t.Fatalf("unpinned local chart should be accepted: %v", err)
	}
	if err := validatePackageChartVersion("29.4.0", chartDef); err != nil {
		t.Fatalf("matching pinned local chart should be accepted: %v", err)
	}
	if err := validatePackageChartVersion("29.3.0", chartDef); err == nil {
		t.Fatal("expected mismatched pinned local chart version to fail")
	}
}
