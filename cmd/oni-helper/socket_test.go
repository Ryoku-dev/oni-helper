package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ryoku/oni/internal/engine"
)

func testSocket(t *testing.T, d *daemon) {
	t.Helper()
	// An AF_UNIX pathname must fit sun_path even under a long test name.
	root, err := os.MkdirTemp("/tmp", "oni-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	t.Setenv("XDG_RUNTIME_DIR", root)
	l, err := listenHelper()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}
func testConnect(t *testing.T) net.Conn {
	t.Helper()
	c, err := connectHelper()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(4 * time.Second))
	return c
}

func TestNativeSelectionReachesUIAndRespectsDisable(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("ONI_HELPER_MODEL", "")
	t.Setenv("ONI_HELPER_API_KEY", "")
	e := engine.New()
	t.Cleanup(e.Close)
	d := &daemon{engine: e, oniHelper: &oniHelper{
		focused: func() oniHelperWindow { return oniHelperWindow{App: "chromium", Output: "winit"} },
		locate: func() (oniHelperAnchor, float64, bool) {
			return oniHelperAnchor{Output: "winit", Kind: "pointer", X: 42, Y: 80}, 1, true
		},
	}}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := d.init(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.oniHelper.configure(false, nil); d.oniHelper.bg.Wait() })
	testSocket(t, d)
	ui, browser := testConnect(t), testConnect(t)
	send := func(c net.Conn, method string, args any) {
		t.Helper()
		if err := json.NewEncoder(c).Encode(map[string]any{"method": method, "args": args, "id": 1}); err != nil {
			t.Fatal(err)
		}
	}
	u, b := json.NewDecoder(ui), json.NewDecoder(browser)
	send(ui, "subscribe.ui", nil)
	send(browser, "subscribe.browser", nil)
	var initial struct{ Frame oniHelperFrame }
	var initialSettings browserUpdate
	if err := u.Decode(&initial); err != nil || initial.Frame.Surface != "none" {
		t.Fatalf("initial frame: %v", err)
	}
	if err := b.Decode(&initialSettings); err != nil || initialSettings.Settings == nil || !initialSettings.Settings.Enabled {
		t.Fatalf("settings: %v", err)
	}
	send(browser, "oni.helper.browser", map[string]any{
		"host": fmt.Sprintf("chromium-%d", os.Getpid()),
		"msg":  map[string]any{"type": "selection", "tab": 1, "text": "A test selection", "url": "https://example.org/p", "mode": "read"},
	})
	var pill struct{ Frame oniHelperFrame }
	if err := u.Decode(&pill); err != nil || pill.Frame.Surface != "pill" || pill.Frame.Selection.Text != "A test selection" {
		t.Fatalf("selection: %v, %s", err, pill.Frame.Surface)
	}
	cli := testConnect(t)
	send(cli, "disable", nil)
	var ack reply
	if err := json.NewDecoder(cli).Decode(&ack); err != nil || !ack.OK {
		t.Fatalf("disable: %v %+v", err, ack)
	}
	for {
		var update browserUpdate
		if err := b.Decode(&update); err != nil {
			t.Fatal(err)
		}
		if update.Settings != nil && !update.Settings.Enabled {
			break
		}
	}
	// A restart must not silently re-enable forwarding.
	next := daemon{engine: e}
	if err := next.init(path); err != nil || next.oniHelper.on {
		t.Fatalf("disabled state was lost: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unexpected settings permissions")
	}
}

func TestRuntimeRefusesSecondServerAndForeignFiles(t *testing.T) {
	testSocket(t, &daemon{})
	other, err := listenHelper()
	if err == nil {
		other.Close()
		t.Fatal("second instance took over the socket")
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	path, _ := socketPath()
	if err = os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenHelper(); err == nil {
		t.Fatal("overwrote a file at the socket path")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "keep" {
		t.Fatal("foreign file changed")
	}
}

func TestTopicSkipsStaleFramesAndNeverReplaysWrites(t *testing.T) {
	for _, events := range []bool{false, true} {
		topic := newTopic(events)
		sub := topic.subscribe()
		topic.publish([]byte("one"))
		topic.publish([]byte("two"))
		if events {
			if string(<-sub.frames) != "one" || string(<-sub.frames) != "two" {
				t.Fatal("browser commands reordered")
			}
			if len(topic.subscribe().frames) > 0 {
				t.Fatal("replayed an old browser command")
			}
		} else if string(<-sub.frames) != "two" || string(<-topic.subscribe().frames) != "two" {
			t.Fatal("stale UI frame")
		}
	}
}
