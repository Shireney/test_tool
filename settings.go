package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "TestTool", "settings.json"), nil
}

func loadSettings() Settings {
	settings := defaultSettings()
	path, err := settingsPath()
	if err != nil {
		return settings
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return settings
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return defaultSettings()
	}
	if settings.Mode != "cloud" {
		settings.Mode = "local"
	}
	if settings.Local.BaseURL == "" {
		settings.Local.BaseURL = defaultSettings().Local.BaseURL
	}
	if settings.Local.Model == "" {
		settings.Local.Model = defaultSettings().Local.Model
	}
	if settings.Cloud.BaseURL == "" {
		settings.Cloud.BaseURL = defaultSettings().Cloud.BaseURL
	}
	if settings.Cloud.Model == "" {
		settings.Cloud.Model = defaultSettings().Cloud.Model
	}
	if settings.TestBaseURL == "" {
		settings.TestBaseURL = defaultSettings().TestBaseURL
	}
	return settings
}

func saveSettings(settings Settings) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
