package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"ryoku/oni/internal/gate"
	"ryoku/oni/wire"
)

// Oni Helper is the small window that acts on selected text. The daemon
// gathers (the selection, where it is, the stream of an answer) and the
// shell's QML renders what the `oni_helper` topic says. Its switch is
// oni.on && oni.helper.on; while it is off nothing here runs or waits.

var (
	errOniHelperOff       = errors.New("Turn on Oni Helper in Ryoni settings")
	errOniHelperAppOff    = errors.New("Oni Helper is off in this app. Check your Oni Helper settings")
	errOniHelperNoAnswer  = errors.New("There is no answer to use yet")
	errOniHelperNoText    = errors.New("Select some text or type a question")
	errOniHelperNoRegion  = errors.New("Could not place the picture")
	errOniHelperNoSetting = errors.New("Oni Helper could not save this setting")
)

const (
	oniHelperTextMax   = 64 << 10  // selection and typed text
	oniHelperAnswerMax = 256 << 10 // one page's answer
	oniHelperCopiedMax = 128       // the Clipboard chip's preview
	oniHelperPagesMax  = 16
)

// Default pins, as wire.HelperDefaultPinsRead and wire.HelperDefaultPinsWrite.
var (
	oniHelperDefaultPinsRead  = []string{"translate", "explain", "summarize"}
	oniHelperDefaultPinsWrite = []string{"improve", "grammar", "translate"}
)

const oniHelperPinsMax = 8
const oniHelperLanguagesMax = 5

type oniHelperRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type oniHelperAnchor struct {
	Output string         `json:"output"`
	X      int            `json:"x"`
	Y      int            `json:"y"`
	Rect   *oniHelperRect `json:"rect"`
	Kind   string         `json:"kind"`
	Up     bool           `json:"up"`
	// The app's window, for a bubble opened from its Ask button.
	Within *oniHelperRect `json:"within,omitempty"`
}

type oniHelperSelection struct {
	HasImage bool   `json:"hasImage,omitempty"`
	image    string // Private to the daemon, never part of a UI frame.
	browser  *oniHelperBrowserSelection
	Text     string `json:"text"`
	Mode     string `json:"mode"`
	Source   string `json:"source"`
	App      string `json:"app"`
	URL      string `json:"url"`
	Host     string `json:"host"`
	Title    string `json:"title"`
	Replace  bool   `json:"replace"`
	Update   bool   `json:"updateNeeded,omitempty"`
	Chars    int    `json:"chars"`
}

// oniHelperPage is one answer in the window's thread. Pages that share a Turn
// are the same question answered again (a regenerate, or the question edited
// and sent again); the window shows one of them per turn.
type oniHelperPage struct {
	Run          string `json:"run"`
	Turn         int    `json:"turn"`
	Action       string `json:"action"`
	Title        string `json:"title"`
	Prompt       string `json:"prompt"`
	Language     string `json:"language,omitempty"`
	State        string `json:"state"`
	Text         string `json:"text"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	ModelName    string `json:"modelName"`
	ProviderName string `json:"providerName"`
	Tokens       int    `json:"tokens"`
	Error        string `json:"error"`
	Code         string `json:"code"`
	Fix          string `json:"fix"`
	FixAction    string `json:"fixAction"`
	// A job in an app: how many tools ran, and what came of it.
	Steps    int              `json:"steps,omitempty"`
	Plan     *oniPagePlan     `json:"plan,omitempty"`
	Progress *oniProgress     `json:"progress,omitempty"`
	Said     string           `json:"said,omitempty"`
	Undo     bool             `json:"undo,omitempty"`
	Show     *wire.HelperShow `json:"show,omitempty"`
	app      *oniAskState
}

type oniHelperStatus struct {
	On        bool   `json:"on"`
	Ready     bool   `json:"ready"`
	Why       string `json:"why"`
	Fix       string `json:"fix"`
	FixAction string `json:"fixAction"`
	Model     string `json:"model"`
	// Instead takes typed questions while the person has no Ember and chose no
	// model. It is never saved, and the field shows its name first.
	Instead *oniHelperModel `json:"instead,omitempty"`

	wire.HelperLeft
}

type oniHelperModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type oniHelperSpeak struct {
	Run   string  `json:"run"`
	State string  `json:"state"`
	Index int     `json:"index"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	Voice string  `json:"voice"`
	Speed float64 `json:"speed"`
	Error string  `json:"error"`
}

type oniHelperPins struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
}

type oniHelperFrame struct {
	Harness   string             `json:"harness"`
	On        bool               `json:"on"`
	Seq       uint64             `json:"seq"`
	Surface   string             `json:"surface"`
	Keyboard  bool               `json:"keyboard"`
	Anchor    oniHelperAnchor    `json:"anchor"`
	Selection oniHelperSelection `json:"selection"`
	Ask       *oniAsk            `json:"ask,omitempty"`
	Copied    string             `json:"copied"`
	Thread    string             `json:"thread"`
	Page      int                `json:"page"`
	Pages     []oniHelperPage    `json:"pages"`

	Actions json.RawMessage `json:"actions"`
	Models  json.RawMessage `json:"models"`
	Model   string          `json:"model"`
	// Pick is the model Regenerate's ▾ asked for: the open answer goes on with it,
	// under its name, until another is chosen or the answer closes.
	Pick      string          `json:"pick,omitempty"`
	Pins      oniHelperPins   `json:"pins"`
	Languages []string        `json:"languages"`
	Status    oniHelperStatus `json:"status"`
	Speak     oniHelperSpeak  `json:"speak"`
	Undo      bool            `json:"undo"`
	// PutBack: the notice's undo is for a job an app did, not for typed text.
	PutBack bool   `json:"putBack,omitempty"`
	Notice  string `json:"notice"`
	// NoticeSeq bumps with every notice, so the same text shows again.
	NoticeSeq uint64 `json:"noticeSeq"`
}

// oniHelperSettings is what the daemon reads of oni.helper.
type oniHelperSettings struct {
	Target  gate.Target `json:"target"`
	Browser *bool       `json:"browser"`
	On      bool        `json:"on"`
	Pins    struct {
		Read  []string `json:"read"`
		Write []string `json:"write"`
	} `json:"pins"`
	Languages     []string `json:"languages"`
	DisabledSites []string `json:"disabledSites"`
	DisabledApps  []string `json:"disabledApps"`
	TTS           struct {
		Voice string  `json:"voice"`
		Speed float64 `json:"speed"`
	} `json:"tts"`
}

func (s oniHelperSettings) browserOn() bool { return s.Browser == nil || *s.Browser }

// oniHelperBrowserSelection is the last selection a browser reported, kept so
// both shortcuts can reach it, and so Replace knows where to write.
type oniHelperBrowserSelection struct {
	host         string
	hostPID      int
	tab          int64
	frame        int64
	field        string
	text         string
	mode         string
	editable     bool
	updateNeeded bool
	url          string
	host2        string // the page's host name
	title        string
	at           time.Time
	// placement data kept until the pointer is known
	rect   *oniHelperRect
	point  *oniHelperPoint
	dpr    float64
	zoom   float64
	anchor oniHelperAnchor
}

type oniHelperPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// oniHelperUndo restores the field after a Replace or Insert.
type oniHelperUndo struct {
	target  *oniReplaceTarget // AT-SPI: the field as Oni left it
	text    string            // what to put back
	browser *oniHelperBrowserSelection
	expect  string
	job     *oniJobUndo // what an app did after its window was closed
}

type oniHelper struct {
	mu       sync.Mutex
	siteMu   sync.Mutex
	bg       sync.WaitGroup // everything started in the background
	d        *daemon
	topic    *stateTopic
	outbound *stateTopic
	on       bool
	epoch    uint64
	soft     gate.Target // the model setTarget is saving
	settings oniHelperSettings
	frame    oniHelperFrame

	selection oniHelperSelection
	target    *oniReplaceTarget
	browser   *oniHelperBrowserSelection
	connected map[int]browserConnection // native hosts, by peer pid
	copied    string
	pending   *oniHelperBrowserSelection // waits for the pointer before it can be placed
	pillHeld  bool

	runGen  uint64
	runStop context.CancelFunc

	runPage int

	ask     *oniAskState // set while the window asks an app
	apps    []gate.App   // Ryoni's table, kept until the next menu refresh
	jobs    map[string]context.CancelFunc
	looking bool // the app is being asked whether a job was put back

	first oniHelperRunArgs // the thread's first run, which an edited first question runs again

	speakGen  uint64
	speakStop context.CancelFunc

	undo    *oniHelperUndo
	req     uint64
	writes  map[uint64]*oniHelperUndo // browser write-backs waiting for done
	refresh time.Time
	// readings of helper.status: how many were asked for, and the newest that answered
	asked    atomic.Uint64
	answered uint64

	// seams, replaced in tests
	now         func() time.Time
	locate      func() (oniHelperAnchor, float64, bool)
	scaleOf     func(output string) float64
	focused     func() oniHelperWindow
	readContext func() (oniContext, error)
	readText    func(primary bool) (string, error)
	replace     func(*oniReplaceTarget, string) error
	copyText    func(string) error
	peerAllowed func(pid int) bool
	hostOwns    func(hostPID, windowPID int) bool

	captureScreen func(output string) (string, error)
}

// oniHelperWindow is the focused window as the wm seam reports it.
type oniHelperWindow struct {
	ID     string
	App    string
	Title  string
	Pid    int
	Output string
	X, Y   int
	Width  int
	Height int
	Placed bool
}

func (d *daemon) startOniHelper() {
	if d.oniHelper == nil {
		d.oniHelper = &oniHelper{}
	}
	h := d.oniHelper
	h.mu.Lock()
	h.d = d
	h.defaultsLocked()
	h.topic = newTopic(false)
	h.outbound = newTopic(true)
	h.publishLocked()
	h.mu.Unlock()
	h.registerCalls(d)
}

// background runs fn on its own goroutine, counted so a test can wait.
func (h *oniHelper) background(fn func()) {
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		fn()
	}()
}

func (h *oniHelper) defaultsLocked() {
	if h.now == nil {
		h.now = time.Now
	}
	if h.locate == nil {
		h.locate = h.d.oniHelperLocatePointer
	}
	if h.scaleOf == nil {
		h.scaleOf = h.d.oniHelperOutputScale
	}
	if h.focused == nil {
		h.focused = h.d.oniHelperFocusedWindow
	}
	if h.readContext == nil {
		h.readContext = oniFocusedContext
	}
	if h.readText == nil {
		h.readText = oniReadSelection
	}
	if h.replace == nil {
		h.replace = oniReplace
	}
	if h.copyText == nil {
		h.copyText = oniHelperCopy
	}
	if h.peerAllowed == nil {
		h.peerAllowed = oniHelperPeerIsShell
	}
	if h.hostOwns == nil {
		h.hostOwns = oniHelperHostOwns
	}
	if h.captureScreen == nil {
		h.captureScreen = oniCaptureScreen
	}
}

func (h *oniHelper) publishLocked() {
	if h.topic == nil {
		return
	}
	if !h.on {
		h.topic.publish([]byte(`{"on":false}`))
		return
	}
	f := h.frame
	f.PutBack = f.Undo && h.undo != nil && h.undo.job != nil
	f.On = true
	if f.Pages == nil {
		f.Pages = []oniHelperPage{}
	}
	if f.Languages == nil {
		f.Languages = []string{}
	}
	body, _ := json.Marshal(f)
	h.topic.publish(body)
}

// configure follows the app settings. It runs under the settings store's
// lock, so it must never call back into the store.
func (h *oniHelper) configure(oniOn bool, raw json.RawMessage) {
	var s oniHelperSettings
	var whole struct {
		Helper json.RawMessage `json:"helper"`
	}
	if json.Unmarshal(raw, &whole) == nil && len(whole.Helper) > 0 {
		if json.Unmarshal(whole.Helper, &s) != nil {
			s = oniHelperSettings{}
		}
	}
	on := oniOn && s.On
	h.mu.Lock()
	changed := s.Target != h.settings.Target
	// A model picked in the popup keeps what it shows; one changed in
	// Ryoni's page starts over, as the old thread was not asked about it.
	reset := changed && s.Target != h.soft
	h.soft = gate.Target{}
	if changed {
		h.frame.Status.Instead = nil
	}
	browserOff := !s.browserOn() && h.settings.browserOn()
	if h.on != on || reset || browserOff {
		h.epoch++
	}
	if !on {
		for _, stop := range h.jobs {
			stop()
		}
	}
	if h.on && (!on || reset || browserOff && h.selection.Source == "browser") {
		if h.runStop != nil {
			h.runStop()
		}
		if h.speakStop != nil {
			h.speakStop()
		}
		h.clearLocked()
	}
	if !on || browserOff {
		for pid, connection := range h.connected {
			connection.selected = false
			h.connected[pid] = connection
		}
	}
	if !on || reset || browserOff {
		h.browser = nil
		h.pending = nil
		h.publishOutboundLocked("*", 0, map[string]any{"type": "dismiss"})
	}
	if !on || reset {
		h.refresh = time.Time{}
		h.frame = oniHelperFrame{Seq: h.frame.Seq}
	}
	if changed {
		h.d.engine.SetTarget(s.Target)
	}
	h.settings = s
	h.on = on
	if !on {
		h.publishLocked()
		h.mu.Unlock()
		return
	}
	h.frame.Pins = oniHelperPins{
		Read:  oniHelperPinList(s.Pins.Read, oniHelperDefaultPinsRead),
		Write: oniHelperPinList(s.Pins.Write, oniHelperDefaultPinsWrite),
	}
	h.frame.Languages = oniHelperStrings(s.Languages, oniHelperLanguagesMax)
	t := gate.Effective(s.Target)
	h.frame.Harness = t.Harness
	h.frame.Model = ""
	if t.Valid() {
		h.frame.Model = t.ID()
	}
	h.frame.Speak.Speed = s.TTS.Speed
	if h.frame.Speak.Speed <= 0 {
		h.frame.Speak.Speed = 1
	}
	if h.frame.Speak.State == "" {
		h.frame.Speak.State = "idle"
	}
	if h.frame.Surface == "" {
		h.frame.Surface = "none"
	}
	if h.frame.Anchor.Kind == "" {
		h.frame.Anchor.Kind = "pointer"
	}
	h.publishLocked()
	h.mu.Unlock()
}

func oniHelperPinList(list, fallback []string) []string {
	out := oniHelperStrings(list, oniHelperPinsMax)
	if len(out) == 0 {
		return slices.Clone(fallback)
	}
	return out
}

// oniHelperStrings keeps the first max distinct non-empty strings.
func oniHelperStrings(list []string, max int) []string {
	out := []string{}
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" || !utf8.ValidString(item) || len(item) > 256 || slices.Contains(out, item) {
			continue
		}
		out = append(out, item)
		if len(out) == max {
			break
		}
	}
	return out
}

// clearLocked forgets everything one surface held: the selection, the
// thread, the reading and the write-back targets. The caller stops what ran.
func (h *oniHelper) clearLocked() {
	h.dropWaitingLocked()
	h.ask, h.frame.Ask = nil, nil
	h.runGen++
	h.speakGen++
	h.runStop, h.speakStop = nil, nil
	h.selection = oniHelperSelection{}
	h.target = nil
	h.copied = ""
	h.pending = nil
	h.pillHeld = false
	h.undo = nil

	h.first = oniHelperRunArgs{}
	h.frame.Surface = "none"
	h.frame.Keyboard = false
	h.frame.Selection = oniHelperSelection{}
	h.frame.Copied = ""
	h.frame.Thread = ""
	h.frame.Pick = ""
	h.frame.Page = 0
	h.frame.Pages = nil

	h.frame.Undo = false
	h.frame.Notice = ""
	h.frame.Speak = oniHelperSpeak{State: "idle", Speed: h.frame.Speak.Speed, Voice: h.frame.Speak.Voice}
}

// access is the switch check every call makes; the epoch drops a result
// that finished after the switch went off and on again.
func (h *oniHelper) access() (uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.on {
		return 0, errOniHelperOff
	}
	return h.epoch, nil
}

func (h *oniHelper) current(epoch uint64) bool {
	return h.on && h.epoch == epoch
}

// Super+Alt+Space promotes a passive selection pill to a focused question.
// Pressing it again dismisses the question or answer without reading new text.
func (h *oniHelper) toggle() error {
	h.mu.Lock()
	shown := h.frame.Surface == "composer" || h.frame.Surface == "window"
	h.mu.Unlock()
	if shown {
		h.dismiss()
		return nil
	}
	return h.show(true, true)
}

// open is Super+Shift+O: the pill at the selection with the keyboard, or
// the composer when nothing is selected.
func (h *oniHelper) open() error {
	return h.show(false, false)
}

// show reads the selection and presents it. With key set and nothing
// selected, a window of an app that can be asked opens its own question box.
func (h *oniHelper) show(composer, key bool) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	win := h.focused()
	if h.appDisabled(win.App) {
		return errOniHelperAppOff
	}
	sel, target, anchor, err := h.capture(win)
	if err != nil {
		return err
	}
	if key && sel.Text == "" && !sel.HasImage && h.askFocused(epoch, win) {
		return nil
	}
	return h.present(epoch, sel, target, anchor, composer)
}

// region opens the composer where the screenshot tool cut a picture for it:
// the rect is output-local logical px, the surface sits under it (or above
// when there is no room). Nothing is selected, so the composer shows its
// chips and the picture rides along with the next question.
func (h *oniHelper) region(output string, x, y, w, hgt int) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	const limit = 1 << 15
	if output == "" || x < 0 || y < 0 || w < 1 || hgt < 1 || x > limit || y > limit || w > limit || hgt > limit {
		return errOniHelperNoRegion
	}
	win := h.focused()
	if h.appDisabled(win.App) {
		return errOniHelperAppOff
	}
	rect := &oniHelperRect{X: x, Y: y, W: w, H: hgt}
	anchor := oniHelperAnchor{Output: output, X: x + w/2, Y: y + hgt, Rect: rect, Kind: "selection"}
	sel := oniHelperSelection{Mode: "read", App: win.App}
	return h.present(epoch, sel, nil, anchor, true)
}

// present publishes the surface for a selection (or none) at its anchor.
func (h *oniHelper) present(epoch uint64, sel oniHelperSelection, target *oniReplaceTarget, anchor oniHelperAnchor, composer bool) error {
	copied := ""
	if sel.Text == "" && !sel.HasImage && sel.Source != "toolbar" {
		if text, err := h.readText(false); err == nil {
			copied = text
		}
	}
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return errOniHelperOff
	}
	if sel.Source == "toolbar" && (h.frame.Surface == "composer" || h.frame.Surface == "window") {
		h.frame.Keyboard = true
		h.publishLocked()
		h.mu.Unlock()
		return nil
	}
	if sel.browser != nil && (sel.browser != h.browser || h.settings.siteOff(sel.Host)) {
		h.mu.Unlock()
		return nil
	}
	if sel.HasImage || sel.Source == "toolbar" {
		if !h.settings.browserOn() || h.settings.siteOff(sel.Host) || slices.Contains(h.settings.DisabledApps, sel.App) {
			h.mu.Unlock()
			return nil
		}
		h.browser = nil
	}
	stopRun, stopSpeak := h.runStop, h.speakStop
	h.clearLocked()
	h.selection = sel
	h.target = target
	h.copied = copied
	if anchor.Kind == "probe" && sel.browser != nil && sel.browser == h.browser && sel.browser.point != nil {
		h.pending = sel.browser
	}
	h.frame.Seq++
	h.frame.Keyboard = true
	h.frame.Anchor = anchor
	h.frame.Selection = sel
	h.frame.Copied = oniHelperPreview(copied, oniHelperCopiedMax)
	if composer || sel.Text == "" {
		h.frame.Surface = "composer"
	} else {
		h.frame.Surface = "pill"
	}
	h.publishLocked()
	h.mu.Unlock()
	if stopRun != nil {
		stopRun()
	}
	if stopSpeak != nil {
		stopSpeak()
	}

	h.background(func() { h.refreshMenu(epoch) })
	return nil
}

// capture reads the selection: the focused browser tab's, then AT-SPI, then
// the PRIMARY selection. Nothing selected is not an error.
func (h *oniHelper) capture(win oniHelperWindow) (oniHelperSelection, *oniReplaceTarget, oniHelperAnchor, error) {
	h.mu.Lock()
	browser, settings := h.browser, h.settings
	var hosts []int
	if settings.browserOn() {
		for peer, conn := range h.connected {
			if conn.helper {
				hosts = append(hosts, peer)
			}
		}
	}
	h.mu.Unlock()
	if settings.browserOn() && browser != nil && win.Pid > 0 && h.hostOwns(browser.hostPID, win.Pid) &&
		!settings.siteOff(browser.host2) && h.now().Sub(browser.at) < oniHelperBrowserFresh {
		sel := oniHelperSelection{
			Text: browser.text, Mode: browser.mode, Source: "browser", App: win.App,
			URL: browser.url, Host: browser.host2, Title: browser.title,
			Replace: browser.editable, Update: browser.updateNeeded, Chars: utf8.RuneCountInString(browser.text), browser: browser,
		}
		anchor := browser.anchor
		if anchor.Kind == "" || anchor.Kind == "probe" && browser.point == nil {
			anchor = h.pointerAnchor()
		}
		return sel, nil, anchor, nil
	}
	// Only the extension knows which site is active. Do not read around it
	// through accessibility or PRIMARY when its selection is unavailable.
	blocked := false
	if win.Pid > 0 {
		blocked = slices.ContainsFunc(hosts, func(peer int) bool { return h.hostOwns(peer, win.Pid) })
	}
	if !blocked && len(settings.DisabledSites) > 0 {
		blocked = browserAppID(win.App) != ""
		if !blocked && win.Pid > 0 {
			exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", win.Pid))
			blocked = browserExeID(exe) != ""
		}
	}
	app := win.App
	if blocked {
		return oniHelperSelection{Mode: "read", App: app}, nil, h.pointerAnchor(), nil
	}
	ctxt, err := h.readContext()
	if err == nil && strings.TrimSpace(ctxt.Text) != "" {
		text := ctxt.Text
		if len(text) > oniHelperTextMax {
			return oniHelperSelection{}, nil, oniHelperAnchor{}, errors.New("Selection is too large")
		}
		mode := "read"
		if ctxt.target != nil {
			mode = "write"
		}
		sel := oniHelperSelection{Text: text, Mode: mode, Source: "atspi", App: app,
			Replace: ctxt.target != nil, Chars: utf8.RuneCountInString(text)}
		anchor := h.extentsAnchor(win, ctxt.extents)
		return sel, ctxt.target, anchor, nil
	}
	if errors.Is(err, errOniProtectedField) {
		return oniHelperSelection{}, nil, oniHelperAnchor{}, err
	}
	anchor := h.pointerAnchor()
	if text, err := h.readText(true); err == nil {
		sel := oniHelperSelection{Text: text, Mode: "read", Source: "primary", App: app,
			Chars: utf8.RuneCountInString(text)}
		return sel, nil, anchor, nil
	}
	return oniHelperSelection{Mode: "read", App: app}, nil, anchor, nil
}

func oniHelperPreview(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

func (h *oniHelper) appDisabled(app string) bool {
	if app == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Contains(h.settings.DisabledApps, app)
}

func (h *oniHelper) siteDisabled(host string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.settings.siteOff(host)
}

func (s oniHelperSettings) siteOff(host string) bool {
	return host != "" && slices.ContainsFunc(s.DisabledSites, func(site string) bool {
		site = oniStoredSiteHost(site)
		return host == site || strings.HasSuffix(host, "."+site)
	})
}

// dismiss closes every helper surface and stops what they ran. The Undo of
// the last Replace stays: its placard outlives the window it came from.
func (h *oniHelper) dismiss() {
	h.mu.Lock()
	stopRun, stopSpeak := h.runStop, h.speakStop
	if b := h.selection.browser; b != nil {
		h.publishOutboundLocked(b.host, b.tab, map[string]any{"type": "dismiss"})
	}
	undo, offer := h.undo, h.leaveJobsLocked()
	h.browser = nil
	h.clearLocked()
	h.undo = undo
	h.frame.Undo = undo != nil
	offer()
	h.publishLocked()
	h.mu.Unlock()
	if stopRun != nil {
		stopRun()
	}
	if stopSpeak != nil {
		stopSpeak()
	}

}

// noticeLocked sets the one-line result QML shows in a placard.
func (h *oniHelper) notice(epoch uint64, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.current(epoch) {
		return
	}
	h.setNoticeLocked(text)
	h.publishLocked()
}

func (h *oniHelper) setNoticeLocked(text string) {
	h.frame.Notice = text
	h.frame.NoticeSeq++
}

// patchSetting writes one oni.helper key through the settings store; the
// store's change comes back through configure.
func (h *oniHelper) patchSetting(key string, value any) error {
	if h.d == nil || h.d.settings == nil {
		return errOniHelperNoSetting
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return errOniHelperNoSetting
	}
	if err := h.d.settings.patch("oni.helper."+key, raw); err != nil {
		return errOniHelperNoSetting
	}
	return nil
}

func (h *oniHelper) pin(id, mode string, on bool) error {
	if id == "" || len(id) > 128 || (mode != "read" && mode != "write") {
		return errors.New("Choose an action to pin")
	}
	h.mu.Lock()
	list := slices.Clone(h.frame.Pins.Read)
	if mode == "write" {
		list = slices.Clone(h.frame.Pins.Write)
	}
	h.mu.Unlock()
	has := slices.Contains(list, id)
	switch {
	case on && has, !on && !has:
		return nil
	case on:
		if len(list) >= oniHelperPinsMax {
			return errors.New("Unpin an action first")
		}
		list = append(list, id)
	default:
		if len(list) == 1 {
			return errors.New("Keep at least one pinned action")
		}
		list = slices.DeleteFunc(list, func(item string) bool { return item == id })
	}
	return h.patchSetting("pins."+mode, list)
}

func (h *oniHelper) setLanguage(language string) error {
	language = strings.TrimSpace(language)
	if language == "" || len(language) > 64 || !utf8.ValidString(language) {
		return errors.New("Choose a language")
	}
	h.mu.Lock()
	list := append([]string{language}, h.frame.Languages...)
	h.mu.Unlock()
	return h.patchSetting("languages", oniHelperStrings(list, oniHelperLanguagesMax))
}

// setTarget saves the popup's model for every surface, Ryoni's page too.
// Only a row of the last list is taken; Ember is always offered.
func (h *oniHelper) setTarget(t gate.Target) error {
	if !t.Valid() {
		return errors.New("Choose a model")
	}
	h.mu.Lock()
	// Back from a pick to the model it stood in for chooses nothing new. Saved, a
	// ready model would keep its place once there is a plan.
	pick := h.frame.Pick
	h.frame.Pick = ""
	back := pick != "" && h.modelLocked("typed") == t.ID()
	h.frame.Pick = pick
	listed := back || t == gate.Ember || oniHelperListed(h.frame.Models, t.ID())
	if listed {
		if !back {
			h.soft = t
		}
		if h.ask != nil {
			h.ask.named = t.ID()
		}
	}
	h.mu.Unlock()
	if !listed {
		return errors.New("Choose a model from the list")
	}
	if !back {
		if h.d == nil || h.d.settings == nil {
			return errOniHelperNoSetting
		}
		raw, _ := json.Marshal(t)
		if _, err := h.d.settings.preferences(raw); err != nil {
			return err
		}
	}
	h.mu.Lock()
	if h.frame.Pick != "" {
		h.frame.Pick = ""
		h.publishLocked()
	}
	h.mu.Unlock()
	// a popup that said "Ember can't answer" learns the new model can
	if epoch, err := h.access(); err == nil {
		h.background(func() { h.refreshStatus(epoch, 0) })
	}
	return nil
}

func oniHelperListed(models json.RawMessage, id string) bool {
	var rows []struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(models, &rows)
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

func (h *oniHelper) setSiteOff(host string, off bool) error {
	h.siteMu.Lock()
	defer h.siteMu.Unlock()
	h.mu.Lock()
	sites := slices.Clone(h.settings.DisabledSites)
	h.mu.Unlock()
	matches := func(site string) bool { return oniStoredSiteHost(site) == host }
	if slices.ContainsFunc(sites, matches) == off {
		return nil
	}
	if off {
		sites = append(sites, host)
	} else {
		sites = slices.DeleteFunc(sites, matches)
	}
	return h.patchSetting("disabledSites", sites)
}

// disable turns the helper off for now, for a site, for an app or everywhere.
func (h *oniHelper) disable(scope string) error {
	h.mu.Lock()
	sel := h.selection
	apps := slices.Clone(h.settings.DisabledApps)
	h.mu.Unlock()
	switch scope {
	case "here":
		h.dismiss()
		return nil
	case "site":
		if sel.Source != "browser" || sel.Host == "" {
			return errors.New("This selection is not on a website")
		}
		h.dismiss()
		return h.setSiteOff(sel.Host, true)
	case "app":
		if sel.App == "" {
			return errors.New("Oni Helper cannot tell which app this is")
		}
		h.dismiss()
		if slices.Contains(apps, sel.App) {
			return nil
		}
		return h.patchSetting("disabledApps", append(apps, sel.App))
	case "everywhere":
		h.dismiss()
		return h.patchSetting("on", false)
	}
	return errors.New("Choose where to turn Oni Helper off")
}

func (h *oniHelper) setPage(index int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if index < 0 || index >= len(h.frame.Pages) {
		return errors.New("There is no such page")
	}
	h.frame.Page = index
	h.publishLocked()
	return nil
}

// shownAnswer is the text Replace, Insert, Copy and read aloud use when the
// call names none: the shown page, once it is written.
func (h *oniHelper) shownAnswer(text string) (string, error) {
	if text != "" {
		if len(text) > oniHelperAnswerMax || !utf8.ValidString(text) {
			return "", errors.New("Text is too large")
		}
		return text, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.frame.Page < len(h.frame.Pages) {
		page := h.frame.Pages[h.frame.Page]
		if page.State == "done" && strings.TrimSpace(page.Text) != "" {
			return page.Text, nil
		}
	}
	return "", errOniHelperNoAnswer
}
