package hook

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunStreamsLines(t *testing.T) {
	code, err := Run(t.TempDir(), "echo line1 && echo line2", func(string) {})
	if err != nil || code != 0 {
		t.Fatalf("Run = %d %v", code, err)
	}

	var lines []string
	code, err = Run(t.TempDir(), "echo line1 && echo line2", func(line string) {
		lines = append(lines, line)
	})
	if err != nil || code != 0 {
		t.Fatalf("Run collect = %d %v", code, err)
	}
	if len(lines) != 2 || lines[0] != "line1" || lines[1] != "line2" {
		t.Fatalf("lines = %#v", lines)
	}

	// onLine 为 nil 也应正常完成
	if code, err := Run(t.TempDir(), "echo ignored", nil); err != nil || code != 0 {
		t.Fatalf("Run nil callback = %d %v", code, err)
	}
}

func TestRunNonZeroExit(t *testing.T) {
	code, err := Run(t.TempDir(), "exit 3", nil)
	if err == nil || code != 3 {
		t.Fatalf("Run exit = %d %v", code, err)
	}
}

func TestRunUsesDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("marker-content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := "cat marker.txt"
	if runtime.GOOS == "windows" {
		command = "type marker.txt"
	}
	var got []string
	code, err := Run(dir, command, func(line string) { got = append(got, line) })
	if err != nil || code != 0 {
		t.Fatalf("Run = %d %v", code, err)
	}
	if len(got) != 1 || strings.TrimSpace(got[0]) != "marker-content" {
		t.Fatalf("got = %#v", got)
	}
}

func TestRunStartFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-dir")
	code, err := Run(missing, "echo hi", nil)
	if err == nil || code != -1 {
		t.Fatalf("Run missing dir = %d %v", code, err)
	}
}