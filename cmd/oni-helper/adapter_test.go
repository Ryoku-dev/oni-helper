package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"golang.org/x/sys/unix"
	"os/exec"
	"ryoku/oni/internal/gate"
	"strings"
	"testing"
	"time"
)

// Keep the original scripted engine fixtures out of the installed executable.
type scriptEngine struct{}

func (scriptEngine) Call(ctx context.Context, in []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ryoni", args...)
	cmd.Stdin = bytes.NewReader(in)
	return cmd.Output()
}
func (scriptEngine) Stream(ctx context.Context, in []byte, emit func([]byte), args ...string) error {
	cmd := exec.CommandContext(ctx, "ryoni", args...)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		emit(sc.Bytes())
	}
	err = cmd.Wait()
	if cmd.ProcessState.ExitCode() == 3 {
		return context.Canceled
	}
	if err != nil && stderr.Len() > 0 {
		return errors.New(stderr.String())
	}
	return err
}
func busWaitFor(t *testing.T, label string, fn func() bool) {
	t.Helper()
	end := time.Now().Add(4 * time.Second)
	for !fn() {
		if time.Now().After(end) {
			t.Fatal("timeout waiting for", label)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func (s *settingsStore) read(path string) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v any
	_ = json.Unmarshal(s.current, &v)
	for _, k := range strings.Split(strings.TrimPrefix(path, "oni."), ".") {
		v = v.(map[string]any)[k]
	}
	return v
}
func (s *settingsStore) boolAt(path string) bool { return s.read(path).(bool) }
func (s *settingsStore) stringsAt(path string) []string {
	var out []string
	for _, v := range s.read(path).([]any) {
		out = append(out, v.(string))
	}
	return out
}

func pidAlive(pid int) bool { return unix.Kill(pid, 0) == nil }

func (scriptEngine) SetTarget(gate.Target) {}
