package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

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

func updateLog(format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...)
	if app := application.Get(); app != nil {
		app.Event.Emit("update:log", line)
	}
}

func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func checkRelease(ctx context.Context) (*updater.Release, error) {
	updateLog("当前版本 %s，仓库 %s，平台 %s/%s", appVersion, updateRepository, runtime.GOOS, runtime.GOARCH)
	updateLog("请求 GitHub Releases")
	provider, err := newUpdateProvider()
	if err != nil {
		updateLog("创建更新源失败：%v", err)
		return nil, err
	}
	rel, err := provider.Check(ctx, updater.CheckRequest{
		CurrentVersion: appVersion,
		Platform:       runtime.GOOS,
		Arch:           runtime.GOARCH,
	})
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			updateLog("仓库还没有 Release")
			return nil, errors.New("还没有发布版本。推送 v 开头的标签后，GitHub Actions 会发布安装包。")
		}
		updateLog("检查失败：%v", err)
		return nil, err
	}
	if rel == nil {
		updateLog("没有比 %s 更新的版本", appVersion)
		return nil, nil
	}
	updateLog("发现版本 %s，安装包 %s（%s）", rel.Version, rel.Artifact.Filename, formatBytes(rel.Artifact.Size))
	if rel.Verification != nil && len(rel.Verification.Digest) > 0 {
		updateLog("已读取 checksums.txt")
	} else {
		updateLog("发布里没有匹配的 checksums.txt，下载后跳过校验")
	}
	return rel, nil
}

// CheckUpdate looks for a newer GitHub release.
func (s *AppService) CheckUpdate() (UpdateInfo, error) {
	info := UpdateInfo{Current: appVersion, Latest: appVersion}
	rel, err := checkRelease(context.Background())
	if err != nil || rel == nil {
		return info, err
	}
	info.Available = true
	info.Latest = rel.Version
	info.Name = rel.Name
	info.Notes = rel.Notes
	return info, nil
}

// InstallUpdate downloads the NSIS installer and starts it.
func (s *AppService) InstallUpdate() error {
	ctx := context.Background()
	updateLog("准备下载安装包")
	provider, err := newUpdateProvider()
	if err != nil {
		updateLog("创建更新源失败：%v", err)
		return err
	}
	rel, err := checkRelease(ctx)
	if err != nil {
		return err
	}
	if rel == nil {
		err = errors.New("没有可安装的新版本")
		updateLog("%v", err)
		return err
	}
	dir, err := os.MkdirTemp("", "testtool-update")
	if err != nil {
		updateLog("创建临时目录失败：%v", err)
		return err
	}
	name := rel.Artifact.Filename
	if name == "" {
		name = "TestTool-windows-amd64-installer.exe"
	}
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		updateLog("创建安装包文件失败：%v", err)
		return err
	}
	updateLog("开始下载 %s", name)
	hash := sha256.New()
	lastMark := int64(-1)
	err = provider.Download(ctx, rel, io.MultiWriter(file, hash), func(written, total int64) {
		mark := written
		if total > 0 {
			mark = written * 10 / total
		} else if written > 0 {
			mark = written / (1024 * 1024)
		}
		if mark == lastMark && written != total {
			return
		}
		lastMark = mark
		if total > 0 {
			updateLog("已下载 %d%%（%s / %s）", written*100/total, formatBytes(written), formatBytes(total))
		} else {
			updateLog("已下载 %s", formatBytes(written))
		}
	})
	closeErr := file.Close()
	if err != nil {
		updateLog("下载失败：%v", err)
		return err
	}
	if closeErr != nil {
		updateLog("保存安装包失败：%v", closeErr)
		return closeErr
	}
	sum := hash.Sum(nil)
	updateLog("下载完成，保存在 %s", path)
	updateLog("SHA256 %x", sum)
	if rel.Verification != nil && len(rel.Verification.Digest) > 0 {
		if !bytes.Equal(sum, rel.Verification.Digest) {
			updateLog("校验失败，checksums.txt 中的摘要不一致")
			return errors.New("安装包校验失败")
		}
		updateLog("校验通过")
	}
	updateLog("启动安装程序")
	if err := exec.Command(path).Start(); err != nil {
		updateLog("启动失败：%v", err)
		return err
	}
	updateLog("安装程序已打开。请先关闭本程序，再按提示完成安装。")
	return nil
}

// RestartToUpdate swaps in the staged build and restarts.
func (s *AppService) RestartToUpdate() error {
	app := application.Get()
	if app == nil || app.Updater == nil {
		return errors.New("更新中心尚未就绪")
	}
	return app.Updater.Restart(context.Background())
}
