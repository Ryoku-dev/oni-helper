package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type request struct {
	ID     uint64          `json:"id"`
	Method string          `json:"method"`
	Args   json.RawMessage `json:"args"`
}
type reply struct {
	ID    uint64 `json:"id,omitempty"`
	OK    bool   `json:"ok"`
	Value any    `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

func socketPath() (string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return "", errors.New("XDG_RUNTIME_DIR is required")
	}
	return filepath.Join(dir, "oni-helper", "app.sock"), nil
}
func connectHelper() (net.Conn, error) {
	path, err := socketPath()
	if err != nil {
		return nil, err
	}
	return net.DialTimeout("unix", path, time.Second)
}
func listenHelper() (*net.UnixListener, error) {
	path, err := socketPath()
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Oni Helper requires a private runtime directory")
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("unexpected file at helper socket path")
		}
		conn, err := connectHelper()
		if err == nil {
			conn.Close()
			return nil, errors.New("Oni Helper is already running")
		}
		if !errors.Is(err, unix.ECONNREFUSED) {
			return nil, err
		}
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	}
	return net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
}

func helperPeer(conn *net.UnixConn) int {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0
	}
	var cred *unix.Ucred
	if raw.Control(func(fd uintptr) { cred, _ = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }) != nil ||
		cred == nil || cred.Uid != uint32(os.Getuid()) || !oniHelperPeerIsShell(int(cred.Pid)) {
		return 0
	}
	return int(cred.Pid)
}

func (d *daemon) dispatch(peer int, r request) (any, error) {
	switch r.Method {
	case "browser.status":
		prefs, err := d.settings.preferences(nil)
		if err != nil {
			return nil, err
		}
		connected := map[string]bool{}
		h := d.oniHelper
		h.mu.Lock()
		features := map[string][]string{}
		write := map[string]string{}
		notes := map[string]string{}
		states := map[string]string{}
		focus := map[string]string{}
		for _, host := range h.connected {
			active := prefs.Enabled && prefs.Browser
			if host.focus != "" {
				focus[host.name] = host.focus
			}
			connected[host.name] = connected[host.name] || host.helper && active
			switch {
			case !active:
				states[host.name] = "helper-off"
			case host.helper && host.selected:
				states[host.name] = "ready"
			case host.helper && states[host.name] != "ready":
				states[host.name] = "awaiting-selection"
			case states[host.name] == "":
				states[host.name] = "palette-only"
			}
			if host.helper {
				features[host.name] = []string{"palette", "helper"}
				if !host.fieldID {
					write[host.name] = "update needed"
					notes[host.name] = "The Ryoku add-on needs an update. Install the newest one, then restart the browser."
				} else if write[host.name] == "" {
					write[host.name] = "ready"
				}
			} else if _, ok := features[host.name]; !ok {
				features[host.name] = []string{"palette"}
			}
		}
		h.mu.Unlock()
		return map[string]any{"focus": focus, "preferences": prefs, "connected": connected, "states": states, "features": features, "write": write, "notes": notes}, nil
	case "exclusions":
		return d.settings.exclusions(nil)
	case "include":
		if len(r.Args) == 0 {
			return nil, errors.New("Choose an existing site or app exclusion")
		}
		return d.settings.exclusions(r.Args)
	case "preferences":
		return d.settings.preferences(nil)
	case "configure", "enable", "disable", "browser.enable", "browser.disable":
		switch r.Method {
		case "enable", "disable":
			r.Args, _ = json.Marshal(map[string]bool{"enabled": r.Method == "enable"})
		case "browser.enable", "browser.disable":
			r.Args, _ = json.Marshal(map[string]bool{"browser": r.Method == "browser.enable"})
		}
		if len(r.Args) == 0 {
			return nil, errors.New("Expected an Oni Helper settings object")
		}
		prefs, err := d.settings.preferences(r.Args)
		if err == nil && prefs.Enabled {
			if epoch, err := d.oniHelper.access(); err == nil {
				// The switch answers now. A cold engine can take seconds
				// to load the menu, so refresh it in the background.
				d.oniHelper.background(func() { d.oniHelper.refreshMenu(epoch) })
			}
		}
		return prefs, err
	case "status":
		h := d.oniHelper
		h.mu.Lock()
		on, surface, seq := h.on, h.frame.Surface, h.frame.Seq
		h.mu.Unlock()
		status := oniHelperStatus{Why: "Oni Helper is off."}
		if on {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			data, err := h.query(ctx, nil, "Could not check the Oni Helper model.", "helper", "status")
			if err != nil || json.Unmarshal(data, &status) != nil {
				status = oniHelperStatus{Why: "Could not check the Oni Helper model."}
			}
		}
		return map[string]any{"enabled": on, "surface": surface, "seq": seq, "modelReady": status.Ready,
			"ready": status.Ready, "why": status.Why, "fixAction": status.FixAction}, nil
	}
	lane, fn := d.lanes[r.Method], d.calls[r.Method]
	if lane == nil || fn == nil {
		return nil, errors.New("unknown helper request")
	}
	lane.Lock()
	defer lane.Unlock()
	if r.Method == "oni.helper.browser" {
		return d.browserCall(peer, r.Args)
	}
	return fn(r.Args)
}

func (d *daemon) servePeer(ctx context.Context, c *net.UnixConn) {
	defer c.Close()
	peer := helperPeer(c)
	if peer == 0 {
		return
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	enc := json.NewEncoder(c)
	var output sync.Mutex
	send := func(value any) bool {
		output.Lock()
		defer output.Unlock()
		c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if enc.Encode(value) != nil {
			c.Close()
			return false
		}
		return true
	}
	done := make(chan struct{})
	defer close(done)
	follow := func(t *stateTopic, key string) {
		sub := t.subscribe()
		go func() {
			defer t.unsubscribe(sub)
			for {
				select {
				case <-done:
					return
				case data, ok := <-sub.frames:
					if !ok {
						c.Close()
						return
					}
					if !send(map[string]json.RawMessage{key: data}) {
						return
					}
				}
			}
		}()
	}
	in := bufio.NewScanner(c)
	in.Buffer(nil, oniBrowserFrameLimit+1024)
	first := true
	for in.Scan() {
		var r request
		if json.Unmarshal(in.Bytes(), &r) != nil || (len(in.Bytes()) > 2<<20 && r.Method != "oni.helper.browser") {
			return
		}
		if first {
			first = false
			switch r.Method {
			case "subscribe.ui":
				follow(d.oniHelper.topic, "frame")
				continue
			case "subscribe.browser":
				defer d.oniHelper.browserDisconnected(peer)
				follow(d.browserPrefs, "settings")
				follow(d.oniHelper.outbound, "browser")
				continue
			}
		}
		value, err := d.dispatch(peer, r)
		response := reply{ID: r.ID, OK: err == nil, Value: value}
		if err != nil {
			response.Error = err.Error()
		}
		if !send(response) {
			return
		}
	}
}

func (d *daemon) serve(ctx context.Context, l *net.UnixListener) error {
	var clients sync.WaitGroup
	defer clients.Wait()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		clients.Go(func() { d.servePeer(ctx, conn) })
	}
}

func uiBridge(conn net.Conn) error {
	if err := json.NewEncoder(conn).Encode(request{Method: "subscribe.ui"}); err != nil {
		return err
	}
	go func() { io.Copy(conn, os.Stdin); conn.Close() }()
	_, err := io.Copy(os.Stdout, conn)
	// Closing the UI input above also wakes this reader on a normal exit.
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}
