package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"ryoku/oni/internal/engine"
)

const usage = "Usage: oni-helper serve | tap | open | summon | dismiss | status | enable | disable"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "oni-helper:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(usage)
		return nil
	}
	if args[0] == "browser-host" {
		return browserHost()
	}
	if len(args) != 1 {
		return errors.New(usage)
	}
	action := args[0]
	switch action {
	case "serve":
		return serve()
	case "open", "tap", "summon", "dismiss":
		action = "oni.helper." + action
	case "ui", "status", "enable", "disable":
	default:
		return errors.New(usage)
	}
	conn, err := connectHelper()
	if err != nil {
		return fmt.Errorf("start oni-helper.service first (%w)", err)
	}
	defer conn.Close()
	if action == "ui" {
		return uiBridge(conn)
	}
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	if err = json.NewEncoder(conn).Encode(request{ID: 1, Method: action, Args: json.RawMessage(`{}`)}); err != nil {
		return err
	}
	var response reply
	if err = json.NewDecoder(conn).Decode(&response); err != nil {
		return err
	}
	if !response.OK {
		return errors.New(response.Error)
	}
	if response.Value != nil {
		return json.NewEncoder(os.Stdout).Encode(response.Value)
	}
	return nil
}

func serve() error {
	l, err := listenHelper()
	if err != nil {
		return err
	}
	defer l.Close()
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local/state")
	}
	if err = os.MkdirAll(filepath.Join(state, "oni-helper"), 0700); err != nil {
		return err
	}
	e := engine.New()
	defer e.Close()
	os.Unsetenv("ONI_HELPER_API_KEY")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	d := &daemon{engine: e}
	if err = d.init(filepath.Join(config, "oni-helper", "settings.json")); err != nil {
		return err
	}
	if epoch, err := d.oniHelper.access(); err == nil {
		d.oniHelper.refreshMenu(epoch)
	}
	defer func() {
		d.oniHelper.configure(false, nil)
		d.oniHelper.bg.Wait()
		oniA11y.expire()
	}()
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	caps, _ := exec.CommandContext(probe, "ryoku", "wm", "caps").Output()
	cancel()
	var wm struct{ Supports []string }
	if json.Unmarshal(caps, &wm) == nil {
		d.hasPointer = slices.Contains(wm.Supports, "pointerPosition")
	}

	ui := filepath.Join(home, ".local/share/oni-helper/ui")
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "qs", "-n", "-p", ui)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(self)+":"+os.Getenv("PATH"))
	for _, name := range []string{"QML_IMPORT_PATH", "QML2_IMPORT_PATH"} {
		path := filepath.Join(home, ".local/lib/qt6/qml")
		if extra := os.Getenv(name); extra != "" {
			path += ":" + extra
		}
		cmd.Env = append(cmd.Env, name+"="+path)
	}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err = cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait(); stop() }()
	err = d.serve(ctx, l)
	stop()
	if uiErr := <-exited; uiErr != nil && !errors.Is(uiErr, context.Canceled) && cmd.ProcessState.ExitCode() != -1 {
		return fmt.Errorf("Quickshell: %w", uiErr)
	}
	return err
}
