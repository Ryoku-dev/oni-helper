package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Leave stale lock files alone. Only the shell can verify and clear them.
func isLocked() bool {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	markers, err := filepath.Glob(filepath.Join(dir, "qylock.*.locked"))
	return dir == "" || err != nil || len(markers) > 0
}

func parentPid(pid int) (int, error) {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, err
	}
	rest := raw[strings.LastIndex(string(raw), ")")+2:]
	fields := strings.Fields(string(rest))
	if len(fields) < 2 {
		return 0, fmt.Errorf("short stat for %d", pid)
	}
	return strconv.Atoi(fields[1])
}
func oniReadSelection(primary bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := []string{"--no-newline", "--type", "text/plain"}
	if primary {
		return oniPaste(ctx, append(args, "--primary")...)
	}
	types, err := oniPaste(ctx, "--list-types")
	if err != nil || strings.Contains(strings.ToLower(types), "x-kde-passwordmanagerhint") {
		return "", errors.New("Clipboard text is unavailable")
	}
	text, err := oniPaste(ctx, args...)
	if err != nil {
		return "", err
	}
	if after, err := oniPaste(ctx, "--list-types"); err != nil || after != types {
		return "", errors.New("Clipboard text is unavailable")
	}
	return text, nil
}

func oniPaste(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "wl-paste", args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", errors.New("Could not read the selection")
	}
	if err = cmd.Start(); err != nil {
		return "", errors.New("Could not read the selection")
	}
	raw, readErr := io.ReadAll(io.LimitReader(pipe, 65537))
	if len(raw) > 65536 {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	if len(raw) > 65536 {
		return "", errors.New("Selection is too large")
	}
	if readErr != nil || err != nil || !utf8.Valid(raw) || strings.TrimSpace(string(raw)) == "" {
		return "", errors.New("Copy some text, then open Oni")
	}
	return string(raw), nil
}
