package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func oniHelperBrowser(t *testing.T, d *daemon, peer int, args string) (any, error) {
	t.Helper()
	return d.browserCall(peer, json.RawMessage(args))
}

// oniHelperOutbound collects what the daemon sends to browser tabs.
func oniHelperOutbound(t *testing.T, h *oniHelper) func() map[string]any {
	t.Helper()
	sub := h.outbound.subscribe()
	t.Cleanup(func() { h.outbound.unsubscribe(sub) })
	return func() map[string]any {
		t.Helper()
		select {
		case frame := <-sub.frames:
			var event map[string]any
			if err := json.Unmarshal(frame, &event); err != nil {
				t.Fatal(err)
			}
			return event
		case <-time.After(2 * time.Second):
			t.Fatal("no event for the browser")
			return nil
		}
	}
}

func TestOniHelperBrowserCallerChecks(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	msg := `"msg":{"type":"hello"}`
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-78",`+msg+`}`); err == nil {
		t.Fatal("host named another pid")
	}
	if _, err := oniHelperBrowser(t, d, 0, `{"host":"firefox-0",`+msg+`}`); err == nil {
		t.Fatal("unknown caller accepted")
	}
	h.mu.Lock()
	h.peerAllowed = func(int) bool { return false }
	h.mu.Unlock()
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77",`+msg+`}`); err == nil {
		t.Fatal("caller that is not the shell's browser host accepted")
	}
	h.mu.Lock()
	h.peerAllowed = func(int) bool { return true }
	h.mu.Unlock()
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77",`+msg+`}`); err != nil {
		t.Fatal(err)
	}
	if !oniHelperPeerIsShell(os.Getpid()) || oniHelperPeerIsShell(1) {
		t.Fatal("executable identity check")
	}
	if _, err := d.calls["oni.helper.browser"](json.RawMessage(`{"host":"firefox-77",` + msg + `}`)); err == nil {
		t.Fatal("browser call served without a kernel-checked caller")
	}
}

// TestOniHelperPeerReplacementHelper is a child process for the replacement
// test below: it answers whether each pid on stdin passes the caller check.
func TestOniHelperPeerReplacementHelper(t *testing.T) {
	if os.Getenv("ONI_PEER_HELPER") == "" {
		t.Skip("child process for TestOniHelperPeerSurvivesBinaryReplacement")
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		pid, err := strconv.Atoi(scanner.Text())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println(oniHelperPeerIsShell(pid))
	}
}

// An upgrade replaces the binary while the service and a browser's native host
// keep running: the old and new copies at one path must still admit each other.
func TestOniHelperPeerSurvivesBinaryReplacement(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "oni-helper")
	write := func() {
		tmp := path + ".new"
		if err := os.WriteFile(tmp, data, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	start := func() (*exec.Cmd, io.WriteCloser, io.ReadCloser) {
		cmd := exec.Command(path, "-test.run=TestOniHelperPeerReplacementHelper")
		cmd.Env = append(os.Environ(), "ONI_PEER_HELPER=1")
		stdin, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stdin, cmd.Stderr = stdin, io.Discard
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait(); stdin.Close(); writer.Close() })
		return cmd, writer, out
	}
	exe := func(pid int) string {
		link, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if err != nil {
			t.Fatal(err)
		}
		return link
	}
	waitExe := func(pid int, want string) {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if exe(pid) == want {
				return
			}
		}
		t.Fatalf("pid %d exe = %q, want %q", pid, exe(pid), want)
	}
	write()
	old, oldIn, out := start()
	waitExe(old.Process.Pid, path)
	write()
	fresh, freshIn, _ := start()
	waitExe(fresh.Process.Pid, path)
	waitExe(old.Process.Pid, path+" (deleted)")
	// The old copy checks the replacement, then a program at another path.
	fmt.Fprintf(oldIn, "%d\n%d\n", fresh.Process.Pid, os.Getpid())
	answers := bufio.NewScanner(out)
	for _, want := range []string{"true", "false"} {
		if !answers.Scan() {
			t.Fatal("the old copy stopped answering")
		}
		if answers.Text() != want {
			t.Fatalf("caller check answered %q, want %q", answers.Text(), want)
		}
	}
	freshIn.Close()
}

func TestOniHelperBrowserSelectionPlacesPill(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.locate = func() (oniHelperAnchor, float64, bool) {
		return oniHelperAnchor{Output: "DP-1", X: 500, Y: 300, Kind: "pointer"}, 1.25, true
	}
	// dpr 2.5 on a 1.25 output: 2 logical px per CSS px.
	sel := `{"host":"firefox-77","browser":"firefox","msg":{"type":"selection","tab":3,"frame":0,"text":"Bonjour","rect":{"x":100,"y":200,"w":80,"h":20},"point":{"x":180,"y":220},"dpr":2.5,"zoom":2,"mode":"read","editable":false,"url":"https://example.org/page","title":"Page"}}`
	if _, err := oniHelperBrowser(t, d, 77, sel); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	want := oniHelperAnchor{Output: "DP-1", X: 500, Y: 300, Rect: &oniHelperRect{X: 340, Y: 260, W: 160, H: 40}, Kind: "selection"}
	if f.Surface != "pill" || f.Keyboard || f.Selection.Source != "browser" || f.Selection.Host != "example.org" || f.Selection.Text != "Bonjour" ||
		f.Anchor.Rect == nil || *f.Anchor.Rect != *want.Rect || f.Anchor.Kind != "selection" || f.Anchor.Up {
		t.Fatalf("pill frame: %+v rect %+v", f, f.Anchor.Rect)
	}

	// The tab clears its selection: the pill goes.
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"clear","tab":4}}`); err != nil {
		t.Fatal(err)
	}
	if oniHelperTopicFrame(t, h).Surface != "pill" {
		t.Fatal("another tab's clear hid the pill")
	}
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"clear","tab":3}}`); err != nil {
		t.Fatal(err)
	}
	if oniHelperTopicFrame(t, h).Surface != "none" {
		t.Fatal("pill stayed after its selection cleared")
	}

	// A site turned off from the extension's popup is written to settings,
	// and its selections are dropped from then on.
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"site","origin":"https://Example.org","off":true}}`); err != nil {
		t.Fatal(err)
	}
	if got := d.settings.stringsAt("oni.helper.disabledSites"); strings.Join(got, ",") != "example.org" {
		t.Fatalf("disabled sites %v", got)
	}
	seq := oniHelperTopicFrame(t, h).Seq
	if _, err := oniHelperBrowser(t, d, 77, sel); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Seq != seq || f.Surface != "none" {
		t.Fatalf("selection on an off site showed: %+v", f)
	}
}

func TestBrowserSiteCanBeIncludedAgain(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	if err := d.settings.patch("oni.helper.disabledSites", json.RawMessage(`["First.Example","https://First.Example:443/path","*.first.example.","keep.example"]`)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"site","origin":"https://first.example","off":false}}`); err != nil {
			t.Fatalf("Include again was rejected: %v", err)
		}
	}
	h.mu.Lock()
	sites := strings.Join(h.settings.DisabledSites, ",")
	h.mu.Unlock()
	if sites != "keep.example" || h.siteDisabled("first.example") || !h.siteDisabled("keep.example") {
		t.Fatal("including a site did not preserve the other exclusions")
	}
}

func TestOniHelperBrowserRequiresFocusedOwner(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.hostOwns = func(peer, window int) bool { return peer == 77 && window == 500 }
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"selection","tab":3,"text":"sample","url":"https://example.org/"}}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" {
		t.Fatal("selection accepted without a focused browser owner")
	}
}

func TestPassivePillFocusHandoff(t *testing.T) {
	for _, cause := range []struct{ name, msg string }{
		{"more", `{"type":"clear","tab":3}`},
		{"off for this site", ""},
		{"translate menu", `{"type":"clear","tab":3}`},
		{"ask", `{"type":"clear","tab":3}`},
	} {
		t.Run(cause.name, func(t *testing.T) {
			d, h := newOniHelperTest(t, true)
			send := func(msg string) {
				t.Helper()
				if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":`+msg+`}`); err != nil {
					t.Fatal(err)
				}
			}
			send(`{"type":"selection","tab":3,"text":"sample","url":"https://example.org/"}`)
			if d.calls["oni.helper.focus"] == nil {
				t.Fatal("passive pill cannot tell Oni it is taking focus")
			}
			if ok, err := oniHelperCall(t, d, "focus", `{"seq":1,"held":true}`); err != nil || ok != true {
				t.Fatalf("focus handoff: %v, %v", ok, err)
			}
			send(`{"type":"clear","tab":3,"reason":"focus"}`)
			if f := oniHelperTopicFrame(t, h); f.Surface != "pill" || f.Selection.Text != "sample" || h.browser != nil {
				t.Fatal("browser blur closed the passive pill or left the shortcut cache")
			}
			if cause.msg == "" {
				if _, err := oniHelperCall(t, d, "disable", `{"scope":"site"}`); err != nil {
					t.Fatal(err)
				}
				if !h.siteDisabled("example.org") {
					t.Fatal("site was not excluded")
				}
			} else {
				send(cause.msg)
			}
			if f := oniHelperTopicFrame(t, h); f.Surface != "none" {
				t.Fatal("real clear did not close the pill")
			}
		})
	}
}

func TestKeyboardPillKeepsSelectionWhileTakingFocus(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"selection","tab":3,"text":"sample","url":"https://example.org/"}}`); err != nil {
		t.Fatal(err)
	}
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	h.browserClear("firefox-77", 3, true)
	if f := oniHelperTopicFrame(t, h); !f.Keyboard || f.Surface != "pill" || f.Selection.Text != "sample" {
		t.Fatal("browser blur closed the keyboard-opened pill")
	}
	if h.browser != nil {
		t.Fatal("browser blur left the shortcut selection cached")
	}
}

func TestOniHelperBrowserProbeAnchor(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.scaleOf = func(output string) float64 {
		if output == "HDMI-A-1" {
			return 2
		}
		return 1
	}
	// The compositor cannot say where the pointer is: QML probes.
	sel := `{"host":"chromium-90","msg":{"type":"selection","tab":1,"field":"test-field","text":"word","rect":{"x":10,"y":10,"w":40,"h":16},"point":{"x":50,"y":26},"dpr":2,"zoom":1,"mode":"write","editable":true,"url":"https://mail.example.com/x"}}`
	if _, err := oniHelperBrowser(t, d, 90, sel); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	if f.Anchor.Kind != "probe" || f.Anchor.Rect != nil || f.Selection.Mode != "write" || !f.Selection.Replace {
		t.Fatalf("probe frame: %+v", f)
	}
	if _, err := oniHelperCall(t, d, "pointer", `{"output":"HDMI-A-1","x":800,"y":600}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperTopicFrame(t, h)
	if f.Anchor.Kind != "selection" || f.Anchor.Output != "HDMI-A-1" || f.Anchor.Rect == nil ||
		*f.Anchor.Rect != (oniHelperRect{X: 760, Y: 584, W: 40, H: 16}) {
		t.Fatalf("placed: %+v %+v", f.Anchor, f.Anchor.Rect)
	}
}

func TestOniHelperBrowserReplaceAndUndo(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.focused = func() oniHelperWindow { return oniHelperWindow{App: "firefox", Pid: 500, Output: "DP-1"} }
	next := oniHelperOutbound(t, h)
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"selection","tab":5,"field":"test-field-a","point":null,"text":"teh cat","mode":"write","editable":true,"url":"https://example.org/"}}`); err != nil {
		t.Fatal(err)
	}
	// Super+Shift+O on the browser reaches the tab's selection.
	if _, err := oniHelperCall(t, d, "open", `{}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Selection.Source != "browser" || f.Surface != "pill" || !f.Keyboard {
		t.Fatalf("open on the browser: %+v", f.Selection)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"grammar"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "answer", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "done" })
	if _, err := oniHelperBrowser(t, d, 88, `{"host":"chromium-88","msg":{"type":"selection","tab":9,"field":"test-field-b","text":"notes","mode":"write","editable":true,"url":"https://example.net/"}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"clear","tab":5}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "replace", `{}`); err != nil {
		t.Fatal(err)
	}
	event := next()
	msg := event["msg"].(map[string]any)
	if event["host"] != "firefox-77" || event["tab"].(float64) != 5 || msg["type"] != "replace" || msg["text"] != "Hello there" || msg["expect"] != "teh cat" {
		t.Fatalf("replace event: %v", event)
	}
	if msg["field"] != "test-field-a" {
		t.Fatal("replace did not carry the thread's field identity")
	}
	req := msg["req"].(float64)
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"done","tab":5,"req":`+jsonNumber(req)+`,"op":"replace","ok":true,"background":true}}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); !f.Undo || f.Notice != "Replaced in example.org" {
		t.Fatalf("after done: undo %t notice %q", f.Undo, f.Notice)
	}
	if _, err := oniHelperCall(t, d, "undo", `{}`); err != nil {
		t.Fatal(err)
	}
	event = next()
	msg = event["msg"].(map[string]any)
	if msg["type"] != "undo" || msg["text"] != "teh cat" || msg["expect"] != "Hello there" || event["tab"].(float64) != 5 {
		t.Fatalf("undo event: %v", event)
	}
	// A refused write-back says why.
	if _, err := oniHelperCall(t, d, "insert", `{"text":"more"}`); err != nil {
		t.Fatal(err)
	}
	msg = next()["msg"].(map[string]any)
	if msg["type"] != "insert" || msg["text"] != "more" || msg["field"] != "test-field-a" {
		t.Fatalf("insert event: %v", msg)
	}
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"done","tab":5,"req":`+jsonNumber(msg["req"].(float64))+`,"op":"insert","ok":false,"reason":"changed"}}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); !strings.Contains(f.Notice, "changed") {
		t.Fatalf("refusal notice %q", f.Notice)
	}
	// Dismiss tells the tab.
	if _, err := oniHelperCall(t, d, "dismiss", `{}`); err != nil {
		t.Fatal(err)
	}
	if msg := next()["msg"].(map[string]any); msg["type"] != "dismiss" {
		t.Fatalf("dismiss event: %v", msg)
	}
}

func jsonNumber(v float64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLegacyBrowserKeepsCopyWithoutWriting(t *testing.T) {
	d, h := newOniHelperTest(t, true)
	const help = "Update the Ryoku browser extension to write here."
	for _, raw := range []string{
		`{"host":"firefox-77","browser":"firefox","msg":{"type":"hello","ext":"1.3.0","features":["palette","helper"]}}`,
		`{"host":"firefox-77","browser":"firefox","msg":{"type":"selection","tab":5,"text":"draft","mode":"write","editable":true,"url":"https://example.org/"}}`,
	} {
		if _, err := oniHelperBrowser(t, d, 77, raw); err != nil {
			t.Fatal(err)
		}
	}
	state, err := d.dispatch(1, request{Method: "browser.status"})
	if err != nil {
		t.Fatal(err)
	}
	writes, _ := state.(map[string]any)["write"].(map[string]string)
	if writes["firefox"] != "update needed" {
		t.Errorf("browser status did not report update needed: %v", writes)
	}
	// A plain sentence the settings page can show beside the state.
	if notes, _ := state.(map[string]any)["notes"].(map[string]string); notes["firefox"] != "The Ryoku add-on needs an update. Install the newest one, then restart the browser." {
		t.Errorf("browser status gave no plain update note: %v", notes)
	}
	for _, op := range []string{"replace", "insert"} {
		if _, err := oniHelperCall(t, d, op, `{"text":"reply"}`); err == nil || err.Error() != help {
			t.Errorf("legacy %s did not explain the extension update: %v", op, err)
		}
	}
	if f := oniHelperTopicFrame(t, h); f.Selection.Replace || !f.Selection.Update {
		t.Fatal("legacy selection did not offer the update hint instead of a write")
	}
	h.copyText = func(text string) error {
		if text != "reply" {
			t.Errorf("unexpected copy: %q", text)
		}
		return nil
	}
	if _, err := oniHelperCall(t, d, "copy", `{"text":"reply"}`); err != nil {
		t.Fatal(err)
	}
	var capable bool
	msg := browserEvent(json.RawMessage(`{"type":"hello","features":["palette","helper","field-id"]}`), &capable)
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","browser":"firefox","msg":`+string(msg)+`}`); err != nil {
		t.Fatal(err)
	}
	state, err = d.dispatch(1, request{Method: "browser.status"})
	if err != nil || state.(map[string]any)["write"].(map[string]string)["firefox"] != "ready" {
		t.Fatalf("updated extension still needs an update: %v, %v", state, err)
	}
}

func TestOniHelperBrowserReadOnlyCannotReplace(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"selection","tab":5,"text":"page text","mode":"read","editable":true,"url":"https://example.org/"}}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Selection.Replace {
		t.Fatal("read selection offered Replace")
	}
	if _, err := oniHelperCall(t, d, "replace", `{"text":"x"}`); !errors.Is(err, errOniReplaceUnavailable) {
		t.Fatalf("replace into page text: %v", err)
	}
}

func TestBrowserToolbarDoesNotReadClipboardOrReplaceDraft(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.readText = func(bool) (string, error) { t.Fatal("unexpected clipboard read"); return "", nil }
	msg := `{"host":"firefox-77","msg":{"type":"compose","text":"untrusted"}}`
	if _, err := oniHelperBrowser(t, d, 77, msg); err != nil {
		t.Fatal(err)
	}
	frame := oniHelperTopicFrame(t, h)
	if frame.Surface != "composer" || frame.Selection.Text != "" || frame.Copied != "" {
		t.Fatal("did not open an empty composer")
	}
	if _, err := oniHelperBrowser(t, d, 77, msg); err != nil {
		t.Fatal(err)
	}
	if oniHelperTopicFrame(t, h).Seq != frame.Seq {
		t.Fatal("reset the open composer")
	}
}

func TestBrowserStatusSaysWhenTheFocusedWindowCannotBeRead(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.hostOwns = func(peer, window int) bool { return window == 500 }
	h.focused = func() oniHelperWindow { return oniHelperWindow{} }
	hello := func(peer int, name string) {
		t.Helper()
		msg := fmt.Sprintf(`{"host":"%s-%d","browser":"%s","msg":{"type":"hello","features":["palette","helper"]}}`, name, peer, name)
		if _, err := oniHelperBrowser(t, d, peer, msg); err != nil {
			t.Fatal(err)
		}
	}
	hello(77, "firefox")
	hello(78, "chrome")
	send := `{"host":"firefox-77","msg":{"type":"selection","tab":3,"text":"sample","url":"https://example.org/"}}`
	if _, err := oniHelperBrowser(t, d, 77, send); err != nil {
		t.Fatal(err)
	}
	focus := func(name string) string {
		t.Helper()
		state, err := d.dispatch(1, request{Method: "browser.status"})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := state.(map[string]any)["focus"].(map[string]string)
		return m[name]
	}
	const want = "Oni could not read which window is focused, so it dropped a selection from the browser. Check that the desktop is running, then select again."
	if got := focus("firefox"); got != want {
		t.Fatalf("status gave no reason for the dropped selection: %q", got)
	}
	if got := focus("chrome"); got != "" {
		t.Fatalf("another browser got the reason: %q", got)
	}
	// Focus reads again, but the selection is then dropped by hostOwns.
	h.focused = func() oniHelperWindow { return oniHelperWindow{App: "firefox", Pid: 600, Output: "DP-1"} }
	if _, err := oniHelperBrowser(t, d, 77, send); err != nil {
		t.Fatal(err)
	}
	if got := focus("firefox"); got != "" {
		t.Fatalf("the reason outlived a readable focus: %q", got)
	}
}

// The page hands its still-highlighted text back after a focus handoff: the
// shortcut can quote it again, and no pill rises.
func TestBrowserSelectionKeptForTheShortcutAfterFocusReturns(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.focused = func() oniHelperWindow { return oniHelperWindow{App: "firefox", Pid: 77} }
	send := func(msg string) {
		t.Helper()
		if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":`+msg+`}`); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"type":"selection","tab":3,"text":"sample","url":"https://example.org/"}`)
	send(`{"type":"clear","tab":3,"reason":"focus"}`)
	if h.browser != nil {
		t.Fatal("a focus clear left the shortcut cache")
	}
	seq := oniHelperTopicFrame(t, h).Seq
	send(`{"type":"selection","cache":true,"tab":3,"text":"sample","url":"https://example.org/"}`)
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" || f.Seq != seq {
		t.Fatalf("a cache-only report raised a surface: %+v", f)
	}
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Selection.Text != "sample" || f.Selection.Source != "browser" {
		t.Fatalf("open lost the quote: %+v", f.Selection)
	}
}
