package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func newUpdateProvider() (*githubprovider.Provider, error) {
	return githubprovider.New(githubprovider.Config{
		Repository:    updateRepository,
		ChecksumAsset: "checksums.txt",
		AssetMatcher:  nsisMatcher,
	})
}

func nsisMatcher(req updater.CheckRequest, assets []githubprovider.ReleaseAsset) int {
	arch := strings.ToLower(req.Arch)
	for i, asset := range assets {
		name := strings.ToLower(asset.Name)
		if !strings.HasSuffix(name, ".exe") || !strings.Contains(name, "installer") {
			continue
		}
		if arch == "amd64" && !strings.Contains(name, "amd64") && !strings.Contains(name, "x64") {
			continue
		}
		if arch == "arm64" && !strings.Contains(name, "arm64") && !strings.Contains(name, "aarch64") {
			continue
		}
		return i
	}
	return -1
}

func setupUpdater(app *application.App) error {
	provider, err := newUpdateProvider()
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

// InstallUpdate downloads the NSIS installer and starts it.
func (s *AppService) InstallUpdate() error {
	provider, err := newUpdateProvider()
	if err != nil {
		return err
	}
	ctx := context.Background()
	rel, err := provider.Check(ctx, updater.CheckRequest{
		CurrentVersion: appVersion,
		Platform:       runtime.GOOS,
		Arch:           runtime.GOARCH,
	})
	if err != nil {
		return err
	}
	if rel == nil {
		return errors.New("没有可安装的新版本")
	}
	dir, err := os.MkdirTemp("", "testtool-update")
	if err != nil {
		return err
	}
	name := rel.Artifact.Filename
	if name == "" {
		name = "TestTool-windows-amd64-installer.exe"
	}
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	hash := sha256.New()
	err = provider.Download(ctx, rel, io.MultiWriter(file, hash), nil)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if rel.Verification != nil && len(rel.Verification.Digest) > 0 && !bytes.Equal(hash.Sum(nil), rel.Verification.Digest) {
		return errors.New("安装包校验失败")
	}
	return exec.Command(path).Start()
}

// RestartToUpdate swaps in the staged build and restarts.
func (s *AppService) RestartToUpdate() error {
	app := application.Get()
	if app == nil || app.Updater == nil {
		return errors.New("更新中心尚未就绪")
	}
	return app.Updater.Restart(context.Background())
}
