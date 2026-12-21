package main

import (
	"errors"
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

func TestDoctorSelectedShims(t *testing.T) {
	if goos == "windows" {
		t.Skip("no provider shims")
	}
	for _, tc := range []struct {
		name                            string
		shadow, stale, missing, nonexec bool
		want                            string
	}{
		{name: "enabled only"},
		{name: "similar path prefix", shadow: true, want: "path"},
		{name: "disabled remains", stale: true, want: "shims"},
		{name: "missing", missing: true, want: "shims"},
		{name: "not executable", nonexec: true, want: "shims"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("AIQ_DATA_DIR", root)
			t.Setenv("AIQ_CONFIG", filepath.Join(root, "config.toml"))
			if err := cmdShim([]string{"install", "--providers", "claude"}); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			dir := paths.ShimsDir()
			t.Setenv("PATH", dir)
			shim := filepath.Join(dir, "claude")
			if tc.shadow {
				if err := os.Mkdir(dir+"-other", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir+"-other", "claude"), []byte("#!/bin/sh\n"), 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", dir+"-other"+string(os.PathListSeparator)+dir)
			}
			if tc.stale {
				if err := os.MkdirAll(filepath.Join(dir, "codex", "keep"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := cmdShim([]string{"install"}); err == nil {
					t.Fatal("failed removal reported success")
				}
			}
			if tc.missing {
				if err := os.Remove(shim); err != nil {
					t.Fatal(err)
				}
			}
			if tc.nonexec {
				if err := os.Chmod(shim, 0600); err != nil {
					t.Fatal(err)
				}
			}
			r := &doctorReport{byKey: map[string]*doctorFix{}}
			(&app{cfg: cfg}).checkProviderShims(r, &doctorFix{key: "shims"})
			if tc.want == "" && len(r.fixes) != 0 || tc.want != "" && r.byKey[tc.want] == nil {
				t.Fatalf("wanted fix %q, got %v", tc.want, r.byKey)
			}
		})
	}
}

func TestShimInstallLeavesUnmanagedFilesAlone(t *testing.T) {
	if goos == "windows" {
		t.Skip("no provider shims")
	}
	for _, name := range []string{"file", "symlink"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("AIQ_DATA_DIR", root)
			t.Setenv("AIQ_CONFIG", filepath.Join(root, "config.toml"))
			dir := paths.ShimsDir()
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "codex")
			if name == "symlink" {
				target := filepath.Join(root, "original")
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte("custom"), 0700); err != nil {
				t.Fatal(err)
			}
			for _, providers := range []string{"claude", "codex"} {
				if err := cmdShim([]string{"install", "--providers", providers}); err == nil {
					t.Fatal("accepted unmanaged file")
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != "custom" {
					t.Fatal("changed unmanaged file")
				}
				if _, err := os.Stat(paths.ConfigFile()); !os.IsNotExist(err) {
					t.Fatal("saved selection before preflight")
				}
			}
		})
	}
}

func TestShimInstallReportsRemovalFailure(t *testing.T) {
	if goos == "windows" || os.Geteuid() == 0 {
		t.Skip("requires ordinary Unix permissions")
	}
	root := t.TempDir()
	t.Setenv("AIQ_DATA_DIR", root)
	t.Setenv("AIQ_CONFIG", filepath.Join(root, "config.toml"))
	if err := cmdShim([]string{"install"}); err != nil {
		t.Fatal(err)
	}
	dir := paths.ShimsDir()
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if err := cmdShim([]string{"install", "--providers", "claude"}); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected removal permission error, got %v", err)
	}
}
