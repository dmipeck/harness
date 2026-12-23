package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const (
	keyConfig       = "config"
	keyWindowTitle  = "window.title"
	keyWindowWidth  = "window.width"
	keyWindowHeight = "window.height"
	keyModelBaseURL = "model.base_url"
	keyModelName    = "model.name"
	keyModelAPIKey  = "model.api_key"
	// A key file lets builds launched outside the nix wrapper (dev builds, go run)
	// find the same credential as the installed app.
	keyModelAPIKeyFile = "model.api_key_file"
	keyWorkspace       = "workspace"
	keyCommandTimeout  = "command.timeout"
	keySkillsMaxDepth  = "skills.max_depth"

	defaultWindowTitle    = "Harness"
	defaultWindowWidth    = 800
	defaultWindowHeight   = 600
	defaultModelBaseURL   = "https://api.openai.com/v1"
	defaultModelName      = "gpt-4o-mini"
	defaultSkillsMaxDepth = 4
)

// appConfig is the native configuration passed into the app.
type appConfig struct {
	Title          string
	Width          int
	Height         int
	ModelBaseURL   string
	Model          string
	APIKey         string
	Workspace      string
	CommandTimeout time.Duration
	SkillsMaxDepth int
}

func loadConfig(cmd *cobra.Command) (appConfig, error) {
	v := viper.New()
	v.SetEnvPrefix("HARNESS")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.SetDefault(keyWindowTitle, defaultWindowTitle)
	v.SetDefault(keyWindowWidth, defaultWindowWidth)
	v.SetDefault(keyWindowHeight, defaultWindowHeight)
	v.SetDefault(keyModelBaseURL, defaultModelBaseURL)
	v.SetDefault(keyModelName, defaultModelName)
	v.SetDefault(keyWorkspace, defaultWorkspace())
	v.SetDefault(keyCommandTimeout, time.Duration(0))
	v.SetDefault(keySkillsMaxDepth, defaultSkillsMaxDepth)

	for _, key := range []string{keyWindowTitle, keyWindowWidth, keyWindowHeight, keyModelBaseURL, keyModelName, keyModelAPIKey, keyModelAPIKeyFile, keyWorkspace, keyCommandTimeout, keySkillsMaxDepth} {
		if err := v.BindEnv(key); err != nil {
			return appConfig{}, err
		}
	}
	if err := v.BindPFlag(keyWindowTitle, cmd.Flags().Lookup("title")); err != nil {
		return appConfig{}, err
	}
	if err := v.BindPFlag(keyWindowWidth, cmd.Flags().Lookup("width")); err != nil {
		return appConfig{}, err
	}
	if err := v.BindPFlag(keyWindowHeight, cmd.Flags().Lookup("height")); err != nil {
		return appConfig{}, err
	}

	configPath, err := cmd.Flags().GetString(keyConfig)
	if err != nil {
		return appConfig{}, err
	}
	if err := readConfigFile(v, configPath); err != nil {
		return appConfig{}, err
	}

	apiKey := v.GetString(keyModelAPIKey)
	if apiKey == "" {
		keyFile := v.GetString(keyModelAPIKeyFile)
		if keyFile != "" {
			raw, err := os.ReadFile(keyFile)
			if err != nil {
				return appConfig{}, fmt.Errorf("read %s: %w", keyModelAPIKeyFile, err)
			}
			apiKey = strings.TrimSpace(string(raw))
			if apiKey == "" {
				return appConfig{}, fmt.Errorf("%s %s is empty", keyModelAPIKeyFile, keyFile)
			}
		}
	}

	cfg := appConfig{
		Title:          v.GetString(keyWindowTitle),
		Width:          v.GetInt(keyWindowWidth),
		Height:         v.GetInt(keyWindowHeight),
		ModelBaseURL:   strings.TrimRight(v.GetString(keyModelBaseURL), "/"),
		Model:          v.GetString(keyModelName),
		APIKey:         apiKey,
		Workspace:      v.GetString(keyWorkspace),
		CommandTimeout: v.GetDuration(keyCommandTimeout),
		SkillsMaxDepth: v.GetInt(keySkillsMaxDepth),
	}
	if cfg.Title == "" {
		return appConfig{}, fmt.Errorf("%s must not be empty", keyWindowTitle)
	}
	if cfg.Width <= 0 {
		return appConfig{}, fmt.Errorf("%s must be positive", keyWindowWidth)
	}
	if cfg.Height <= 0 {
		return appConfig{}, fmt.Errorf("%s must be positive", keyWindowHeight)
	}
	if cfg.ModelBaseURL == "" {
		return appConfig{}, fmt.Errorf("%s must not be empty", keyModelBaseURL)
	}
	if cfg.Model == "" {
		return appConfig{}, fmt.Errorf("%s must not be empty", keyModelName)
	}
	if cfg.Workspace == "" {
		cfg.Workspace = defaultWorkspace()
	}
	if cfg.CommandTimeout < 0 {
		return appConfig{}, fmt.Errorf("%s must not be negative", keyCommandTimeout)
	}
	if cfg.SkillsMaxDepth <= 0 {
		return appConfig{}, fmt.Errorf("%s must be positive", keySkillsMaxDepth)
	}
	return cfg, nil
}

func readConfigFile(v *viper.Viper, configPath string) error {
	if configPath != "" {
		v.SetConfigFile(configPath)
		if err := v.ReadInConfig(); err != nil {
			return fmt.Errorf("read config: %w", err)
		}
		return nil
	}

	for _, path := range defaultConfigPaths() {
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("read config %s: %w", path, err)
		}
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return fmt.Errorf("read config %s: %w", path, err)
		}
		return nil
	}
	return nil
}

func defaultConfigPaths() []string {
	paths := []string{"harness.yaml"}
	if dir, err := os.UserConfigDir(); err == nil {
		paths = append(paths, filepath.Join(dir, "harness", "config.yaml"))
	}
	return paths
}
