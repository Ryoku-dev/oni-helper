package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The browser half of the helper. Each running browser has one native host
// (`oni-helper browser-host`), which calls oni.helper.browser with what the
// extension saw and forwards to its tab the events on oni_helper_browser
// that name it. Page content is untrusted data: it is shown and sent to a
// model as quoted text, never acted on.

// Room for a base64-encoded 2 MiB PNG and its envelope. Other messages
// retain the smaller text limit.
const oniBrowserFrameLimit = 3 << 20
const oniHelperBrowserFresh = 10 * time.Minute

const browserWriteUpdate = "Update the Ryoku browser extension to write here."

type browserConnection struct {
	name     string
	helper   bool
	fieldID  bool
	selected bool
	// why this host's last selection was dropped for an unreadable focus
	focus string
}

type oniHelperBrowserMessage struct {
	Features   []string        `json:"features"`
	Data       string          `json:"data"`
	Type       string          `json:"type"`
	Tab        int64           `json:"tab"`
	Frame      int64           `json:"frame"`
	Field      string          `json:"field"`
	Text       string          `json:"text"`
	Rect       *oniHelperRectF `json:"rect"`
	Point      *oniHelperPoint `json:"point"`
	DPR        float64         `json:"dpr"`
	Zoom       float64         `json:"zoom"`
	Mode       string          `json:"mode"`
	Editable   bool            `json:"editable"`
	URL        string          `json:"url"`
	Title      string          `json:"title"`
	Req        uint64          `json:"req"`
	Op         string          `json:"op"`
	OK         bool            `json:"ok"`
	Reason     string          `json:"reason"`
	Origin     string          `json:"origin"`
	Off        *bool           `json:"off"`
	Background bool            `json:"background"`
	// Cache is a selection the tab still holds after a focus handoff: kept for
	// the shortcut, never shown as a pill.
	Cache bool `json:"cache"`
}

type oniHelperRectF struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// browserCall is oni.helper.browser from a native host.
func (h *oniHelper) browserCall(peer int, raw json.RawMessage) (any, error) {
	h.mu.Lock()
	on, epoch := h.on && h.settings.browserOn(), h.epoch
	allowed := h.peerAllowed
	h.mu.Unlock()
	var call struct {
		Host    string                  `json:"host"`
		Browser string                  `json:"browser"`
		Msg     oniHelperBrowserMessage `json:"msg"`
	}
	if len(raw) > oniBrowserFrameLimit || json.Unmarshal(raw, &call) != nil || (len(raw) > 128<<10 && call.Msg.Type != "image") {
		return nil, errors.New("Could not read the browser message")
	}
	if !oniHelperHostID(call.Host, peer) || !allowed(peer) {
		return nil, errors.New("This request is accepted only from Ryoku's browser host")
	}
	m := call.Msg
	switch m.Type {
	case "hello":
		h.mu.Lock()
		if h.connected == nil {
			h.connected = make(map[int]browserConnection)
		}
		// Older native hosts sent a bare hello only for selection-capable tabs.
		helper := m.Features == nil || slices.Contains(m.Features, "helper")
		previous := h.connected[peer]
		h.connected[peer] = browserConnection{name: call.Browser, helper: helper, fieldID: slices.Contains(m.Features, "field-id"),
			selected: helper && previous.name == call.Browser && previous.selected}
		if !helper {
			h.clearPeerSelectionLocked(peer)
		}
		h.mu.Unlock()
		return map[string]bool{"ok": true}, nil
	case "bye":
		h.browserDisconnected(peer)
		return map[string]bool{"ok": true}, nil
	}
	if !on {
		return map[string]bool{"off": true}, nil
	}
	switch m.Type {
	case "compose":
		// A toolbar click requests a blank composer, never page text or a
		// clipboard read. Ignore a browser that has already lost focus.
		win := h.focused()
		if h.appDisabled(win.App) || (win.Pid > 0 && !h.hostOwns(peer, win.Pid)) {
			return nil, nil
		}
		anchor, _, ok := h.locate()
		if !ok {
			anchor = oniHelperAnchor{Output: win.Output, Kind: "probe"}
		}
		return nil, h.present(epoch, oniHelperSelection{App: win.App, Mode: "read", Source: "toolbar"}, nil, anchor, true)
	case "page":
		return map[string]bool{"ok": true}, nil
	case "image":
		return nil, h.browserImage(epoch, m)
	case "selection":
		return nil, h.browserSelection(epoch, call.Host, peer, m)
	case "clear":
		h.browserClear(call.Host, m.Tab, m.Reason == "focus")
	case "done":
		h.browserDone(epoch, call.Host, m)
	case "site":
		host := oniHelperSiteHost(m.Origin)
		if m.Off == nil || host == "" {
			return nil, errors.New("Could not read the site")
		}
		if err := h.setSiteOff(host, *m.Off); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("Unknown browser message")
	}
	return map[string]bool{"ok": true}, nil
}

// oniHelperHostID checks that the host names itself "<browser>-<pid>" with
// the pid the kernel gave for the caller.
func oniHelperHostID(host string, peer int) bool {
	i := strings.LastIndexByte(host, '-')
	if peer <= 0 || i < 1 || len(host) > 128 {
		return false
	}
	pid, err := strconv.Atoi(host[i+1:])
	return err == nil && pid == peer
}

// oniHelperPeerIsShell admits a caller only when it runs this very
// executable: the browser host is `oni-helper browser-host`.
func oniHelperPeerIsShell(pid int) bool {
	if pid <= 0 {
		return false
	}
	return oniHelperSameProgram("/proc/self/exe", fmt.Sprintf("/proc/%d/exe", pid))
}

// oniHelperSameProgram admits the same executable, or the copy that replaced it
// at the same path: an upgrade swaps the binary while this service keeps running,
// and a browser's native host can outlive the swap until the browser restarts it.
func oniHelperSameProgram(self, other string) bool {
	a, err := os.Stat(self)
	if err != nil {
		return false
	}
	b, err := os.Stat(other)
	if err == nil && os.SameFile(a, b) {
		return true
	}
	la, err := os.Readlink(self)
	if err != nil {
		return false
	}
	lb, err := os.Readlink(other)
	return err == nil && strings.TrimSuffix(la, " (deleted)") == strings.TrimSuffix(lb, " (deleted)")
}

// oniHelperHostOwns tells whether the host is a child of the window's
// process: the browser that started it.
func oniHelperHostOwns(hostPID, windowPID int) bool {
	if hostPID <= 0 || windowPID <= 0 {
		return false
	}
	current := hostPID
	for range 8 {
		parent, err := parentPid(current)
		if err != nil || parent <= 1 {
			return false
		}
		if parent == windowPID {
			return true
		}
		current = parent
	}
	return false
}

// oniHelperSiteHost is the host name of an origin or URL.
func oniHelperSiteHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
}

var oniSiteRule = regexp.MustCompile(`^(?:[a-z][a-z0-9+.-]*://)?(?:\*\.)?([a-z0-9-]+(?:\.[a-z0-9-]+)*)\.?(?::[0-9]+)?(?:[/?#]|$)`)

func oniStoredSiteHost(rule string) string {
	rule = strings.ToLower(strings.TrimSpace(rule))
	if m := oniSiteRule.FindStringSubmatch(rule); m != nil {
		return m[1]
	}
	return rule
}

// Only the selected pixels go into the composer. Do not carry over a text
// selection, page address or title from the browser.
func (h *oniHelper) browserImage(epoch uint64, m oniHelperBrowserMessage) error {
	site := oniHelperSiteHost(m.URL)
	if site == "" || len(m.URL) > 4096 || m.Tab < 0 || m.Frame < 0 {
		return errors.New("Could not read the image source")
	}
	win := h.focused()
	if h.siteDisabled(site) || h.appDisabled(win.App) {
		return nil
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(m.Data)
	var data string
	if err == nil && len(raw) <= oniScreenImageLimit {
		data, _ = oniScreenImage(raw)
	}
	if data == "" {
		h.notice(epoch, "Could not read this image. Try selecting a region instead.")
		return nil
	}
	h.mu.Lock()
	locate := h.locate
	h.mu.Unlock()
	anchor, _, ok := locate()
	if !ok {
		anchor = oniHelperAnchor{Output: win.Output, Kind: "probe"}
	}
	sel := oniHelperSelection{App: win.App, Mode: "read", Source: "browser", Host: site, HasImage: true, image: data}
	return h.present(epoch, sel, nil, anchor, true)
}

// browserSelection keeps the tab's selection and shows the pill at it,
// unless a composer or an answer window is open.
func (h *oniHelper) browserSelection(epoch uint64, host string, peer int, m oniHelperBrowserMessage) error {
	if strings.TrimSpace(m.Text) == "" || len(m.Text) > oniHelperTextMax || !utf8.ValidString(m.Text+m.Title+m.URL) || len(m.Title) > 1024 || len(m.URL) > 4096 {
		return errors.New("Could not read the selection")
	}
	site := oniHelperSiteHost(m.URL)
	if site == "" || m.Tab < 0 || m.Frame < 0 || h.siteDisabled(site) {
		return nil
	}
	win := h.focused()
	if win.Pid <= 0 {
		// A desktop that cannot say which window has focus drops every selection;
		// say so in browser status instead of leaving the row at "Waiting".
		h.mu.Lock()
		if c, ok := h.connected[peer]; ok {
			c.focus = "Oni could not read which window is focused, so it dropped a selection from the browser. Check that the desktop is running, then select again."
			h.connected[peer] = c
		}
		h.mu.Unlock()
		return nil
	}
	h.mu.Lock()
	if c, ok := h.connected[peer]; ok && c.focus != "" {
		c.focus = ""
		h.connected[peer] = c
	}
	h.mu.Unlock()
	if !h.hostOwns(peer, win.Pid) || h.appDisabled(win.App) {
		return nil
	}
	b := &oniHelperBrowserSelection{
		host: host, hostPID: peer, tab: m.Tab, frame: m.Frame, text: m.Text, mode: oniHelperMode(m.Mode),
		field: m.Field, editable: m.Editable && m.Mode == "write" && m.Field != "" && len(m.Field) <= 80,
		updateNeeded: m.Editable && m.Mode == "write" && m.Field == "",
		url:          m.URL, host2: site, title: m.Title,
		dpr: m.DPR, zoom: m.Zoom, point: m.Point,
	}
	if m.Rect != nil && m.Rect.W >= 0 && m.Rect.H >= 0 {
		b.rect = &oniHelperRect{X: int(m.Rect.X), Y: int(m.Rect.Y), W: int(m.Rect.W), H: int(m.Rect.H)}
	}
	h.mu.Lock()
	locate, scaleOf := h.locate, h.scaleOf
	h.mu.Unlock()
	pointer, scale, located := locate()
	if !located {
		pointer = oniHelperAnchor{Output: win.Output, Kind: "probe"}
	} else if scale <= 0 {
		scale = scaleOf(pointer.Output)
	}
	if located && b.point != nil {
		b.anchor = oniHelperBrowserRect(pointer, scale, b)
	} else {
		b.anchor = pointer
	}
	h.mu.Lock()
	b.at = h.now()
	if !h.current(epoch) || !h.settings.browserOn() || h.settings.siteOff(site) {
		h.mu.Unlock()
		return nil
	}
	if m.Cache {
		// Only into an empty overlay: an open pill or window keeps its own selection.
		if h.frame.Surface == "none" {
			h.browser = b
		}
		h.mu.Unlock()
		return nil
	}
	if connection, ok := h.connected[peer]; ok && connection.helper {
		connection.selected = true
		h.connected[peer] = connection
	}
	if h.frame.Surface == "window" || h.frame.Surface == "composer" {
		h.mu.Unlock()
		return nil
	}
	sel := oniHelperSelection{Text: b.text, Mode: b.mode, Source: "browser", App: win.App, URL: b.url, Host: site,
		Title: b.title, Replace: b.editable, Update: b.updateNeeded, Chars: utf8.RuneCountInString(b.text), browser: b}
	h.clearLocked()
	h.browser = b
	h.selection = sel
	if !located && b.point != nil {
		h.pending = b
	}
	h.frame.Seq++
	h.frame.Surface = "pill"
	h.frame.Anchor = b.anchor
	h.frame.Selection = sel
	h.publishLocked()
	h.mu.Unlock()
	h.background(func() { h.refreshMenu(epoch) })
	return nil
}

func (h *oniHelper) pillFocus(seq uint64, held bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.on || h.frame.Seq != seq || h.frame.Surface != "pill" || h.selection.browser == nil {
		return false
	}
	h.pillHeld = held
	return true
}

// A focus handoff drops the shortcut cache, not the quote in Oni's own layer.
// The quote still needs to hear about a later tab change or navigation.
func (h *oniHelper) browserClear(host string, tab int64, focus bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if b := h.browser; b != nil && b.host == host && (tab < 0 || b.tab == tab) {
		h.browser = nil
		h.pending = nil
	}
	if b := h.selection.browser; b != nil && b.host == host && (tab < 0 || b.tab == tab) {
		if !focus || !(h.frame.Keyboard || h.pillHeld) {
			h.clearBrowserPillLocked()
		}
	}
}

// A browser can terminate its native host without a final message.
func (h *oniHelper) browserDisconnected(peer int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.connected, peer)
	h.clearPeerSelectionLocked(peer)
}

func (h *oniHelper) clearPeerSelectionLocked(peer int) {
	if h.browser != nil && h.browser.hostPID == peer {
		h.browser = nil
		h.pending = nil
	}
	if b := h.selection.browser; b != nil && b.hostPID == peer {
		h.clearBrowserPillLocked()
	}
}

func (h *oniHelper) clearBrowserPillLocked() {
	if h.frame.Surface == "pill" {
		h.clearLocked()
		h.publishLocked()
	}
}

// browserDone is the tab's answer to a write-back.
func (h *oniHelper) browserDone(epoch uint64, host string, m oniHelperBrowserMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pending := h.writes[m.Req]
	if pending == nil || pending.browser.host != host || pending.browser.tab != m.Tab || pending.browser.frame != m.Frame || !h.current(epoch) {
		return
	}
	delete(h.writes, m.Req)
	if !m.OK {
		switch m.Reason {
		case "changed":
			h.setNoticeLocked("The text changed on the page. Copy the result instead.")
		case "secret":
			h.setNoticeLocked("Oni does not write into protected fields")
		default:
			h.setNoticeLocked("Could not write into the page. Copy the result instead.")
		}
		h.publishLocked()
		return
	}
	switch m.Op {
	case "replace":
		h.undo = pending
		h.frame.Undo = true
		if m.Background {
			h.setNoticeLocked("Replaced in " + pending.browser.host2)
		} else {
			h.setNoticeLocked("Replaced")
		}
	case "insert":
		h.undo = nil
		h.frame.Undo = false
		if m.Background {
			h.setNoticeLocked("Inserted in " + pending.browser.host2)
		} else {
			h.setNoticeLocked("Inserted")
		}
	case "undo":
		h.undo = nil
		h.frame.Undo = false
		h.setNoticeLocked("Restored")
	}
	h.publishLocked()
}

func (h *oniHelper) publishOutboundLocked(host string, tab int64, msg map[string]any) {
	if h.outbound == nil {
		return
	}
	body, _ := json.Marshal(map[string]any{"host": host, "tab": tab, "msg": msg})
	h.outbound.publish(body)
}

// sendWriteLocked asks the tab to write and remembers what undoes it.
func (h *oniHelper) sendWriteLocked(b *oniHelperBrowserSelection, op string, msg map[string]any, undo *oniHelperUndo) {
	h.req++
	msg["type"] = op
	msg["req"] = h.req
	msg["frame"] = b.frame
	msg["field"] = b.field
	if h.writes == nil {
		h.writes = map[uint64]*oniHelperUndo{}
	}
	if len(h.writes) > 32 {
		h.writes = map[uint64]*oniHelperUndo{}
	}
	if undo == nil {
		undo = &oniHelperUndo{}
	}
	undo.browser = b
	h.writes[h.req] = undo
	h.publishOutboundLocked(b.host, b.tab, msg)
}

// oniHelperRefocusWait is how long a write into an AT-SPI field keeps trying
// while the field gets the focus back: the helper's own surface held the
// keyboard until it folded, and until the compositor and then the toolkit
// have handed the focus back (niri reports no focused window, the field is
// not "focused" yet) the write refuses. Only that refusal is tried again;
// nothing is written until every check passes.
var oniHelperRefocusWait = 1500 * time.Millisecond

func (h *oniHelper) writeField(replace func(*oniReplaceTarget, string) error, target *oniReplaceTarget, text string) error {
	deadline := time.Now().Add(oniHelperRefocusWait)
	for {
		err := replace(target, text)
		if !errors.Is(err, errOniReplaceUnavailable) || target.pid <= 0 || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(60 * time.Millisecond)
	}
}

// writeBack is Replace (insert false) or Insert, into the AT-SPI field or the
// browser field the selection came from.
func (h *oniHelper) writeBack(text string, insert bool) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	text, err = h.shownAnswer(text)
	if err != nil {
		return err
	}
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return errOniHelperOff
	}
	if b := h.selection.browser; b != nil {
		if b.updateNeeded {
			h.mu.Unlock()
			return errors.New(browserWriteUpdate)
		}
		if !b.editable || h.settings.siteOff(b.host2) {
			h.mu.Unlock()
			return errOniReplaceUnavailable
		}
		if insert {
			h.sendWriteLocked(b, "insert", map[string]any{"text": text, "expect": b.text}, nil)
		} else {
			h.sendWriteLocked(b, "replace", map[string]any{"text": text, "expect": b.text},
				&oniHelperUndo{text: b.text, expect: text})
		}
		h.mu.Unlock()
		return nil
	}
	target := h.target
	h.target = nil
	replace := h.replace
	h.mu.Unlock()
	if target == nil {
		return errOniReplaceUnavailable
	}
	if insert {
		text, err = oniContinuationText(target, text)
		if err != nil {
			return err
		}
	}
	updated, err := oniReplacementText(target, target.original, text, target.start, target.end, target.selected)
	if err != nil {
		return err
	}
	if err := h.writeField(replace, target, text); err != nil {
		return err
	}
	undo := *target
	undo.original = updated
	undo.selected = false
	undo.start, undo.end = 0, int32(len([]rune(updated)))
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.current(epoch) {
		return nil
	}
	h.undo = &oniHelperUndo{target: &undo, text: target.original}
	h.frame.Undo = target.original != ""
	if insert {
		h.setNoticeLocked("Inserted")
	} else {
		h.setNoticeLocked("Replaced")
	}
	h.publishLocked()
	return nil
}

// undoWrite puts the field back as it was before Replace or Insert.
func (h *oniHelper) undoWrite() error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	h.mu.Lock()
	undo := h.undo
	h.undo = nil
	h.frame.Undo = false
	replace := h.replace
	if undo != nil && undo.browser != nil && !h.settings.siteOff(undo.browser.host2) {
		h.sendWriteLocked(undo.browser, "undo", map[string]any{"text": undo.text, "expect": undo.expect}, nil)
		h.publishLocked()
		h.mu.Unlock()
		return nil
	}
	h.publishLocked()
	h.mu.Unlock()
	if undo != nil && undo.job != nil {
		h.undoClosed(undo.job)
		return nil
	}
	if undo == nil || undo.target == nil {
		return errors.New("There is nothing to undo")
	}
	if err := h.writeField(replace, undo.target, undo.text); err != nil {
		return err
	}
	h.notice(epoch, "Restored")
	return nil
}

// copy puts text (or the shown answer) on the clipboard. Quiet leaves out
// the "Copied" notice: the button that asked shows its own tick.
func (h *oniHelper) copy(text string, quiet bool) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	text, err = h.shownAnswer(text)
	if err != nil {
		return err
	}
	h.mu.Lock()
	copyText := h.copyText
	h.mu.Unlock()
	if err := copyText(text); err != nil {
		return err
	}
	if !quiet {
		h.notice(epoch, "Copied")
	}
	return nil
}

func oniHelperCopy(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wl-copy", "--type", "text/plain;charset=utf-8")
	cmd.Stdin = strings.NewReader(text)
	if cmd.Run() != nil {
		return errors.New("Could not copy the result")
	}
	return nil
}
