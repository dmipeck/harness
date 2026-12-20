package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(mustRootCmd(t))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Title != defaultWindowTitle {
		t.Errorf("title = %q, want %q", cfg.Title, defaultWindowTitle)
	}
	if cfg.Width != defaultWindowWidth {
		t.Errorf("width = %d, want %d", cfg.Width, defaultWindowWidth)
	}
	if cfg.Height != defaultWindowHeight {
		t.Errorf("height = %d, want %d", cfg.Height, defaultWindowHeight)
	}
}

func TestLoadConfigFromFile(t *testing.T) {
	path := writeConfig(t, "window:\n  title: FromFile\n  width: 640\n  height: 480\n")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Title != "FromFile" {
		t.Errorf("title = %q, want FromFile", cfg.Title)
	}
	if cfg.Width != 640 {
		t.Errorf("width = %d, want 640", cfg.Width)
	}
	if cfg.Height != 480 {
		t.Errorf("height = %d, want 480", cfg.Height)
	}
}

func TestLoadConfigEnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "window:\n  title: FromFile\n  width: 640\n  height: 480\n")
	t.Setenv("HARNESS_WINDOW_TITLE", "FromEnv")
	t.Setenv("HARNESS_WINDOW_WIDTH", "900")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Title != "FromEnv" {
		t.Errorf("title = %q, want FromEnv", cfg.Title)
	}
	if cfg.Width != 900 {
		t.Errorf("width = %d, want 900", cfg.Width)
	}
	if cfg.Height != 480 {
		t.Errorf("height = %d, want 480", cfg.Height)
	}
}

func TestLoadConfigFlagOverridesEnv(t *testing.T) {
	t.Setenv("HARNESS_WINDOW_TITLE", "FromEnv")
	t.Setenv("HARNESS_WINDOW_WIDTH", "900")
	cmd := mustRootCmd(t, "--title", "FromFlag", "--width", "1024")
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Title != "FromFlag" {
		t.Errorf("title = %q, want FromFlag", cfg.Title)
	}
	if cfg.Width != 1024 {
		t.Errorf("width = %d, want 1024", cfg.Width)
	}
	if cfg.Height != defaultWindowHeight {
		t.Errorf("height = %d, want %d", cfg.Height, defaultWindowHeight)
	}
}

func TestLoadConfigMissingExplicitFile(t *testing.T) {
	cmd := mustRootCmd(t, "--config", filepath.Join(t.TempDir(), "missing.yaml"))
	if _, err := loadConfig(cmd); err == nil {
		t.Fatal("expected error for missing config file")
	}
}

func TestHelpDoesNotRequireDisplay(t *testing.T) {
	cmd := newRootCmd()
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func mustRootCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()
	cmd := newRootCmd()
	cmd.SetArgs(args)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "harness.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
