package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBrowserBridge(t *testing.T) {
	daemon, link := net.Pipe()
	defer daemon.Close()
	extension, client := net.Pipe()
	defer extension.Close()
	deadline := time.Now().Add(4 * time.Second)
	_ = extension.SetDeadline(deadline)
	_ = daemon.SetDeadline(deadline)
	host := browserBridge{name: "chromium", id: "chromium-42", dial: func() (net.Conn, error) { return link, nil }}
	done := make(chan error, 1)
	go func() { done <- host.run(client, client); client.Close() }()
	decode := json.NewDecoder(daemon)
	call := func(method, kind string) map[string]any {
		t.Helper()
		var c struct {
			Method string `json:"method"`
			Args   struct {
				Host string         `json:"host"`
				Msg  map[string]any `json:"msg"`
			} `json:"args"`
		}
		if err := decode.Decode(&c); err != nil {
			t.Fatal(err)
		}
		if c.Method != method || (kind != "" && (c.Args.Host != host.id || c.Args.Msg["type"] != kind)) {
			t.Fatalf("unexpected daemon call %+v", c)
		}
		return c.Args.Msg
	}
	event := func(msg string) {
		t.Helper()
		if _, err := io.WriteString(daemon, msg+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	receive := func() map[string]any {
		t.Helper()
		var n uint32
		if err := binary.Read(extension, binary.NativeEndian, &n); err != nil {
			t.Fatal(err)
		}
		if n > 1<<20 {
			t.Fatalf("unexpected length %d", n)
		}
		raw := make([]byte, n)
		if _, err := io.ReadFull(extension, raw); err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	send := func(raw string) {
		t.Helper()
		if err := browserSend(extension, json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	call("subscribe.browser", "")
	send(`{"type":"hello","features":["palette"]}`)
	event(`{"settings":{"enabled":true,"disabledSites":["example.org"]}}`)
	if m := receive(); m["type"] != "settings" || m["enabled"] != true || m["disabledSites"].([]any)[0] != "example.org" {
		t.Fatalf("%+v", m)
	}
	if m := call("oni.helper.browser", "hello"); m["features"].([]any)[0] != "palette" {
		t.Fatalf("unexpected initial handshake: %+v", m)
	}
	send(`{"type":"hello","features":["palette","helper"],"text":"never forward"}`)
	if m := call("oni.helper.browser", "hello"); len(m) != 2 || m["features"].([]any)[1] != "helper" {
		t.Fatalf("unexpected handshake fields: %+v", m)
	}
	send(`{"type":"compose","text":"never forward","url":"https://example.com"}`)
	if m := call("oni.helper.browser", "compose"); len(m) != 1 {
		t.Fatalf("unexpected toolbar fields: %+v", m)
	}
	send(`{"type":"hello","features":["palette"]}`)
	if m := call("oni.helper.browser", "hello"); len(m["features"].([]any)) != 1 {
		t.Fatalf("unexpected features after pausing: %+v", m)
	}
	send(`{"type":"compose"}`)
	send(`{"type":"hello","features":["palette","helper"]}`)
	call("oni.helper.browser", "hello")
	send(`{"type":"shutdown"}`)
	send(`{"type":"selection","tab":12,"frame":2,"text":"Hello"}`)
	if m := call("oni.helper.browser", "selection"); m["text"] != "Hello" || m["tab"] != float64(12) {
		t.Fatalf("%+v", m)
	}
	send(`{"type":"site","origin":"example.net","off":true}`)
	if m := call("oni.helper.browser", "site"); m["origin"] != "https://example.net" {
		t.Fatalf("%+v", m)
	}
	send(`{"type":"site","origin":"example.net","off":false}`)
	if m := call("oni.helper.browser", "site"); m["origin"] != "https://example.net" || m["off"] != false {
		t.Fatal("Include again did not reach the daemon")
	}
	event(`{"browser":{"host":"chromium-43","tab":1,"msg":{"type":"insert","text":"wrong host"}}}`)
	event(`{"browser":{"host":"*","tab":5,"msg":{"type":"replace","text":"broadcast denied"}}}`)
	event(`{"browser":{"host":"chromium-42","tab":12,"msg":{"type":"replace","text":"hello","tab":44}}}`)
	if m := receive(); m["type"] != "replace" || m["tab"] != float64(12) || m["text"] != "hello" {
		t.Fatalf("%+v", m)
	}
	event(`{"settings":{"enabled":false}}`)
	if m := receive(); m["enabled"] != false {
		t.Fatalf("%+v", m)
	}
	send(`{"type":"selection","tab":12,"text":"ignored"}`)
	extension.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("browser bridge stayed open after EOF")
	}
	var b [1]byte
	if n, err := daemon.Read(b[:]); n != 0 || err != io.EOF {
		t.Fatalf("got a call after disable or hung up incorrectly, %d %v", n, err)
	}
}

func TestBrowserPaletteHelloIsForwarded(t *testing.T) {
	for _, wasCapable := range []bool{true, false} {
		capable := wasCapable
		got := browserEvent(json.RawMessage(`{"type":"hello","features":["palette"]}`), &capable)
		if capable || string(got) != `{"type":"hello","features":["palette"]}` {
			t.Fatalf("palette-only hello was not forwarded: %s (helper %t)", got, capable)
		}
	}
}

func TestBrowserBadFrames(t *testing.T) {
	var b bytes.Buffer
	if err := browserSend(&b, strings.Repeat("x", 1<<20)); err == nil || b.Len() != 0 {
		t.Fatal("accepted oversized response")
	}
	for _, n := range []uint32{0, 4<<20 + 1, 20} {
		b.Reset()
		_ = binary.Write(&b, binary.NativeEndian, n)
		b.WriteString("{}")
		frames := make(chan json.RawMessage, 1)
		readBrowserFrames(&b, frames, nil)
		if _, ok := <-frames; ok {
			t.Fatal("accepted malformed input")
		}
	}
}

func TestBrowserPalette(t *testing.T) {
	path := filepath.Join(t.TempDir(), "colors.json")
	if err := os.WriteFile(path, []byte(`{"surface":"#ffffff","onPrimary":"#123456","color3":"#abcdef","other":"skip"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := browserPalette(path)
	colors := got["colors"].(map[string]string)
	if got["mode"] != "light" || colors["on_primary"] != "#123456" || colors["color3"] != "#abcdef" || colors["other"] != "" {
		t.Fatalf("%+v", got)
	}
}

func TestBrowserPaletteUsesContainerFallbacks(t *testing.T) {
	for _, tc := range []struct{ extra, bright, dim string }{
		{"", "#222222", "#111111"},
		{`,"surfaceBright":"#444444","surfaceDim":"#333333"`, "#444444", "#333333"},
	} {
		path := filepath.Join(t.TempDir(), "colors.json")
		if err := os.WriteFile(path, []byte(`{"surfaceContainerHigh":"#222222","surfaceContainerLow":"#111111"`+tc.extra+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		colors := browserPalette(path)["colors"].(map[string]string)
		if colors["surface_bright"] != tc.bright || colors["surface_dim"] != tc.dim {
			t.Fatalf("unexpected extended surfaces: %v", colors)
		}
	}
}

func TestBrowserIDs(t *testing.T) {
	for exe, want := range map[string]string{
		"/usr/lib/chromium/chromium": "chromium", "/opt/google/chrome/chrome": "google-chrome",
		"/opt/brave.com/brave/brave": "brave", "/opt/microsoft/msedge/msedge": "microsoft-edge",
		"/opt/vivaldi/vivaldi-bin": "vivaldi", "/usr/lib/firefox/firefox": "firefox",
		"/opt/zen-browser/zen": "zen", "/usr/lib/librewolf/librewolf": "librewolf",
	} {
		if got := browserID(exe, []string{"manifest", "extension"}); got != want {
			t.Errorf("%s: %s, want %s", exe, got, want)
		}
	}
}

// Flatpak and compositor app IDs keep their Flathub casing; none may fall through.
func TestBrowserFlatpakAppIDs(t *testing.T) {
	for id, want := range map[string]string{
		"org.mozilla.firefox": "firefox", "app.zen_browser.zen": "zen",
		"com.google.Chrome": "google-chrome", "org.chromium.Chromium": "chromium",
		"com.brave.Browser": "brave", "com.vivaldi.Vivaldi": "vivaldi",
		"com.microsoft.Edge": "microsoft-edge", "io.gitlab.librewolf-community": "librewolf",
	} {
		if got := browserAppID(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	if got := browserAppID("one.ablaze.floorp"); got != "" {
		t.Errorf("floorp is not a registered browser, got %q", got)
	}
}
