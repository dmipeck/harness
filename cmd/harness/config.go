package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const (
	keyConfig       = "config"
	keyWindowTitle  = "window.title"
	keyWindowWidth  = "window.width"
	keyWindowHeight = "window.height"

	defaultWindowTitle  = "Harness"
	defaultWindowWidth  = 800
	defaultWindowHeight = 600
)

// appConfig is the native window configuration passed into the app.
type appConfig struct {
	Title  string
	Width  int
	Height int
}

func loadConfig(cmd *cobra.Command) (appConfig, error) {
	v := viper.New()
	v.SetEnvPrefix("HARNESS")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.SetDefault(keyWindowTitle, defaultWindowTitle)
	v.SetDefault(keyWindowWidth, defaultWindowWidth)
	v.SetDefault(keyWindowHeight, defaultWindowHeight)

	for _, key := range []string{keyWindowTitle, keyWindowWidth, keyWindowHeight} {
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

	cfg := appConfig{
		Title:  v.GetString(keyWindowTitle),
		Width:  v.GetInt(keyWindowWidth),
		Height: v.GetInt(keyWindowHeight),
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
