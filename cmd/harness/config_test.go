package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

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
	if cfg.ModelBaseURL != defaultModelBaseURL {
		t.Errorf("model base URL = %q, want %q", cfg.ModelBaseURL, defaultModelBaseURL)
	}
	if cfg.Model != defaultModelName {
		t.Errorf("model = %q, want %q", cfg.Model, defaultModelName)
	}
	if cfg.APIKey != "" {
		t.Errorf("API key = %q, want empty", cfg.APIKey)
	}
	wantWorkspace, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspace != wantWorkspace {
		t.Errorf("workspace = %q, want process cwd %q", cfg.Workspace, wantWorkspace)
	}
	if cfg.CommandTimeout != 0 {
		t.Errorf("command timeout = %s, want off", cfg.CommandTimeout)
	}
	if cfg.SkillsMaxDepth != 4 {
		t.Errorf("skills max depth = %d, want 4", cfg.SkillsMaxDepth)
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

func TestLoadConfigWorkspaceFromFile(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "project")
	path := writeConfig(t, "workspace: "+workspace+"\n")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspace != workspace {
		t.Errorf("workspace = %q, want %q", cfg.Workspace, workspace)
	}
}

func TestLoadConfigWorkspaceEnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "workspace: /from/file\n")
	t.Setenv("HARNESS_WORKSPACE", "/from/env")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspace != "/from/env" {
		t.Errorf("workspace = %q, want /from/env", cfg.Workspace)
	}
}

func TestLoadConfigModelFromFile(t *testing.T) {
	path := writeConfig(t, "model:\n  base_url: http://127.0.0.1:8080/v1\n  name: local-model\n  api_key: file-key\n")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelBaseURL != "http://127.0.0.1:8080/v1" {
		t.Errorf("model base URL = %q, want http://127.0.0.1:8080/v1", cfg.ModelBaseURL)
	}
	if cfg.Model != "local-model" {
		t.Errorf("model = %q, want local-model", cfg.Model)
	}
	if cfg.APIKey != "file-key" {
		t.Errorf("API key = %q, want file-key", cfg.APIKey)
	}
}

func TestLoadConfigModelEnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "model:\n  base_url: http://127.0.0.1:8080/v1\n  name: from-file\n  api_key: file-key\n")
	t.Setenv("HARNESS_MODEL_BASE_URL", "http://127.0.0.1:9090/v1")
	t.Setenv("HARNESS_MODEL_NAME", "from-env")
	t.Setenv("HARNESS_MODEL_API_KEY", "env-key")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelBaseURL != "http://127.0.0.1:9090/v1" {
		t.Errorf("model base URL = %q, want http://127.0.0.1:9090/v1", cfg.ModelBaseURL)
	}
	if cfg.Model != "from-env" {
		t.Errorf("model = %q, want from-env", cfg.Model)
	}
	if cfg.APIKey != "env-key" {
		t.Errorf("API key = %q, want env-key", cfg.APIKey)
	}
}

func TestLoadConfigAPIKeyFromEnv(t *testing.T) {
	path := writeConfig(t, "model:\n  base_url: http://127.0.0.1:8080/v1\n  name: local-model\n")
	t.Setenv("HARNESS_MODEL_API_KEY", "env-only-key")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "env-only-key" {
		t.Errorf("API key = %q, want env-only-key", cfg.APIKey)
	}
}

func TestLoadConfigAPIKeyFromFile(t *testing.T) {
	t.Setenv("HARNESS_MODEL_API_KEY", "")
	keyPath := filepath.Join(t.TempDir(), "deepseek-key")
	if err := os.WriteFile(keyPath, []byte("file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := writeConfig(t, "model:\n  api_key_file: "+keyPath+"\n")
	cfg, err := loadConfig(mustRootCmd(t, "--config", path))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "file-key" {
		t.Errorf("API key = %q, want file-key", cfg.APIKey)
	}
}

func TestLoadConfigEnvAPIKeyOverridesKeyFile(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "deepseek-key")
	if err := os.WriteFile(keyPath, []byte("file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := writeConfig(t, "model:\n  api_key_file: "+keyPath+"\n")
	t.Setenv("HARNESS_MODEL_API_KEY", "env-key")
	cfg, err := loadConfig(mustRootCmd(t, "--config", path))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "env-key" {
		t.Errorf("API key = %q, want env-key", cfg.APIKey)
	}
}

func TestLoadConfigRejectsMissingAPIKeyFile(t *testing.T) {
	path := writeConfig(t, "model:\n  api_key_file: "+filepath.Join(t.TempDir(), "missing")+"\n")
	if _, err := loadConfig(mustRootCmd(t, "--config", path)); err == nil {
		t.Fatal("expected error for missing model.api_key_file")
	}
}

func TestLoadConfigRejectsEmptyAPIKeyFile(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "empty-key")
	if err := os.WriteFile(keyPath, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := writeConfig(t, "model:\n  api_key_file: "+keyPath+"\n")
	if _, err := loadConfig(mustRootCmd(t, "--config", path)); err == nil {
		t.Fatal("expected error for empty model.api_key_file")
	}
}

func TestLoadConfigAPIKeyFileReachesProviderRequest(t *testing.T) {
	t.Setenv("HARNESS_MODEL_API_KEY", "")
	keyPath := filepath.Join(t.TempDir(), "deepseek-key")
	if err := os.WriteFile(keyPath, []byte("file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		writeOpenAIThinkingSSE(w, "", "ok")
	}))
	t.Cleanup(server.Close)
	path := writeConfig(t, "model:\n  base_url: "+server.URL+"/v1\n  name: test-model\n  api_key_file: "+keyPath+"\n")
	cfg, err := loadConfig(mustRootCmd(t, "--config", path))
	if err != nil {
		t.Fatal(err)
	}
	stream := newOpenAIStream(cfg.ModelBaseURL, cfg.Model, cfg.APIKey)
	if _, err := stream.Stream(context.Background(), []chatMessage{{Role: "user", Content: "ping"}}, func(string) error { return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if authHeader != "Bearer file-key" {
		t.Errorf("Authorization header = %q, want Bearer file-key", authHeader)
	}
}

func TestLoadConfigCommandTimeoutFromFile(t *testing.T) {
	path := writeConfig(t, "command:\n  timeout: 200ms\n")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CommandTimeout != 200*time.Millisecond {
		t.Errorf("command timeout = %s, want 200ms", cfg.CommandTimeout)
	}
}

func TestLoadConfigCommandTimeoutEnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "command:\n  timeout: 200ms\n")
	t.Setenv("HARNESS_COMMAND_TIMEOUT", "1s")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CommandTimeout != time.Second {
		t.Errorf("command timeout = %s, want 1s", cfg.CommandTimeout)
	}
}

func TestLoadConfigSkillsMaxDepthFromFile(t *testing.T) {
	path := writeConfig(t, "skills:\n  max_depth: 2\n")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SkillsMaxDepth != 2 {
		t.Errorf("skills max depth = %d, want 2", cfg.SkillsMaxDepth)
	}
}

func TestLoadConfigSkillsMaxDepthEnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "skills:\n  max_depth: 2\n")
	t.Setenv("HARNESS_SKILLS_MAX_DEPTH", "5")
	cmd := mustRootCmd(t, "--config", path)
	cfg, err := loadConfig(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SkillsMaxDepth != 5 {
		t.Errorf("skills max depth = %d, want 5", cfg.SkillsMaxDepth)
	}
}

func TestLoadConfigRejectsNonPositiveSkillsMaxDepth(t *testing.T) {
	t.Run("file zero", func(t *testing.T) {
		path := writeConfig(t, "skills:\n  max_depth: 0\n")
		if _, err := loadConfig(mustRootCmd(t, "--config", path)); err == nil {
			t.Fatal("expected error for non-positive skills.max_depth")
		}
	})
	t.Run("file negative", func(t *testing.T) {
		path := writeConfig(t, "skills:\n  max_depth: -1\n")
		if _, err := loadConfig(mustRootCmd(t, "--config", path)); err == nil {
			t.Fatal("expected error for negative skills.max_depth")
		}
	})
	t.Run("env zero", func(t *testing.T) {
		t.Setenv("HARNESS_SKILLS_MAX_DEPTH", "0")
		if _, err := loadConfig(mustRootCmd(t)); err == nil {
			t.Fatal("expected error for non-positive HARNESS_SKILLS_MAX_DEPTH")
		}
	})
}

func TestLoadConfigSkillsMaxDepthHasNoCLIFlag(t *testing.T) {
	cmd := newRootCmd()
	for _, name := range []string{"skills.max_depth", "skills.max-depth", "max-depth", "max_depth"} {
		if cmd.Flags().Lookup(name) != nil {
			t.Errorf("unexpected CLI flag %q", name)
		}
	}
	if err := cmd.ParseFlags([]string{"--max-depth", "2"}); err == nil {
		t.Fatal("expected unknown --max-depth flag error")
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
