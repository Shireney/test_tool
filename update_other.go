//go:build !windows

package main

import "errors"

func startInstaller(path, dir string) error {
	return errors.New("安装程序只能在 Windows 上启动")
}
