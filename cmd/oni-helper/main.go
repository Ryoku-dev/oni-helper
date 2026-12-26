package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"syscall"
	"time"

	"ryoku/oni/internal/engine"
)

const usage = "Usage: oni-helper serve | toggle | open | summon | dismiss | ask <app> | decide <plan> yes|no | settings | preferences | configure | exclusions | include | status | version | enable | disable | shortcuts status|repair | browser status|enable|disable|list|setup|install <id>|remove <id>|open <id>"

func main() {
	if err := run(os.Args[1:]); err != nil {
		var code exitCode
		if errors.As(err, &code) {
			os.Exit(int(code))
		}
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
	if args[0] == "shortcuts" {
		if len(args) != 2 || (args[1] != "status" && args[1] != "repair") {
			return errors.New(usage)
		}
		return setupTool("shortcuts.py", args[1:]...)
	}
	if args[0] == "browser" {
		if len(args) == 2 && (args[1] == "status" || args[1] == "enable" || args[1] == "disable") {
			args = []string{"browser." + args[1]}
		} else {
			return browserSetup(args[1:])
		}
	}
	if args[0] == "ask" {
		return askCommand(args[1:])
	}
	if args[0] == "decide" {
		if len(args) != 3 || args[2] != "yes" && args[2] != "no" {
			return errors.New(usage)
		}
		body, _ := json.Marshal(map[string]any{"plan": args[1], "yes": args[2] == "yes"})
		response, err := callService("oni.helper.decide", body, false)
		if err == nil && !response.OK {
			err = errors.New(response.Error)
		}
		return err
	}
	if len(args) != 1 {
		return errors.New(usage)
	}
	action := args[0]
	switch action {
	case "version":
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					fmt.Println(setting.Value)
					return nil
				}
			}
		}
		fmt.Println("unknown")
		return nil
	case "serve":
		return serve()
	case "settings":
		return openSettings()
	case "open", "toggle", "summon", "dismiss":
		action = "oni.helper." + action
	case "ui", "preferences", "configure", "exclusions", "include", "status", "enable", "disable", "browser.status", "browser.enable", "browser.disable":
	default:
		return errors.New(usage)
	}
	conn, err := dialService(action == "oni.helper.toggle" || action == "oni.helper.summon" || action == "oni.helper.open" || action == "enable")
	if err != nil {
		return err
	}
	defer conn.Close()
	if action == "ui" {
		return uiBridge(conn)
	}
	body := json.RawMessage(`{}`)
	if action == "configure" || action == "include" {
		body, err = io.ReadAll(io.LimitReader(os.Stdin, 4097))
		if err != nil || len(body) > 4096 || !json.Valid(body) {
			return errors.New("expected a settings object")
		}
	}
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	if err = json.NewEncoder(conn).Encode(request{ID: 1, Method: action, Args: body}); err != nil {
		return err
	}
	var response reply
	if err = json.NewDecoder(conn).Decode(&response); err != nil {
		return err
	}
	if !response.OK {
		if (action == "oni.helper.summon" || action == "oni.helper.toggle" || action == "oni.helper.open") && response.Error == errOniHelperOff.Error() {
			return openSettings()
		}
		return errors.New(response.Error)
	}
	if action == "enable" || action == "browser.enable" || action == "configure" {
		var patch struct{ Enabled, Browser bool }
		_ = json.Unmarshal(body, &patch)
		prefs, _ := response.Value.(map[string]any)
		if prefs["enabled"] == true {
			if action == "enable" || patch.Enabled {
				integrate("shortcuts", "repair")
			}
			if prefs["browser"] == true && (action != "configure" || patch.Enabled || patch.Browser) {
				integrate("browser", "setup")
			}
		}
	}
	if action == "enable" || action == "disable" || action == "browser.enable" || action == "browser.disable" {
		return nil // preserve the CLI's quiet switch commands
	}
	if response.Value != nil {
		return json.NewEncoder(os.Stdout).Encode(response.Value)
	}
	return nil
}

// dialService reaches the running service, starting it first when start is set.
func dialService(start bool) (net.Conn, error) {
	conn, err := connectHelper()
	if err != nil && start {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if exec.CommandContext(ctx, "systemctl", "--user", "start", "oni-helper.service").Run() == nil {
			for err != nil && ctx.Err() == nil {
				time.Sleep(50 * time.Millisecond)
				conn, err = connectHelper()
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("start oni-helper.service first (%w)", err)
	}
	return conn, nil
}

func callService(method string, body json.RawMessage, start bool) (reply, error) {
	var response reply
	conn, err := dialService(start)
	if err != nil {
		return response, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	if err = json.NewEncoder(conn).Encode(request{ID: 1, Method: method, Args: body}); err == nil {
		err = json.NewDecoder(conn).Decode(&response)
	}
	return response, err
}

// exitCode ends the program with a code of its own and nothing more to say.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit %d", int(e)) }

const exitHelperOff exitCode = 3

// askCommand is what an app's Ask button runs: the context on stdin, or none.
func askCommand(args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	var given []byte
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice == 0 {
		if given, err = io.ReadAll(io.LimitReader(os.Stdin, oniAskContextMax+1)); err != nil {
			return errors.New("Oni Helper could not read what the app sent.")
		}
	}
	given = bytes.TrimSpace(given)
	if len(given) == 0 {
		given = []byte(`{}`)
	}
	if len(given) > oniAskContextMax || !json.Valid(given) {
		return errors.New("Oni Helper could not read what the app sent.")
	}
	body, _ := json.Marshal(map[string]any{"app": args[0], "context": json.RawMessage(given)})
	response, err := callService("oni.helper.ask", body, true)
	switch {
	case err != nil:
		return errors.New("Oni Helper did not start. Try again.")
	case response.OK:
		return nil
	case response.Error != errOniHelperOff.Error():
		return errors.New(response.Error)
	}
	// open the switch for the person, without waiting for that window
	if path, err := exec.LookPath("ryoku-ryoni"); err == nil {
		cmd := exec.Command(path, "--oni-helper-settings")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if cmd.Start() == nil {
			cmd.Process.Release()
		}
	}
	return exitHelperOff
}

// A conflict in one integration should never leave the master switch stuck.
// Only explicit activation runs these commands. Status reads stay read-only.
func integrate(args ...string) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Stderr = os.Stderr
	if args[0] == "browser" {
		// The settings switch has a short deadline. A system install may
		// need an administrator; leave it to the installer or Connect button.
		cmd.Env = append(os.Environ(), "ONI_HELPER_NO_SYSTEM_SETUP=1")
	}
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Oni Helper could not set up %s. Check Ryoni settings.\n", args[0])
	}
}

// Setup is local to this account. It also works while the service is stopped.
func browserSetup(args []string) error {
	if !(len(args) == 1 && (args[0] == "list" || args[0] == "setup") ||
		len(args) == 2 && (args[0] == "install" || args[0] == "open" || args[0] == "remove") && args[1] != "") {
		return errors.New(usage)
	}
	return setupTool("browser/register.py", append([]string{"hub"}, args...)...)
}

func setupTool(name string, args ...string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	script := filepath.Join(home, ".local/share/oni-helper", name)
	if _, err := os.Stat(script); err != nil {
		return errors.New("reinstall Oni Helper to restore desktop integration")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		return err
	}
	return syscall.Exec(python, append([]string{python, "-I", script}, args...), os.Environ())
}

func openSettings() error {
	path, err := exec.LookPath("ryoku-ryoni")
	if err != nil {
		return errors.New("Install Ryoni to open Oni Helper settings")
	}
	return syscall.Exec(path, []string{path, "--oni-helper-settings"}, os.Environ())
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
	renew(home)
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
		d.oniHelper.background(func() { d.oniHelper.refreshMenu(epoch) })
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
