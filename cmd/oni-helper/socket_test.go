package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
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
		focused:  func() oniHelperWindow { return oniHelperWindow{App: "chromium", Pid: 500, Output: "winit"} },
		hostOwns: func(peer, window int) bool { return peer == os.Getpid() && window == 500 },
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

// The native process may exit before a clear or bye frame reaches the daemon.
func TestNativeHostDisconnectClearsOnlyItsSelection(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	testSocket(t, d)
	for _, pid := range []int{os.Getpid() + 1, os.Getpid()} {
		host := testConnect(t)
		if err := json.NewEncoder(host).Encode(request{Method: "subscribe.browser"}); err != nil {
			t.Fatal(err)
		}
		var init browserUpdate
		if err := json.NewDecoder(host).Decode(&init); err != nil || init.Settings == nil {
			t.Fatal("missing browser settings", err)
		}
		msg := fmt.Sprintf(`{"host":"chromium-%d","msg":{"type":"selection","tab":1,"mode":"read","text":"sample","url":"https://example.org/"}}`, pid)
		if _, err := h.browserCall(pid, json.RawMessage(msg)); err != nil {
			t.Fatal(err)
		}
		if f := oniHelperTopicFrame(t, h); f.Surface != "pill" {
			t.Fatalf("initial surface %q", f.Surface)
		}
		host.Close()
		busWaitFor(t, "browser disconnected", func() bool {
			d.browserPrefs.mu.Lock()
			defer d.browserPrefs.mu.Unlock()
			return len(d.browserPrefs.subs) == 0
		})
		if pid == os.Getpid() {
			if f := oniHelperTopicFrame(t, h); f.Surface != "none" || f.Selection.Text != "" {
				t.Fatalf("stale selection after native host exit: %s", f.Surface)
			}
		} else if f := oniHelperTopicFrame(t, h); f.Surface != "pill" {
			t.Fatal("a different host's selection was lost")
		}
	}
}

func TestRyoniPreferencesAreAtomicAndIndependentOfChat(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("ONI_HELPER_MODEL", "")
	e := engine.New()
	t.Cleanup(e.Close)
	path := filepath.Join(t.TempDir(), "settings.json")
	d := &daemon{engine: e}
	if err := d.init(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.oniHelper.bg.Wait)
	change := func(raw string) preferences {
		t.Helper()
		v, err := d.dispatch(42, request{Method: "configure", Args: json.RawMessage(raw)})
		if err != nil {
			t.Fatal(err)
		}
		return v.(preferences)
	}
	if p := change(`{"browser":false}`); !p.Enabled || p.Browser || p != (preferences{Enabled: true, Harness: "ryoni", Provider: "ember", Model: "ember", Configured: true}) {
		t.Fatalf("unexpected defaults %+v", p)
	}
	if p := change(`{"harness":"ryoni","provider":"anthropic","model":"claude-sonnet-4-6"}`); p.Harness != "ryoni" || p.Model != "claude-sonnet-4-6" {
		t.Fatal(p)
	}
	if p := change(`{"harness":"pi","provider":"example","model":"example/fast"}`); !p.Configured || p.Model != "example/fast" || p.Browser {
		t.Fatal(p)
	}
	for _, raw := range []string{`{"enabled":false,"model":"invalid"}`, `{"harness":"other","provider":"x","model":"x"}`, `{"provider":"x","harness":"pi","model":"--help"}`, `{"enabled":null}`, `{"on":false}`} {
		if _, err := d.dispatch(42, request{Method: "configure", Args: json.RawMessage(raw)}); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	next := &daemon{engine: e}
	if err := next.init(path); err != nil {
		t.Fatal(err)
	}
	p, err := next.dispatch(42, request{Method: "preferences"})
	if err != nil || p != (preferences{Enabled: true, Browser: false, Harness: "pi", Provider: "example", Model: "example/fast", Configured: true}) {
		t.Fatal(p, err)
	}
	// The menu refresh after configure runs in the background.
	d.oniHelper.bg.Wait()
	if f := oniHelperTopicFrame(t, d.oniHelper); !f.Status.Ready || f.Status.Model != "example/fast" {
		t.Fatal(f.Status)
	}
	if change(`{"enabled":false}`).Enabled || !change(`{"enabled":true}`).Configured {
		t.Fatal("lost harness on disable")
	}
}

func TestBrowserPreferenceClearsSelectionAndIgnoresLateMessages(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	send := func() {
		if _, err := d.browserCall(77, json.RawMessage(`{"host":"firefox-77","msg":{"type":"selection","text":"fixture","url":"https://example.org"}}`)); err != nil {
			t.Fatal(err)
		}
	}
	send()
	if oniHelperTopicFrame(t, h).Surface != "pill" {
		t.Fatal("missing initial pill")
	}
	if _, err := d.dispatch(77, request{Method: "configure", Args: json.RawMessage(`{"browser":false}`)}); err != nil {
		t.Fatal(err)
	}
	send()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.browser != nil || h.pending != nil || h.frame.Surface != "none" || !h.on {
		t.Fatal("late browser event reached the helper")
	}
}

func TestBrowserStatusAndSwitches(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	check := func(connected, enabled, browser bool) {
		t.Helper()
		state, err := d.dispatch(1, request{Method: "browser.status"})
		if err != nil {
			t.Fatal(err)
		}
		result := state.(map[string]any)
		prefs := result["preferences"].(preferences)
		if result["connected"].(map[string]bool)["firefox"] != connected || prefs.Enabled != enabled || prefs.Browser != browser {
			t.Fatalf("unexpected Hub state: %+v", result)
		}
	}
	check(false, true, true)
	for _, peer := range []int{77, 78} {
		_, err := oniHelperBrowser(t, d, peer, fmt.Sprintf(`{"host":"firefox-%d","browser":"firefox","msg":{"type":"hello"}}`, peer))
		if err != nil {
			t.Fatal(err)
		}
	}
	h.browserDisconnected(77)
	check(true, true, true)
	browserState := func(want string) {
		t.Helper()
		state, err := d.dispatch(1, request{Method: "browser.status"})
		if err != nil {
			t.Fatal(err)
		}
		states, _ := state.(map[string]any)["states"].(map[string]string)
		if states["firefox"] != want {
			t.Fatalf("Firefox state = %q, want %q", states["firefox"], want)
		}
	}
	browserState("awaiting-selection")
	if _, err := oniHelperBrowser(t, d, 78, `{"host":"firefox-78","browser":"firefox","msg":{"type":"selection","tab":2,"text":"ordinary text","url":"https://example.test"}}`); err != nil {
		t.Fatal(err)
	}
	browserState("ready")
	h.browserDisconnected(78)
	check(false, true, true)
	if _, err := oniHelperBrowser(t, d, 78, `{"host":"firefox-78","browser":"firefox","msg":{"type":"hello","features":["palette"]}}`); err != nil {
		t.Fatal(err)
	}
	check(false, true, true)
	browserState("palette-only")
	state, err := d.dispatch(1, request{Method: "browser.status"})
	if err != nil {
		t.Fatal(err)
	}
	if got := state.(map[string]any)["features"].(map[string][]string)["firefox"]; len(got) != 1 || got[0] != "palette" {
		t.Fatalf("palette-only connection lost from status: %v", got)
	}
	for _, method := range []string{"browser.disable", "disable", "enable", "browser.enable"} {
		if _, err := d.dispatch(1, request{Method: method}); err != nil {
			t.Fatal(err)
		}
		check(false, method != "disable", method == "browser.enable")
		if method != "browser.enable" {
			browserState("helper-off")
		}
	}
	browserState("palette-only")
}

func TestExclusionsCanBeReadAndRemoved(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	if err := h.patchSetting("disabledSites", []string{"example.org", "elsewhere.org"}); err != nil {
		t.Fatal(err)
	}
	if err := h.patchSetting("disabledApps", []string{"editor"}); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []string{`{"kind":"sites","value":"example.org"}`, `{"kind":"apps","value":"editor"}`} {
		if _, err := d.dispatch(1, request{Method: "include", Args: json.RawMessage(edit)}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := d.dispatch(1, request{Method: "exclusions"})
	data, _ := json.Marshal(result)
	if err != nil || string(data) != `{"sites":["elsewhere.org"],"apps":[]}` {
		t.Fatalf("exclusions after removal: %s (%v)", data, err)
	}
	if h.siteDisabled("example.org") || h.appDisabled("editor") || !h.siteDisabled("elsewhere.org") {
		t.Fatal("removing exclusions did not update the helper")
	}
}

// busyEngine stands in for a cold ryoni engine: every Call waits until the
// test releases it, like a first start that takes seconds.
type busyEngine struct {
	scriptEngine
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (e *busyEngine) Call(ctx context.Context, in []byte, args ...string) ([]byte, error) {
	e.once.Do(func() { close(e.entered) })
	select {
	case <-e.release:
		return nil, context.Canceled
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// The enable switch must answer at once. The menu refresh it starts can
// take seconds on a cold engine and belongs in the background.
func TestEnableAnswersWhileMenuRefreshIsBusy(t *testing.T) {
	newOniHelperFake(t)
	d, _ := newOniHelperTest(t, false)
	busy := &busyEngine{entered: make(chan struct{}), release: make(chan struct{})}
	d.engine = busy
	testSocket(t, d)
	t.Cleanup(func() { close(busy.release) })
	c := testConnect(t)
	start := time.Now()
	if err := json.NewEncoder(c).Encode(request{ID: 1, Method: "enable"}); err != nil {
		t.Fatal(err)
	}
	var ack reply
	if err := json.NewDecoder(c).Decode(&ack); err != nil || !ack.OK {
		t.Fatalf("enable: %v %+v", err, ack)
	}
	if waited := time.Since(start); waited > 500*time.Millisecond {
		t.Fatalf("enable waited %v for the menu refresh", waited)
	}
	select {
	case <-busy.entered:
	case <-time.After(4 * time.Second):
		t.Fatal("menu refresh never started in the background")
	}
}

// The Hub names a cloud voice in its Sends line, so the preferences it reads
// carry the voice the helper reads aloud with, not the voice-typing engine.
func TestPreferencesCarryTheChosenReadAloudVoice(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("ONI_HELPER_MODEL", "")
	e := engine.New()
	t.Cleanup(e.Close)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"on":true,"helper":{"on":true,"tts":{"voice":"elevenlabs:abc"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &daemon{engine: e}
	if err := d.init(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.oniHelper.bg.Wait)
	p, err := d.dispatch(42, request{Method: "preferences"})
	if err != nil || p.(preferences).Voice != "elevenlabs:abc" {
		t.Fatalf("voice = %+v, err %v", p, err)
	}
}
