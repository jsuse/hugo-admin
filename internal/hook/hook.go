// Package hook 在指定目录内经平台 shell 执行命令，供启动/发布等前置钩子复用。
package hook

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const maxLineBytes = 1 << 20

// Run 在 dir 下经平台 shell 执行 command，并把 stdout/stderr 逐行回调给 onLine
// （行已 TrimSpace、跳过空行；onLine 可为 nil）。返回子进程退出码：
// 命令无法启动时为 -1 且 err 非 nil；非零退出时 err 为 *exec.ExitError。
// 不设超时：钩子可能包含耗时数分钟的外部调用（如整站翻译）。
func Run(dir, command string, onLine func(string)) (int, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		cmd = exec.Command(shell, "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir = dir

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return -1, err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && onLine != nil {
			onLine(line)
		}
	}
	if scanner.Err() != nil {
		// 超长行等读取错误：排空管道，避免子进程写阻塞导致 Wait 永久挂起
		_, _ = io.Copy(io.Discard, stdout)
	}

	waitErr := cmd.Wait()
	if waitErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitErr.ExitCode(), waitErr
	}
	return -1, waitErr
}