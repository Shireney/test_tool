package main

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func startInstaller(path, dir string) error {
	dir = strings.TrimRight(dir, `\/`)
	args := "/D=" + dir
	updateLog("启动安装程序，默认目录 %s", dir)
	code, err := shellExecute("open", path, args, dir)
	if err == nil {
		return nil
	}
	if code != 5 && !needsElevation(err) {
		return err
	}
	updateLog("当前安装包需要管理员权限，将弹出授权窗口，仍然安装到 %s", dir)
	_, err = shellExecute("runas", path, args, dir)
	return err
}

func shellExecute(verb, path, args, dir string) (uintptr, error) {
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
		windows.SW_SHOWNORMAL,
	)
	if r > 32 {
		return r, nil
	}
	if callErr != nil && callErr != windows.ERROR_SUCCESS {
		return r, fmt.Errorf("启动安装程序失败：%w", callErr)
	}
	return r, fmt.Errorf("启动安装程序失败（%d）", r)
}

func needsElevation(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "elevation") || strings.Contains(text, "要求提升") || strings.Contains(err.Error(), "740")
}

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)
