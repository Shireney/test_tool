package main

import (
	"context"
	"errors"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	githubprovider "github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// UpdateInfo is what the update center shows after a check.
type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Name      string `json:"name"`
	Notes     string `json:"notes"`
	Available bool   `json:"available"`
}

func setupUpdater(app *application.App) error {
	provider, err := githubprovider.New(githubprovider.Config{
		Repository:    updateRepository,
		ChecksumAsset: "checksums.txt",
	})
	if err != nil {
		return err
	}
	return app.Updater.Init(updater.Config{
		CurrentVersion: appVersion,
		Providers:      []updater.Provider{provider},
		Window:         updater.WindowNone,
	})
}

// CheckUpdate looks for a newer GitHub release.
func (s *AppService) CheckUpdate() (UpdateInfo, error) {
	info := UpdateInfo{Current: appVersion, Latest: appVersion}
	app := application.Get()
	if app == nil || app.Updater == nil {
		return info, errors.New("更新中心尚未就绪")
	}
	rel, err := app.Updater.Check(context.Background())
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			return info, errors.New("还没有发布版本。推送 v 开头的标签后，GitHub Actions 会发布安装包。")
		}
		return info, err
	}
	if rel == nil {
		return info, nil
	}
	info.Available = true
	info.Latest = rel.Version
	info.Name = rel.Name
	info.Notes = rel.Notes
	return info, nil
}

// InstallUpdate downloads the release found by CheckUpdate and stages it.
func (s *AppService) InstallUpdate() error {
	app := application.Get()
	if app == nil || app.Updater == nil {
		return errors.New("更新中心尚未就绪")
	}
	return app.Updater.DownloadAndInstall(context.Background())
}

// RestartToUpdate swaps in the staged build and restarts.
func (s *AppService) RestartToUpdate() error {
	app := application.Get()
	if app == nil || app.Updater == nil {
		return errors.New("更新中心尚未就绪")
	}
	return app.Updater.Restart(context.Background())
}
