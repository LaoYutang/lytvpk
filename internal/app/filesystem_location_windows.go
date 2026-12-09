//go:build windows

package app

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func openFileLocationCommand(path string) (*exec.Cmd, error) {
	path = filepath.FromSlash(path)
	cmd := exec.Command("explorer", "/select,", path)
	if strings.Contains(path, ",") {
		// Explorer 按逗号分隔参数，即使路径不含空格也要用双引号包住。
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CmdLine: `explorer.exe /select,"` + path + `"`,
		}
	}
	return cmd, nil
}
