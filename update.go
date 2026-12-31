package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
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

func updateProgress(written, total int64) {
	pct := int64(0)
	totalText := "未知"
	if total > 0 {
		pct = written * 100 / total
		totalText = formatBytes(total)
	}
	if app := application.Get(); app != nil {
		app.Event.Emit("update:progress", fmt.Sprintf("%d|%s|%s", pct, formatBytes(written), totalText))
	}
}

func installTargetDir() string {
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if dirWritable(dir) {
			updateLog("安装到程序所在目录 %s", dir)
			return dir
		}
		updateLog("程序所在目录不可写：%s", dir)
	}
	dir := filepath.Join(os.TempDir(), "TestTool")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		updateLog("创建临时目录失败：%v，改用 %s", err, os.TempDir())
		return os.TempDir()
	}
	updateLog("安装到临时目录 %s", dir)
	return dir
}

func dirWritable(dir string) bool {
	file, err := os.CreateTemp(dir, ".tt-write-*")
	if err != nil {
		return false
	}
	name := file.Name()
	file.Close()
	return os.Remove(name) == nil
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
	dir := installTargetDir()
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
	lastLog := int64(-1)
	lastAt := time.Time{}
	err = provider.Download(ctx, rel, io.MultiWriter(file, hash), func(written, total int64) {
		pct := int64(0)
		if total > 0 {
			pct = written * 100 / total
		}
		now := time.Now()
		if written == total || now.Sub(lastAt) >= 200*time.Millisecond {
			lastAt = now
			updateProgress(written, total)
		}
		logMark := pct / 10
		if total <= 0 {
			logMark = written / (1024 * 1024)
		}
		if logMark != lastLog || written == total {
			lastLog = logMark
			if total > 0 {
				updateLog("已下载 %d%%（%s / %s）", pct, formatBytes(written), formatBytes(total))
			} else {
				updateLog("已下载 %s", formatBytes(written))
			}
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
	if err := startInstaller(path, dir); err != nil {
		updateLog("启动失败：%v", err)
		return err
	}
	updateLog("安装程序已打开，目标目录 %s。本程序即将退出，以便覆盖正在使用的程序文件。", dir)
	go func() {
		time.Sleep(400 * time.Millisecond)
		if app := application.Get(); app != nil {
			app.Quit()
		}
	}()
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
