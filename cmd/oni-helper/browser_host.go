package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The installed Ryoku extension speaks native messaging on stdin/stdout.
// Only allow the original page events through to the helper. Never accept
// a method name, host identity or socket address from the extension.
func browserHost() error {
	name := browserName(os.Args[2:])
	host := browserBridge{
		name: name,
		id:   name + "-" + strconv.Itoa(os.Getpid()),
		dial: connectHelper,
	}
	if cache, err := os.UserCacheDir(); err == nil {
		host.palette = filepath.Join(cache, "ryoku", "colors.json")
	}
	return host.run(os.Stdin, os.Stdout)
}

func browserName(args []string) string {
	exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", os.Getppid()))
	return browserID(exe, args)
}

func browserID(exe string, args []string) string {
	if id := browserExeID(exe); id != "" {
		return id
	}
	if len(args) > 1 && !strings.HasPrefix(args[0], "chrome-extension://") {
		return "firefox"
	}
	return "chromium"
}

func browserExeID(exe string) string {
	return browserAppID(filepath.Base(strings.TrimSuffix(exe, " (deleted)")))
}

func browserAppID(app string) string {
	// Match register.py's browser binaries and their compositor app IDs.
	switch strings.TrimSuffix(strings.ToLower(app), ".desktop") {
	case "vivaldi", "vivaldi-stable", "vivaldi-bin", "com.vivaldi.vivaldi":
		return "vivaldi"
	case "microsoft-edge", "microsoft-edge-stable", "msedge", "com.microsoft.edge":
		return "microsoft-edge"
	case "librewolf", "librewolf-bin", "io.gitlab.librewolf-community":
		return "librewolf"
	case "chromium", "chromium-browser", "org.chromium.chromium":
		return "chromium"
	case "brave", "brave-browser", "brave-browser-stable", "com.brave.browser":
		return "brave"
	case "chrome", "google-chrome", "google-chrome-stable", "com.google.chrome":
		return "google-chrome"
	case "zen", "zen-browser", "zen-bin", "app.zen_browser.zen":
		return "zen"
	case "firefox", "firefox-esr", "firefox-bin", "org.mozilla.firefox":
		return "firefox"
	}
	return ""
}

type browserBridge struct {
	name, id, palette string
	dial              func() (net.Conn, error)
}

type browserSettings struct {
	Type    string   `json:"type"`
	Enabled bool     `json:"enabled"`
	Sites   []string `json:"disabledSites"`
}

type browserUpdate struct {
	Settings *browserSettings `json:"settings"`
	Browser  *struct {
		Host string                     `json:"host"`
		Tab  *int                       `json:"tab"`
		Msg  map[string]json.RawMessage `json:"msg"`
	} `json:"browser"`
}

func (h *browserBridge) run(in io.Reader, out io.Writer) error {
	stop := make(chan struct{})
	defer close(stop)
	frames := make(chan json.RawMessage)
	go readBrowserFrames(in, frames, stop)

	var lastPalette time.Time
	refresh := func() error {
		info, err := os.Stat(h.palette)
		if err != nil || info.ModTime().Equal(lastPalette) {
			return nil
		}
		if msg := browserPalette(h.palette); msg != nil {
			lastPalette = info.ModTime()
			return browserSend(out, msg)
		}
		return nil
	}
	if err := refresh(); err != nil {
		return err
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()

	var conn net.Conn
	var updates <-chan browserUpdate
	var id uint64
	call := func(msg json.RawMessage) error {
		id++
		if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
			return err
		}
		return json.NewEncoder(conn).Encode(map[string]any{
			"method": "oni.helper.browser", "id": id,
			"args": map[string]any{"host": h.id, "browser": h.name, "msg": msg},
		})
	}
	enabled, capable, ready := false, false, false
	var hello json.RawMessage
	defer func() {
		if conn != nil {
			if enabled {
				_ = call(json.RawMessage(`{"type":"bye"}`))
			}
			conn.Close()
		}
	}()
	// Stay available for palette changes if the helper is stopped. Drop
	// page events until the daemon confirms the switch on a fresh link.
	retry := time.NewTimer(0)
	defer retry.Stop()
	disconnected := false
	disconnect := func() error {
		if conn != nil {
			conn.Close()
		}
		conn, updates = nil, nil
		enabled, ready = false, false
		retry.Reset(3 * time.Second)
		if disconnected {
			return nil
		}
		disconnected = true
		return browserSend(out, browserSettings{Type: "settings", Sites: []string{}})
	}
	for {
		select {
		case <-tick.C:
			if err := refresh(); err != nil {
				return err
			}
		case <-retry.C:
			var err error
			conn, err = h.dial()
			if err == nil {
				_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
				_, err = io.WriteString(conn, "{\"method\":\"subscribe.browser\"}\n")
			}
			if err != nil {
				if err := disconnect(); err != nil {
					return err
				}
				continue
			}
			ch := make(chan browserUpdate)
			updates = ch
			go readBrowserUpdates(conn, ch, stop)
		case update, ok := <-updates:
			if !ok {
				if err := disconnect(); err != nil {
					return err
				}
				continue
			}
			if settings := update.Settings; settings != nil {
				disconnected = false
				settings.Type = "settings"
				if settings.Sites == nil {
					settings.Sites = []string{}
				}
				enabled = settings.Enabled
				if err := browserSend(out, settings); err != nil {
					return err
				}
				if !ready && hello != nil {
					if err := call(hello); err != nil {
						conn.Close()
						continue
					}
				}
				ready = true
			}
			if enabled && capable {
				if msg := update.forHost(h.id); msg != nil {
					if err := browserSend(out, msg); err != nil {
						return err
					}
				}
			}
		case frame, ok := <-frames:
			if !ok {
				return nil
			}
			msg := browserEvent(frame, &capable)
			if msg == nil {
				continue
			}
			isHello := bytes.HasPrefix(msg, []byte(`{"type":"hello",`))
			if isHello {
				hello = msg
			}
			if ready && (enabled || isHello) {
				if err := call(msg); err != nil {
					conn.Close()
				}
			}
		}
	}
}

func browserEvent(raw json.RawMessage, capable *bool) json.RawMessage {
	var head struct {
		Type     string   `json:"type"`
		Features []string `json:"features"`
		Origin   string   `json:"origin"`
		Off      *bool    `json:"off"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil
	}
	if head.Type != "hello" && !*capable {
		return nil
	}
	switch head.Type {
	case "hello":
		// The theme-only build shares the same extension ID.
		*capable = slices.Contains(head.Features, "helper")
		if *capable {
			if slices.Contains(head.Features, "field-id") {
				return json.RawMessage(`{"type":"hello","features":["palette","helper","field-id"]}`)
			}
			return json.RawMessage(`{"type":"hello","features":["palette","helper"]}`)
		}
		return json.RawMessage(`{"type":"hello","features":["palette"]}`)
	case "compose":
		return json.RawMessage(`{"type":"compose"}`)
	case "selection", "clear", "page", "done", "image":
		return raw
	case "site":
		// Version 1.1.0 sends a bare hostname. The daemon expects an
		// origin and takes only its hostname, regardless of the scheme.
		if head.Off == nil || head.Origin == "" || len(head.Origin) > 253 || strings.ContainsAny(head.Origin, " /:@?#\\") {
			return nil
		}
		head.Origin = "https://" + head.Origin
		raw, _ = json.Marshal(head)
		return raw
	}
	return nil
}

func (u browserUpdate) forHost(id string) map[string]json.RawMessage {
	b := u.Browser
	if b == nil || b.Tab == nil {
		return nil
	}
	var kind string
	if json.Unmarshal(b.Msg["type"], &kind) != nil {
		return nil
	}
	if b.Host != id && !(b.Host == "*" && kind == "dismiss") {
		return nil
	}
	switch kind {
	case "insert", "replace", "undo", "highlight", "collect", "dismiss":
		b.Msg["tab"] = json.RawMessage(strconv.Itoa(*b.Tab))
		return b.Msg
	}
	return nil
}

func readBrowserUpdates(conn net.Conn, updates chan<- browserUpdate, stop <-chan struct{}) {
	defer close(updates)
	scan := bufio.NewScanner(conn)
	scan.Buffer(nil, 2<<20)
	for scan.Scan() {
		var u browserUpdate
		if json.Unmarshal(scan.Bytes(), &u) != nil || (u.Settings == nil && u.Browser == nil) {
			continue
		}
		select {
		case updates <- u:
		case <-stop:
			return
		}
	}
}

func readBrowserFrames(in io.Reader, frames chan<- json.RawMessage, stop <-chan struct{}) {
	defer close(frames)
	for {
		var n uint32
		if err := binary.Read(in, binary.NativeEndian, &n); err != nil || n == 0 || n > 4<<20 {
			return
		}
		frame := make(json.RawMessage, n)
		if _, err := io.ReadFull(in, frame); err != nil {
			return
		}
		select {
		case frames <- frame:
		case <-stop:
			return
		}
	}
}

func browserSend(out io.Writer, msg any) error {
	frame, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if len(frame) > 1<<20 {
		return errors.New("message exceeds the browser limit")
	}
	if err := binary.Write(out, binary.NativeEndian, uint32(len(frame))); err != nil {
		return err
	}
	_, err = out.Write(frame)
	return err
}
