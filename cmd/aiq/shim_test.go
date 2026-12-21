package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/orlenko/aiq/internal/config"
	"github.com/orlenko/aiq/internal/paths"
)

func TestShimInstallProvidersSubset(t *testing.T) {
	if goos == "windows" {
		t.Skip("shims are unsupported on Windows")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("AIQ_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("AIQ_CONFIG", filepath.Join(root, "config.toml"))

	// Default install writes shims for every provider.
	if err := cmdShim([]string{"install"}); err != nil {
		t.Fatalf("default install: %v", err)
	}
	dir := paths.ShimsDir()
	for _, p := range config.Providers {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("default install missing %s shim: %v", p, err)
		}
	}

	// Narrowing to claude removes the other shims and saves the selection.
	if err := cmdShim([]string{"install", "--providers", "claude"}); err != nil {
		t.Fatalf("subset install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "claude")); err != nil {
		t.Errorf("claude shim missing: %v", err)
	}
	for _, p := range []string{"codex", "agy", "copilot"} {
		if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("disabled provider %s shim still exists (err=%v)", p, err)
		}
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ShimProviders(); !reflect.DeepEqual(got, []string{"claude"}) {
		t.Errorf("ShimProviders() = %v, want [claude]", got)
	}

	// Re-running `aiq shim install` without flags respects the saved config.
	if err := cmdShim([]string{"install"}); err != nil {
		t.Fatalf("re-install: %v", err)
	}
	for _, p := range []string{"codex", "agy", "copilot"} {
		if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("re-install recreated disabled shim %s", p)
		}
	}
}

func TestParseShimInstallArgsRejectsBadInput(t *testing.T) {
	for _, args := range [][]string{
		{"--providers"},
		{"--providers", "nope"},
		{"--providers=claude,claude"},
		{"--unknown"},
	} {
		if _, _, err := parseShimInstallArgs(args); err == nil {
			t.Errorf("parseShimInstallArgs(%v) succeeded, want error", args)
		}
	}
}
