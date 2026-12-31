package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func startInstaller(path, dir string) error {
	dir = strings.TrimRight(dir, `\/`)
	removeExtraShortcuts()
	image := "TT.exe"
	if exe, err := os.Executable(); err == nil && filepath.Base(exe) != "" {
		image = filepath.Base(exe)
	}
	app := filepath.Join(dir, "TT.exe")
	script := filepath.Join(os.TempDir(), "testtool-relaunch.cmd")
	body := strings.Join([]string{
		"@echo off",
		"set /a n=0",
		":waitapp",
		fmt.Sprintf("tasklist /FI \"IMAGENAME eq %s\" | find /I \"%s\" >nul", image, image),
		"if errorlevel 1 goto install",
		"set /a n+=1",
		"if %n% geq 30 goto install",
		"ping -n 2 127.0.0.1 >nul",
		"goto waitapp",
		":install",
		fmt.Sprintf("\"%s\" /S /D=%s", path, dir),
		"if not errorlevel 1 goto open",
		fmt.Sprintf("powershell -NoProfile -Command \"Start-Process -FilePath '%s' -ArgumentList '/S','/D=%s' -Verb RunAs -Wait\"", strings.ReplaceAll(path, "'", "''"), dir),
		":open",
		fmt.Sprintf("start \"\" \"%s\"", app),
		"",
	}, "\r\n")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		return err
	}
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	updateLog("静默安装到 %s，完成后自动打开", dir)
	_, err := shellExecute("open", comspec, "/c \""+script+"\"", os.TempDir(), windows.SW_HIDE)
	return err
}

func removeExtraShortcuts() {
	names := []string{"TestTool.lnk", "TT.lnk"}
	var dirs []string
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil {
		dirs = append(dirs, dir)
	}
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_PublicDesktop, 0); err == nil {
		dirs = append(dirs, dir)
	}
	removed := 0
	for _, dir := range dirs {
		for _, name := range names {
			if os.Remove(filepath.Join(dir, name)) == nil {
				removed++
			}
		}
	}
	if removed > 0 {
		updateLog("已去掉 %d 个旧快捷方式", removed)
	}
}

func shellExecute(verb, path, args, dir string, show int32) (uintptr, error) {
	verbPtr, err := windows.UTF16PtrFromString(verb)
	if err != nil {
		return 0, err
	}
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	argsPtr, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return 0, err
	}
	dirPtr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(argsPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(show),
	)
	if r > 32 {
		return r, nil
	}
	if callErr != nil && callErr != windows.ERROR_SUCCESS {
		return r, fmt.Errorf("启动安装程序失败：%w", callErr)
	}
	return r, fmt.Errorf("启动安装程序失败（%d）", r)
}

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)
