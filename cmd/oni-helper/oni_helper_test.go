package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	wm "ryoku/oni/internal/wm"
)

// oniHelperFake puts a fake ryoni on PATH. `helper run` saves its input and
// answers as the file "mode" says: ok streams an answer, fail exits with a
// sentence, error sends an error event, sleep waits to be killed.
type oniHelperFake struct {
	dir string
}

const oniHelperFakeScript = `#!/bin/sh
dir=$(dirname "$0")
printf '%s\n' "$*" >> "$dir/calls"
mode=$(cat "$dir/mode" 2>/dev/null)
case "$1 $2" in
"helper run")
	n=$(ls "$dir" | grep -c '^input-')
	cat > "$dir/input-$n"
	case "$mode" in
	fail) echo 'ryoni: The Gate is off. Turn it on in Ryoni.' >&2; exit 1 ;;
	cancel) printf '{"run":"r%s","thread":"t1","kind":"start"}\n' "$n"; exit 3 ;;
	error) printf '{"run":"r%s","thread":"t1","kind":"start"}\n{"run":"r%s","thread":"t1","kind":"error","error":"No model can answer now","code":"no_model"}\n' "$n" "$n"; exit 1 ;;
	sleep) printf '{"run":"r%s","thread":"t1","kind":"start"}\n' "$n"; echo $$ > "$dir/started"; exec /bin/sleep 30 ;;
	approval) printf '{"run":"r%s","thread":"t1","kind":"start"}\n{"run":"r%s","thread":"t1","kind":"approval","text":"0123456789abcdef0123456789abcdef"}\n' "$n" "$n"; : > "$dir/started"; exec /bin/sleep 30 ;;
	esac
	printf '{"run":"r%s","thread":"t1","kind":"start","model":"m1"}\n' "$n"
	printf '{"run":"r%s","thread":"t1","kind":"delta","text":"Hello "}\n' "$n"
	printf '{"run":"r%s","thread":"t1","kind":"delta","text":"there"}\n' "$n"
	printf '{"run":"r%s","thread":"t1","kind":"done","text":"Hello there","model":"m1","provider":"p1","modelName":"Model One","providerName":"Provider One","tokens":7}\n' "$n"
	exit 0 ;;
"helper status") printf '{"on":true,"ready":false,"why":"The Gate is off","fix":"Turn on the Gate","fixAction":"gate.on","model":"Auto"}\n' ;;
"helper actions") printf '{"actions":[{"id":"explain","title":"Explain","mode":"read","kind":"builtin"}]}\n' ;;
"helper models") printf '[{"id":"","name":"Auto","group":"auto"}]\n' ;;
"helper continue") printf '{"chat":"c9"}\n' ;;
"helper keep") cat > "$dir/keep"; printf '{"id":"x1"}\n' ;;
"helper speak")
	cat > "$dir/speak"
	if [ "$mode" = sleep ]; then printf '{"run":"s1","kind":"start","voice":"piper:en"}\n'; : > "$dir/started"; exec /bin/sleep 30; fi
	printf '{"run":"s1","kind":"start","voice":"piper:en"}\n{"run":"s1","kind":"sentence","index":1,"start":6,"end":11}\n{"run":"s1","kind":"done"}\n' ;;
*) echo "ryoni: unknown $*" >&2; exit 1 ;;
esac
`

func newOniHelperFake(t *testing.T) *oniHelperFake {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ryoni"), []byte(oniHelperFakeScript), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return &oniHelperFake{dir: dir}
}

func (f *oniHelperFake) mode(t *testing.T, mode string) {
	t.Helper()
	_ = os.Remove(filepath.Join(f.dir, "started"))
	if err := os.WriteFile(filepath.Join(f.dir, "mode"), []byte(mode), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *oniHelperFake) calls() string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	return string(b)
}

func (f *oniHelperFake) input(t *testing.T, n int) oniHelperRunArgs {
	t.Helper()
	var args oniHelperRunArgs
	path := filepath.Join(f.dir, "input-"+string(rune('0'+n)))
	busWaitFor(t, "run input "+path, func() bool {
		b, err := os.ReadFile(path)
		return err == nil && json.Unmarshal(b, &args) == nil
	})
	return args
}

// newOniHelperTest is a daemon with Oni and the helper on, the selection
// readers and the pointer replaced.
func newOniHelperTest(t *testing.T, helperOn bool, fake ...*oniHelperFake) (*daemon, *oniHelper) {
	t.Helper()
	if len(fake) == 0 {
		fake = []*oniHelperFake{newOniHelperFake(t)}
	}
	if path, err := exec.LookPath("ryoni"); err != nil || path != filepath.Join(fake[0].dir, "ryoni") {
		t.Fatalf("PATH did not find the fixture ryoni: %q, %v", path, err)
	}
	h := &oniHelper{
		now:         time.Now,
		locate:      func() (oniHelperAnchor, float64, bool) { return oniHelperAnchor{}, 0, false },
		scaleOf:     func(string) float64 { return 1 },
		focused:     func() oniHelperWindow { return oniHelperWindow{App: "org.example.Editor", Pid: 4242, Output: "DP-1"} },
		readContext: func() (oniContext, error) { return oniContext{}, errOniContextUnavailable },
		readText:    func(bool) (string, error) { return "", errors.New("Copy some text, then open Oni") },
		replace:     func(*oniReplaceTarget, string) error { return errOniReplaceUnavailable },
		copyText:    func(string) error { return nil },
		peerAllowed: func(int) bool { return true },
		hostOwns:    func(int, int) bool { return true },
	}
	d := &daemon{oniHelper: h, engine: scriptEngine{}}
	d.init(filepath.Join(t.TempDir(), "settings.json"))
	if err := d.settings.patch("oni", json.RawMessage(`{"on":true,"helper":{"on":`+map[bool]string{true: "true", false: "false"}[helperOn]+`}}`)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.configure(false, nil)
		h.bg.Wait()
	})
	return d, h
}

func oniHelperTopicFrame(t *testing.T, h *oniHelper) oniHelperFrame {
	t.Helper()
	h.topic.mu.Lock()
	body := append([]byte(nil), h.topic.last...)
	h.topic.mu.Unlock()
	var f oniHelperFrame
	if err := json.Unmarshal(body, &f); err != nil {
		t.Fatalf("frame %s: %v", body, err)
	}
	return f
}

func oniHelperWaitFrame(t *testing.T, h *oniHelper, what string, cond func(oniHelperFrame) bool) oniHelperFrame {
	t.Helper()
	var f oniHelperFrame
	busWaitFor(t, what, func() bool { f = oniHelperTopicFrame(t, h); return cond(f) })
	return f
}

func oniHelperCall(t *testing.T, d *daemon, method, args string) (any, error) {
	t.Helper()
	handler := d.calls["oni.helper."+method]
	if handler == nil {
		t.Fatalf("oni.helper.%s is not registered", method)
	}
	return handler(json.RawMessage(args))
}

func TestOniHelperUsesFakeRyoni(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	newOniHelperTest(t, true)
	path, err := exec.LookPath("ryoni")
	if err != nil {
		t.Fatalf("fixture ryoni is missing from PATH: %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != oniHelperFakeScript {
		t.Fatal("PATH did not find the fixture ryoni")
	}
}

func TestOniHelperOffDoesNothing(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, false, fake)
	for _, method := range []string{"toggle", "open", "summon", "pointer", "dismiss", "run", "followup", "regenerate", "cancel", "page",
		"keep", "saveAction", "removeAction", "pin", "setLanguage", "speak", "speakStop", "voices", "replace", "insert",
		"undo", "copy", "disable", "refresh"} {
		if _, err := oniHelperCall(t, d, method, `{"action":"explain","prompt":"x","text":"x"}`); !errors.Is(err, errOniHelperOff) {
			t.Fatalf("%s ran while Oni Helper is off: %v", method, err)
		}
	}
	reply, err := d.browserCall(77, json.RawMessage(`{"host":"firefox-77","msg":{"type":"selection","text":"x"}}`))
	if body, _ := json.Marshal(reply); err != nil || string(body) != `{"off":true}` {
		t.Fatalf("browser while off: %s %v", body, err)
	}
	h.topic.mu.Lock()
	last := string(h.topic.last)
	h.topic.mu.Unlock()
	if last != `{"on":false}` {
		t.Fatalf("off frame: %s", last)
	}
	if calls := fake.calls(); calls != "" {
		t.Fatalf("ryoni ran while off: %q", calls)
	}
}

func TestOniHelperSwitchOffStopsRun(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "some text", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	fake.mode(t, "sleep")
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); err != nil {
		t.Fatal(err)
	}
	busWaitFor(t, "run started", func() bool { _, err := os.Stat(filepath.Join(fake.dir, "started")); return err == nil })
	if err := d.settings.patch("oni.helper.on", json.RawMessage(`false`)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(fake.dir, "started"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	if pid <= 0 {
		t.Fatalf("run pid %q", raw)
	}
	busWaitFor(t, "run process stopped", func() bool { return !pidAlive(pid) })
	if f := oniHelperTopicFrame(t, h); f.On || len(f.Pages) != 0 {
		t.Fatalf("frame after off: %+v", f)
	}
	if _, err := oniHelperCall(t, d, "toggle", `{}`); !errors.Is(err, errOniHelperOff) {
		t.Fatalf("toggle after off: %v", err)
	}
}

func TestShortcutOpensInOnePressAndClosesWithoutRecapture(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "selection"}, nil }
	if _, err := oniHelperCall(t, d, "toggle", `{}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "composer" || !f.Keyboard || f.Selection.Text != "selection" {
		t.Fatalf("unexpected surface: %+v", f)
	}
	h.readContext = func() (oniContext, error) { t.Fatal("read selection on close"); return oniContext{}, nil }
	if _, err := oniHelperCall(t, d, "toggle", `{}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" || f.Selection.Text != "" {
		t.Fatal("still open")
	}
}

func TestOniHelperOpenReadsSelectionInOrder(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	target := &oniReplaceTarget{original: "hello world", start: 6, end: 11, selected: true}
	h.readContext = func() (oniContext, error) {
		return oniContext{Text: "world", Source: "selection", target: target}, nil
	}
	h.locate = func() (oniHelperAnchor, float64, bool) {
		return oniHelperAnchor{Output: "DP-2", X: 30, Y: 40, Kind: "pointer"}, 1, true
	}
	if _, err := oniHelperCall(t, d, "open", `{}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	if f.Surface != "pill" || f.Selection.Source != "atspi" || f.Selection.Mode != "write" || !f.Selection.Replace || f.Selection.Text != "world" ||
		f.Selection.App != "org.example.Editor" || f.Anchor != (oniHelperAnchor{Output: "DP-2", X: 30, Y: 40, Kind: "pointer"}) {
		t.Fatalf("AT-SPI open: %+v", f)
	}

	// Nothing through AT-SPI: the PRIMARY selection, read only.
	h.readContext = func() (oniContext, error) { return oniContext{}, errOniContextUnavailable }
	h.readText = func(primary bool) (string, error) {
		if primary {
			return "highlighted", nil
		}
		return "copied", nil
	}
	if _, err := oniHelperCall(t, d, "open", `{}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperTopicFrame(t, h)
	if f.Surface != "pill" || f.Selection.Source != "primary" || f.Selection.Replace || f.Selection.Text != "highlighted" || f.Seq != 2 {
		t.Fatalf("PRIMARY open: %+v", f)
	}

	// Nothing selected anywhere: the composer, with the copied text as a chip.
	h.readText = func(primary bool) (string, error) {
		if primary {
			return "", errors.New("Copy some text, then open Oni")
		}
		return strings.Repeat("é", 3000), nil
	}
	if _, err := oniHelperCall(t, d, "open", `{}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperTopicFrame(t, h)
	if f.Surface != "composer" || f.Selection.Text != "" || len(f.Copied) > oniHelperCopiedMax || !strings.HasPrefix(f.Copied, "éé") {
		t.Fatalf("composer open: surface %s, copied %d bytes", f.Surface, len(f.Copied))
	}

	// A protected field is refused, never read through PRIMARY instead.
	h.readContext = func() (oniContext, error) { return oniContext{}, errOniProtectedField }
	if _, err := oniHelperCall(t, d, "open", `{}`); !errors.Is(err, errOniProtectedField) {
		t.Fatalf("protected field: %v", err)
	}
}

func TestClipboardOfferWithPasswordHintIsNotRead(t *testing.T) {
	for _, hint := range []bool{true, false} {
		t.Run(map[bool]string{true: "marked offer", false: "ordinary text"}[hint], func(t *testing.T) {
			newOniHelperFake(t)
			_, h := newOniHelperTest(t, true)
			bin := t.TempDir()
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			mime := "text/plain"
			if hint {
				mime += `\nx-kde-passwordManagerHint`
			}
			read := filepath.Join(bin, "read")
			t.Setenv("ONI_TEST_PASTE_READ", read)
			script := "#!/bin/sh\nif [ \"$1\" = --list-types ]; then printf '" + mime + "\\n'; else touch \"$ONI_TEST_PASTE_READ\"; printf 'sample clipboard text'; fi\n"
			if err := os.WriteFile(filepath.Join(bin, "wl-paste"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			h.readText = oniReadSelection
			if err := h.present(h.epoch, oniHelperSelection{}, nil, oniHelperAnchor{}, true); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(read); hint != errors.Is(err, os.ErrNotExist) {
				t.Fatal("clipboard was read despite the hint, or ordinary text was not read")
			}
			if hint && h.copied != "" || !hint && h.copied != "sample clipboard text" {
				t.Fatal("clipboard hint did not control whether the composer offered clipboard text")
			}
		})
	}
}

func TestClipboardDropsTextWhenOfferChanges(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
marker="${0}.read"
if [ "$1" = --list-types ]; then
  printf 'text/plain\n'
  if [ -f "$marker" ]; then printf 'x-kde-passwordManagerHint\n'; fi
else
  touch "$marker"
  printf 'sample clipboard text'
fi
`
	if err := os.WriteFile(filepath.Join(bin, "wl-paste"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if text, err := oniReadSelection(false); err == nil || text != "" {
		t.Fatal("clipboard text survived a changed offer")
	}
}

func TestOniHelperDisabledAppRefuses(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	if err := d.settings.patch("oni.helper.disabledApps", json.RawMessage(`["org.example.Editor"]`)); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "open", `{}`); !errors.Is(err, errOniHelperAppOff) {
		t.Fatalf("disabled app: %v", err)
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" {
		t.Fatalf("surface %s", f.Surface)
	}
}

func TestBrowserPageContextIsExplicit(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	show := func() uint64 {
		t.Helper()
		if _, err := oniHelperBrowser(t, d, 77, `{"host":"firefox-77","msg":{"type":"selection","tab":5,"text":"sample","url":"https://example.org/page","title":"Example title"}}`); err != nil {
			t.Fatal(err)
		}
		return oniHelperTopicFrame(t, h).Seq
	}
	seq := show()
	if _, err := h.startRun(oniHelperRunRequest{Prompt: "sample", PageSeq: seq + 1}); err == nil {
		t.Fatal("a stale Page chip was accepted")
	}
	if _, err := h.startRun(oniHelperRunRequest{Prompt: "sample"}); err != nil {
		t.Fatal(err)
	}
	done := func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "done" }
	oniHelperWaitFrame(t, h, "host-only answer", done)
	if ctx := fake.input(t, 0).Context; ctx.Host != "example.org" || ctx.Page || ctx.URL != "" || ctx.Title != "" {
		t.Fatalf("unexpected default context: %+v", ctx)
	}
	h.dismiss()
	if _, err := h.startRun(oniHelperRunRequest{Prompt: "sample", PageSeq: show()}); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "Page answer", done)
	if ctx := fake.input(t, 1).Context; !ctx.Page || ctx.URL != "https://example.org/page" || ctx.Title != "Example title" {
		t.Fatalf("unexpected Page context: %+v", ctx)
	}
}

func TestOniHelperRunStreamsAnswer(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "Bonjour", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"translate","title":"Translate","language":"English"}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperWaitFrame(t, h, "answer done", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "done" })
	page := f.Pages[0]
	if page.Text != "Hello there" || page.Model != "m1" || page.Provider != "p1" || page.Tokens != 7 || page.Run != "r0" ||
		page.Title != "Translate" || f.Thread != "t1" || f.Surface != "window" {
		t.Fatalf("page: %+v (thread %q, surface %s)", page, f.Thread, f.Surface)
	}
	args := fake.input(t, 0)
	if args.Action != "translate" || args.Text != "Bonjour" || args.Language != "English" || args.Context.Source != "atspi" ||
		args.Context.Mode != "read" || args.Context.App != "" || args.Context.Title != "" || args.Thread != "" {
		t.Fatalf("run input: %+v", args)
	}

	// A follow-up and a regenerate are new pages in the same thread.
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"And in German?"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "follow-up done", func(f oniHelperFrame) bool { return len(f.Pages) == 2 && f.Pages[1].State == "done" })
	if args := fake.input(t, 1); args.Thread != "t1" || args.Prompt != "And in German?" || args.Regenerate || args.Text != "" {
		t.Fatalf("follow-up input: %+v", args)
	}
	if _, err := oniHelperCall(t, d, "regenerate", `{"model":"p1/big"}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperWaitFrame(t, h, "regenerate done", func(f oniHelperFrame) bool { return len(f.Pages) == 3 && f.Pages[2].State == "done" })
	if args := fake.input(t, 2); args.Thread != "t1" || !args.Regenerate || args.Prompt != "And in German?" || args.Model != "p1/big" {
		t.Fatalf("regenerate input: %+v", args)
	}
	if f.Page != 2 {
		t.Fatalf("shown page %d", f.Page)
	}
	// A follow-up on a chevron pick stays on that model; the shared one is untouched.
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"And in Dutch?"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "follow-up on pick done", func(f oniHelperFrame) bool { return len(f.Pages) == 4 && f.Pages[3].State == "done" })
	if args := fake.input(t, 3); args.Model != "p1/big" || args.Regenerate {
		t.Fatalf("follow-up after a chevron pick: %+v", args)
	}
	if _, err := oniHelperCall(t, d, "page", `{"index":0}`); err != nil || oniHelperTopicFrame(t, h).Page != 0 {
		t.Fatalf("pager: %v", err)
	}

}

// After "answer again on another model" the talk goes on with that model and the box names it,
// until another is chosen there. The saved choice is not touched.
func TestOniHelperBoxNamesThePick(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "Bonjour", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	pages, sent := 0, 0
	call := func(method, args string) oniHelperRunArgs {
		t.Helper()
		if _, err := oniHelperCall(t, d, method, args); err != nil {
			t.Fatal(err)
		}
		pages++
		oniHelperWaitFrame(t, h, method, func(f oniHelperFrame) bool { return len(f.Pages) == pages && f.Pages[pages-1].State == "done" })
		sent++
		return fake.input(t, sent-1)
	}
	call("run", `{"action":"translate","title":"Translate","language":"English"}`)
	h.bg.Wait()
	h.mu.Lock()
	h.frame.Models = json.RawMessage(`[{"id":"pi/local/b","name":"B"},{"id":"p1/big","name":"Big"}]`)
	saved := h.frame.Model
	h.mu.Unlock()
	// the box names the pick before anything is typed
	call("regenerate", `{"model":"p1/big"}`)
	if f := oniHelperTopicFrame(t, h); f.Pick != "p1/big" || f.Model != saved {
		t.Fatalf("after a pick the box names %q, the saved model is %q", f.Pick, f.Model)
	}
	for _, args := range []string{`{"prompt":"In Dutch?","shown":"p1/big"}`, `{"prompt":"In Danish?","shown":"p1/big"}`, `{"prompt":"In Norse?","shown":"p1/big","edit":true}`} {
		if got := call("followup", args); got.Model != "p1/big" {
			t.Errorf("%s went to %q", args, got.Model)
		}
	}
	if got := call("regenerate", `{"shown":"p1/big"}`); got.Model != "p1/big" {
		t.Errorf("Regenerate went to %q", got.Model)
	}
	// a window that still names the saved model is told, and nothing is sent
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"In Finnish?","shown":"`+saved+`"}`); err == nil || err.Error() != "The model is now Big. Ask again to use it." {
		t.Errorf("a question under another name: %v", err)
	}
	// a choice in the box wins, also over a pick made again
	for _, args := range []string{`{"prompt":"In Basque?","shown":"pi/local/b"}`, `{"prompt":"In Breton?","shown":"pi/local/b","edit":true}`} {
		if _, err := oniHelperCall(t, d, "setTarget", `{"harness":"pi","provider":"local","model":"b"}`); err != nil {
			t.Fatal(err)
		}
		if f := oniHelperTopicFrame(t, h); f.Pick != "" || f.Model != "pi/local/b" {
			t.Fatalf("after a choice the box names %q, %q", f.Pick, f.Model)
		}
		if got := call("followup", args); got.Model != "pi/local/b" {
			t.Errorf("%s went to %q", args, got.Model)
		}
		call("regenerate", `{"model":"p1/big"}`)
	}
	// the next bubble starts on the saved model
	h.dismiss()
	if f := oniHelperTopicFrame(t, h); f.Pick != "" || f.Model != "pi/local/b" {
		t.Errorf("after closing the box names %q, %q", f.Pick, f.Model)
	}
}

func askHub(t *testing.T, f askFake, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, "ryoku-hub"), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// Choosing the usual model again only ends a pick. Saved, a ready model that merely stood in for
// Ember would keep its place once there is a plan.
func TestOniHelperBackFromAPickSavesNothing(t *testing.T) {
	const models = `[{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","default":true,"why":""},{"harness":"ryoni","provider":"ember","model":"ember","name":"Ryoku Ember"},{"harness":"pi","provider":"acme","model":"big","name":"Big"},{"harness":"pi","provider":"acme","model":"small","name":"Small"}]`
	start := func(t *testing.T, saved, hub string) (*daemon, *oniHelper, askFake) {
		d, h, fake := newAskTest(t)
		fake.set(t, "models", models)
		fake.set(t, "mode", "words")
		askHub(t, fake, hub)
		if saved != "" {
			if err := d.settings.patch("oni.helper.target", json.RawMessage(saved)); err != nil {
				t.Fatal(err)
			}
		}
		h.reloadMenu(h.epoch)
		return d, h, fake
	}
	call := func(t *testing.T, d *daemon, h *oniHelper, method, args string) {
		t.Helper()
		if _, err := oniHelperCall(t, d, method, args); err != nil {
			t.Fatal(method, err)
		}
		if method == "run" || method == "regenerate" || method == "followup" {
			oniHelperWaitFrame(t, h, method, func(f oniHelperFrame) bool { return askPage(f).State == "done" })
		}
	}
	t.Run("the model standing in, then a plan", func(t *testing.T) {
		d, h, fake := start(t, "", `echo '{"connected":true,"reason":"not_entitled"}'`)
		call(t, d, h, "run", `{"action":"ask","prompt":"What is this?"}`)
		call(t, d, h, "regenerate", `{"model":"pi/acme/big"}`)
		call(t, d, h, "setTarget", `{"harness":"ryoni","provider":"pool","model":"auto"}`)
		if f := oniHelperTopicFrame(t, h); f.Pick != "" || f.Status.Instead == nil || f.Status.Instead.ID != "ryoni/pool/auto" {
			t.Fatalf("back from the pick the box names %q, %+v", f.Pick, f.Status.Instead)
		}
		call(t, d, h, "followup", `{"prompt":"and this?","shown":"ryoni/pool/auto"}`)
		if saved := d.settings.read("oni.helper.target"); saved != nil {
			t.Errorf("going back was saved: %v", saved)
		}
		askHub(t, fake, `echo '{"connected":true,"active":true}'`)
		h.reloadMenu(h.epoch)
		if f := oniHelperTopicFrame(t, h); f.Status.Instead != nil || f.Model != "ryoni/ember/ember" {
			t.Errorf("with a plan the box names %q, %+v", f.Model, f.Status.Instead)
		}
		// the same for Ember itself, which nobody chose either
		call(t, d, h, "regenerate", `{"model":"pi/acme/big"}`)
		call(t, d, h, "setTarget", `{"harness":"ryoni","provider":"ember","model":"ember"}`)
		if saved := d.settings.read("oni.helper.target"); saved != nil {
			t.Errorf("going back to Ember was saved: %v", saved)
		}
	})
	t.Run("an app's bubble learns the name", func(t *testing.T) {
		d, h, _ := start(t, "", `echo '{"connected":true,"reason":"not_entitled"}'`)
		call(t, d, h, "ask", `{"app":"settings","context":{}}`)
		h.reloadMenu(h.epoch)
		call(t, d, h, "run", `{"action":"ask","prompt":"make it bigger","shown":"ryoni/pool/auto"}`)
		call(t, d, h, "regenerate", `{"model":"pi/acme/big"}`)
		if _, err := oniHelperCall(t, d, "followup", `{"prompt":"bigger still","shown":"ryoni/pool/auto"}`); err == nil {
			t.Fatal("a question went to a model the bubble had not named")
		}
		call(t, d, h, "setTarget", `{"harness":"ryoni","provider":"pool","model":"auto"}`)
		call(t, d, h, "followup", `{"prompt":"bigger still","shown":"ryoni/pool/auto"}`)
	})
	t.Run("the saved model", func(t *testing.T) {
		d, h, _ := start(t, `{"harness":"pi","provider":"acme","model":"small"}`, `echo '{"connected":true,"active":true}'`)
		read := func() string {
			raw, err := os.ReadFile(d.settings.path)
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}
		before := read()
		call(t, d, h, "run", `{"action":"ask","prompt":"What is this?"}`)
		call(t, d, h, "regenerate", `{"model":"pi/acme/big"}`)
		call(t, d, h, "setTarget", `{"harness":"pi","provider":"acme","model":"small"}`)
		if f := oniHelperTopicFrame(t, h); f.Pick != "" || f.Model != "pi/acme/small" {
			t.Errorf("the box names %q, %q", f.Pick, f.Model)
		}
		if after := read(); after != before {
			t.Errorf("the settings file changed:\n%s\n%s", before, after)
		}
	})
}

// A translation asked again in another language is another page of the same
// turn: the selection again, in a new thread, titled by the language.
func TestOniHelperTranslateAgainInAnotherLanguage(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "Bonjour", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"translate","title":"Translate to Italian","language":"Italian"}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperWaitFrame(t, h, "first done", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "done" })
	if f.Pages[0].Language != "Italian" || f.Pages[0].Title != "Translate to Italian" {
		t.Fatalf("first page: %+v", f.Pages[0])
	}
	if _, err := oniHelperCall(t, d, "regenerate", `{"language":"Japanese","title":"Translate to Japanese"}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperWaitFrame(t, h, "second done", func(f oniHelperFrame) bool { return len(f.Pages) == 2 && f.Pages[1].State == "done" })
	p := f.Pages[1]
	if p.Turn != 0 || p.Language != "Japanese" || p.Title != "Translate to Japanese" || f.Page != 1 || f.Pages[0].Language != "Italian" {
		t.Fatalf("second page: %+v (shown %d)", p, f.Page)
	}
	if a := fake.input(t, 1); a.Action != "translate" || a.Text != "Bonjour" || a.Language != "Japanese" || a.Thread != "" || a.Regenerate {
		t.Fatalf("second input: %+v", a)
	}
	// a plain Regenerate of it stays in that language, so the chip stays
	if _, err := oniHelperCall(t, d, "regenerate", `{}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperWaitFrame(t, h, "regenerate done", func(f oniHelperFrame) bool { return len(f.Pages) == 3 && f.Pages[2].State == "done" })
	if p := f.Pages[2]; p.Language != "Japanese" || p.Title != "Translate to Japanese" || p.Turn != 0 {
		t.Fatalf("regenerated page: %+v", p)
	}
	// only a translation's first answer has a language to change
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"Why?"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "follow-up done", func(f oniHelperFrame) bool { return len(f.Pages) == 4 && f.Pages[3].State == "done" })
	if _, err := oniHelperCall(t, d, "regenerate", `{"language":"German"}`); err == nil {
		t.Fatal("a follow-up changed its language")
	}
}

// A first answer refused before Ryoni kept a thread (a model that cannot
// answer) is asked again on Retry, on another model, or in another
// language: the selection again, as the next page of the same turn.
func TestOniHelperRetryFirstAnswerWithoutThread(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "Bonjour", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	fake.mode(t, "fail")
	if _, err := oniHelperCall(t, d, "run", `{"action":"translate","title":"Translate to Italian","language":"Italian"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "refused", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "error" })
	fake.mode(t, "")
	if _, err := oniHelperCall(t, d, "regenerate", `{"model":"m2"}`); err != nil {
		t.Fatalf("retry on another model: %v", err)
	}
	f := oniHelperWaitFrame(t, h, "retried", func(f oniHelperFrame) bool { return len(f.Pages) == 2 && f.Pages[1].State == "done" })
	if p := f.Pages[1]; p.Turn != 0 || p.Language != "Italian" || p.Title != "Translate to Italian" {
		t.Fatalf("retried page: %+v", p)
	}
	if a := fake.input(t, 1); a.Text != "Bonjour" || a.Language != "Italian" || a.Model != "m2" || a.Thread != "" || a.Regenerate {
		t.Fatalf("retry input: %+v", a)
	}
	fake.mode(t, "fail")
	if _, err := oniHelperCall(t, d, "regenerate", `{"language":"German","title":"Translate to German"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "refused again", func(f oniHelperFrame) bool { return len(f.Pages) == 3 && f.Pages[2].State == "error" })
	fake.mode(t, "")
	if _, err := oniHelperCall(t, d, "regenerate", `{"language":"Spanish","title":"Translate to Spanish"}`); err != nil {
		t.Fatalf("another language after a refusal: %v", err)
	}
	f = oniHelperWaitFrame(t, h, "spanish", func(f oniHelperFrame) bool { return len(f.Pages) == 4 && f.Pages[3].State == "done" })
	if p := f.Pages[3]; p.Language != "Spanish" || p.Turn != 0 {
		t.Fatalf("spanish page: %+v", p)
	}
}

// The window is a thread: a follow-up is the next turn, a regenerate and an
// edited question are other answers to the last turn, and an edit of the
// first question asks it again on the same selection.
func TestOniHelperThreadTurnsAndEdit(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "Bonjour", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	done := func(n int) oniHelperFrame {
		t.Helper()
		return oniHelperWaitFrame(t, h, "page done", func(f oniHelperFrame) bool { return len(f.Pages) == n && f.Pages[n-1].State == "done" })
	}
	step := func(method, args string) {
		t.Helper()
		if _, err := oniHelperCall(t, d, method, args); err != nil {
			t.Fatalf("%s %s: %v", method, args, err)
		}
	}
	step("run", `{"action":"ask","prompt":"Why?"}`)
	f := done(1)
	if p := f.Pages[0]; p.Turn != 0 || p.ModelName != "Model One" || p.ProviderName != "Provider One" || p.Model != "m1" {
		t.Fatalf("first page: %+v", p)
	}
	step("followup", `{"prompt":"And then?"}`)
	done(2)
	step("regenerate", `{"model":"p1/big"}`)
	done(3)
	step("followup", `{"prompt":"And after that?","edit":true}`)
	f = done(4)
	if turns := [4]int{f.Pages[0].Turn, f.Pages[1].Turn, f.Pages[2].Turn, f.Pages[3].Turn}; turns != [4]int{0, 1, 1, 1} {
		t.Fatalf("turns %v", turns)
	}
	if a := fake.input(t, 2); !a.Regenerate || a.Prompt != "And then?" || a.Edit {
		t.Fatalf("regenerate input: %+v", a)
	}
	if a := fake.input(t, 3); !a.Edit || a.Regenerate || a.Prompt != "And after that?" || a.Thread != "t1" || f.Pages[3].Prompt != "And after that?" {
		t.Fatalf("edit input: %+v", a)
	}

	// The first question edited: asked again on the selection, a new thread,
	// the first answer kept beside it.
	step("run", `{"action":"ask","prompt":"First?"}`)
	done(1)
	step("followup", `{"prompt":"First, in other words?","edit":true}`)
	f = done(2)
	if a := fake.input(t, 5); a.Edit || a.Thread != "" || a.Text != "Bonjour" || a.Action != "ask" || a.Prompt != "First, in other words?" {
		t.Fatalf("first edit input: %+v", a)
	}
	if f.Pages[1].Turn != 0 || f.Thread != "t1" {
		t.Fatalf("first edit page: %+v", f.Pages[1])
	}

	// An action has no typed question to edit.
	step("run", `{"action":"explain"}`)
	done(1)
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"x","edit":true}`); err == nil {
		t.Fatal("an action's turn was edited")
	}

	// A quiet copy leaves the notice alone; a plain one says Copied.
	step("copy", `{"text":"sudo pacman -Syu","quiet":true}`)
	if n := oniHelperTopicFrame(t, h).Notice; n != "" {
		t.Fatalf("quiet copy noticed %q", n)
	}
	step("copy", `{}`)
	if n := oniHelperTopicFrame(t, h).Notice; n != "Copied" {
		t.Fatalf("copy notice %q", n)
	}
}

func TestOniHelperRunFailures(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "text", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}

	fake.mode(t, "fail")
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperWaitFrame(t, h, "failed page with its fix", func(f oniHelperFrame) bool {
		return len(f.Pages) == 1 && f.Pages[0].State == "error" && f.Pages[0].FixAction != ""
	})
	if f.Pages[0].Error != "The Gate is off. Turn it on in Ryoni." || f.Pages[0].FixAction != "gate.on" || f.Status.Why != "The Gate is off" {
		t.Fatalf("failed page: %+v status %+v", f.Pages[0], f.Status)
	}

	fake.mode(t, "error")
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperWaitFrame(t, h, "error event", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "error" })
	if f.Pages[0].Error != "No model can answer now" || f.Pages[0].Code != "no_model" {
		t.Fatalf("error page: %+v", f.Pages[0])
	}

	fake.mode(t, "cancel")
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "exit 3 reads as cancelled", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "cancelled" })

	fake.mode(t, "sleep")
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); err != nil {
		t.Fatal(err)
	}
	busWaitFor(t, "run started", func() bool { _, err := os.Stat(filepath.Join(fake.dir, "started")); return err == nil })
	if _, err := oniHelperCall(t, d, "cancel", `{}`); err != nil {
		t.Fatal(err)
	}
	f = oniHelperTopicFrame(t, h)
	if f.Pages[0].State != "cancelled" {
		t.Fatalf("cancelled page: %+v", f.Pages[0])
	}
	if _, err := oniHelperCall(t, d, "copy", `{}`); !errors.Is(err, errOniHelperNoAnswer) {
		t.Fatalf("copy of a cancelled page: %v", err)
	}
}

func TestOniHelperRunNeedsText(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); !errors.Is(err, errOniHelperNoText) {
		t.Fatalf("empty run: %v", err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain","context":["camera"]}`); err == nil {
		t.Fatal("unknown context accepted")
	}
	h.mu.Lock()
	h.captureScreen = func(output string) (string, error) {
		if output != "DP-1" {
			return "", errors.New("wrong output " + output)
		}
		return "cGljdHVyZQ==", nil
	}
	h.mu.Unlock()
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"What is on screen?","context":["screen"]}`); err != nil {
		t.Fatalf("screen chip: %v", err)
	}
}

func TestOniHelperScreenChipSendsPicture(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.captureScreen = func(string) (string, error) { return "cGljdHVyZQ==", nil }
	h.readText = func(primary bool) (string, error) {
		if primary {
			return "", errors.New("none")
		}
		return "copied words", nil
	}
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"Explain","context":["screen"],"copied":true}`); err != nil {
		t.Fatal(err)
	}
	args := fake.input(t, 0)
	if args.Action != "ask" || args.Text != "copied words" || len(args.Images) != 1 || args.Images[0].Data != "cGljdHVyZQ==" || args.Images[0].Mime != "image/png" {
		t.Fatalf("screen run: %+v", args)
	}
}

func TestOniHelperAtspiReplaceAndUndo(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	// Browser opt-out must not disable editing in unrelated native apps.
	if _, err := d.settings.preferences(json.RawMessage(`{"browser":false}`)); err != nil {
		t.Fatal(err)
	}
	target := &oniReplaceTarget{original: "hello world", start: 6, end: 11, selected: true, window: "w1", pid: 4242}
	h.readContext = func() (oniContext, error) { return oniContext{Text: "world", Source: "selection", target: target}, nil }
	type write struct {
		target oniReplaceTarget
		text   string
	}
	var mu sync.Mutex
	var writes []write
	h.replace = func(t *oniReplaceTarget, text string) error {
		mu.Lock()
		defer mu.Unlock()
		writes = append(writes, write{*t, text})
		return nil
	}
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "replace", `{}`); !errors.Is(err, errOniHelperNoAnswer) {
		t.Fatalf("replace before an answer: %v", err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"improve"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "answer", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "done" })
	if _, err := oniHelperCall(t, d, "replace", `{}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	if !f.Undo || f.Notice != "Replaced" {
		t.Fatalf("after replace: undo %t notice %q", f.Undo, f.Notice)
	}
	if _, err := oniHelperCall(t, d, "replace", `{}`); !errors.Is(err, errOniReplaceUnavailable) {
		t.Fatalf("second replace on a used target: %v", err)
	}
	if _, err := oniHelperCall(t, d, "undo", `{}`); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(writes) != 2 || writes[0].text != "Hello there" || writes[0].target.original != "hello world" {
		t.Fatalf("writes: %+v", writes)
	}
	undo := writes[1]
	if undo.text != "hello world" || undo.target.original != "hello Hello there" || undo.target.selected ||
		undo.target.start != 0 || undo.target.end != int32(len([]rune("hello Hello there"))) || undo.target.pid != 4242 || undo.target.window != "w1" {
		t.Fatalf("undo write: %+v", undo)
	}
	if f := oniHelperTopicFrame(t, h); f.Undo || f.Notice != "Restored" {
		t.Fatalf("after undo: %+v", f)
	}
}

func TestOniHelperPrimarySelectionCannotReplace(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	h.readText = func(primary bool) (string, error) { return "highlighted", nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "replace", `{"text":"new"}`); !errors.Is(err, errOniReplaceUnavailable) {
		t.Fatalf("replace into PRIMARY: %v", err)
	}
	var copied string
	h.mu.Lock()
	h.copyText = func(text string) error { copied = text; return nil }
	h.mu.Unlock()
	if _, err := oniHelperCall(t, d, "copy", `{"text":"new"}`); err != nil || copied != "new" {
		t.Fatalf("copy: %v %q", err, copied)
	}
	seq := oniHelperTopicFrame(t, h).NoticeSeq
	if _, err := oniHelperCall(t, d, "copy", `{"text":"new"}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Notice != "Copied" || f.NoticeSeq != seq+1 {
		t.Fatalf("second copy: %q %d (was %d)", f.Notice, f.NoticeSeq, seq)
	}
}

func TestOniHelperSpeakRelaysReading(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	if _, err := oniHelperCall(t, d, "speak", `{}`); !errors.Is(err, errOniHelperNoAnswer) {
		t.Fatalf("speak without text: %v", err)
	}
	if _, err := oniHelperCall(t, d, "speak", `{"text":"Hello world","speed":1.5}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperWaitFrame(t, h, "reading done", func(f oniHelperFrame) bool { return f.Speak.State == "done" })
	if f.Speak.Run != "s1" || f.Speak.Index != 1 || f.Speak.Start != 6 || f.Speak.End != 11 || f.Speak.Voice != "piper:en" || f.Speak.Speed != 1.5 {
		t.Fatalf("speak: %+v", f.Speak)
	}
	var sent struct {
		Text  string  `json:"text"`
		Speed float64 `json:"speed"`
	}
	b, _ := os.ReadFile(filepath.Join(fake.dir, "speak"))
	if json.Unmarshal(b, &sent) != nil || sent.Text != "Hello world" || sent.Speed != 1.5 {
		t.Fatalf("speak input %s", b)
	}
	fake.mode(t, "sleep")
	if _, err := oniHelperCall(t, d, "speak", `{"text":"Long text"}`); err != nil {
		t.Fatal(err)
	}
	busWaitFor(t, "reading started", func() bool { _, err := os.Stat(filepath.Join(fake.dir, "started")); return err == nil })
	if _, err := oniHelperCall(t, d, "speakStop", `{}`); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Speak.State != "done" {
		t.Fatalf("after stop: %+v", f.Speak)
	}
}

func TestOniHelperPinsLanguagesAndDisable(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	f := oniHelperTopicFrame(t, h)
	if strings.Join(f.Pins.Read, ",") != "translate,explain,summarize" || strings.Join(f.Pins.Write, ",") != "improve,grammar,translate" {
		t.Fatalf("default pins: %+v", f.Pins)
	}
	if _, err := oniHelperCall(t, d, "pin", `{"id":"answer","mode":"read","on":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "pin", `{"id":"translate","mode":"read","on":false}`); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(oniHelperTopicFrame(t, h).Pins.Read, ","); got != "explain,summarize,answer" {
		t.Fatalf("pins after edit: %s", got)
	}
	if err := d.settings.patch("oni.helper.pins.write", json.RawMessage(`["grammar"]`)); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "pin", `{"id":"grammar","mode":"write","on":false}`); err == nil {
		t.Fatal("removed the last pin")
	}
	for _, language := range []string{"German", "French", "German", "Japanese", "Korean", "Thai", "Hindi"} {
		if _, err := oniHelperCall(t, d, "setLanguage", `{"language":"`+language+`"}`); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(oniHelperTopicFrame(t, h).Languages, ","); got != "Hindi,Thai,Korean,Japanese,German" {
		t.Fatalf("languages: %s", got)
	}

	h.readContext = func() (oniContext, error) { return oniContext{Text: "x", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "disable", `{"scope":"site"}`); err == nil {
		t.Fatal("site off outside a browser")
	}
	if _, err := oniHelperCall(t, d, "disable", `{"scope":"app"}`); err != nil {
		t.Fatal(err)
	}
	if got := d.settings.stringsAt("oni.helper.disabledApps"); strings.Join(got, ",") != "org.example.Editor" {
		t.Fatalf("disabled apps: %v", got)
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" {
		t.Fatalf("surface after app off: %s", f.Surface)
	}
	if _, err := oniHelperCall(t, d, "disable", `{"scope":"everywhere"}`); err != nil {
		t.Fatal(err)
	}
	if d.settings.boolAt("oni.helper.on") || d.settings.boolAt("oni.on") != true {
		t.Fatal("everywhere did not turn only the helper off")
	}
	if _, err := oniHelperCall(t, d, "open", `{}`); !errors.Is(err, errOniHelperOff) {
		t.Fatalf("open after off everywhere: %v", err)
	}
}

func TestOniHelperKeepAndMenu(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "keep me", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	f := oniHelperWaitFrame(t, h, "menu loaded", func(f oniHelperFrame) bool {
		return strings.Contains(string(f.Actions), "explain") && strings.Contains(string(f.Models), "Auto")
	})
	if !strings.Contains(string(f.Actions), `"explain"`) || !strings.Contains(string(f.Models), `"Auto"`) || f.Status.Model != "Auto" {
		t.Fatalf("menu: %s %s %+v", f.Actions, f.Models, f.Status)
	}
	if _, err := oniHelperCall(t, d, "keep", `{}`); err != nil {
		t.Fatal(err)
	}
	var kept struct {
		Text   string `json:"text"`
		Source struct {
			App string `json:"app"`
		} `json:"source"`
	}
	b, _ := os.ReadFile(filepath.Join(fake.dir, "keep"))
	if json.Unmarshal(b, &kept) != nil || kept.Text != "keep me" || kept.Source.App != "org.example.Editor" {
		t.Fatalf("kept %s", b)
	}
	if f := oniHelperTopicFrame(t, h); f.Notice != "Excerpt saved" {
		t.Fatalf("notice %q", f.Notice)
	}
}

func TestOniHelperExtentsAnchor(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	d.wmMu.Lock()
	d.wmOutputs = []wm.Output{{Name: "DP-1", X: 1920, Y: 0, Width: 2560, Height: 1440, Scale: 1}}
	d.wmMu.Unlock()
	ext := &oniTextExtents{window: oniHelperRect{X: 10, Y: 20, W: 50, H: 15}}
	ext.screen = ext.window
	placed := oniHelperWindow{Output: "DP-1", X: 2000, Y: 100, Placed: true}
	got := h.extentsAnchor(placed, ext)
	if got.Kind != "selection" || got.Rect == nil || *got.Rect != (oniHelperRect{X: 90, Y: 120, W: 50, H: 15}) || got.X != 115 || got.Y != 135 {
		t.Fatalf("placed window: %+v %+v", got, got.Rect)
	}
	// The toolkit knows its place: screen differs from window.
	ext.screen = oniHelperRect{X: 2500, Y: 700, W: 50, H: 15}
	if got := h.extentsAnchor(oniHelperWindow{Output: "DP-1"}, ext); got.Rect == nil || got.Rect.X != 580 || got.Rect.Y != 700 {
		t.Fatalf("screen extents: %+v", got.Rect)
	}
	// Window-relative box in a window with no known place: the pointer, never a guess.
	ext.screen = ext.window
	if got := h.extentsAnchor(oniHelperWindow{Output: "DP-1"}, ext); got.Rect != nil || got.Kind != "probe" {
		t.Fatalf("unplaced window: %+v", got)
	}
}

// A model picked in the popup is saved for every surface and leaves the
// open answer alone; a change made in Ryoni's page still starts over.
func TestOniHelperSetTargetKeepsAnswer(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readContext = func() (oniContext, error) { return oniContext{Text: "Bonjour", Source: "selection"}, nil }
	if err := h.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"translate","title":"Translate","language":"English"}`); err != nil {
		t.Fatal(err)
	}
	before := oniHelperWaitFrame(t, h, "answer done", func(f oniHelperFrame) bool { return len(f.Pages) == 1 && f.Pages[0].State == "done" })
	// the menu read that opening started would replace the list below
	h.bg.Wait()
	h.mu.Lock()
	h.frame.Models = json.RawMessage(`[{"id":"pi/local/b","name":"B"},{"id":"pi/local/c","name":"C"}]`)
	h.mu.Unlock()
	statusReads := strings.Count(fake.calls(), "helper status")
	if _, err := oniHelperCall(t, d, "setTarget", `{"harness":"pi","provider":"local","model":"b"}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	if f.Surface != before.Surface || f.Thread != before.Thread || len(f.Pages) != 1 || f.Model != "pi/local/b" {
		t.Fatalf("after setTarget: surface %s thread %q pages %d model %q", f.Surface, f.Thread, len(f.Pages), f.Model)
	}
	saved, _ := os.ReadFile(d.settings.path)
	if !strings.Contains(string(saved), `"model": "b"`) || !strings.Contains(string(saved), `"harness": "pi"`) {
		t.Fatalf("settings: %s", saved)
	}
	if prefs, err := d.settings.preferences(nil); err != nil || prefs.Model != "b" || prefs.Harness != "pi" {
		t.Fatalf("Ryoni's page reads %+v, %v", prefs, err)
	}
	busWaitFor(t, "status read again for the new model", func() bool { return strings.Count(fake.calls(), "helper status") > statusReads })
	if _, err := oniHelperCall(t, d, "setTarget", `{"harness":"pi","provider":"local","model":"unlisted"}`); err == nil {
		t.Fatal("saved a model that is not in the list")
	}
	if _, err := d.settings.preferences(json.RawMessage(`{"harness":"pi","provider":"local","model":"c"}`)); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" || len(f.Pages) != 0 || f.Model != "pi/local/c" {
		t.Fatalf("a change from Ryoni kept the answer: surface %s pages %d model %q", f.Surface, len(f.Pages), f.Model)
	}
}

func TestOniHelperRegionOpensComposerAtTheCut(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	// A selection elsewhere must not be quoted: the cut is the subject.
	h.readContext = func() (oniContext, error) { return oniContext{Text: "quoted", Source: "selection"}, nil }
	h.readText = func(bool) (string, error) { return "copied", nil }
	if _, err := oniHelperCall(t, d, "region", `{"output":"DP-2","x":100,"y":200,"w":300,"h":120}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	want := oniHelperAnchor{Output: "DP-2", X: 250, Y: 320, Rect: &oniHelperRect{X: 100, Y: 200, W: 300, H: 120}, Kind: "selection"}
	if f.Surface != "composer" || !f.Keyboard || f.Seq != 1 || f.Selection.Text != "" || f.Selection.App != "org.example.Editor" ||
		f.Anchor.Output != want.Output || f.Anchor.X != want.X || f.Anchor.Y != want.Y || f.Anchor.Kind != want.Kind ||
		f.Anchor.Rect == nil || *f.Anchor.Rect != *want.Rect || f.Copied != "copied" {
		t.Fatalf("region frame: %+v", f)
	}
}

func TestOniHelperRegionRefusesBadGeometry(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	for _, args := range []string{
		`{"output":"","x":0,"y":0,"w":10,"h":10}`,
		`{"output":"DP-1","x":-1,"y":0,"w":10,"h":10}`,
		`{"output":"DP-1","x":0,"y":0,"w":0,"h":10}`,
		`{"output":"DP-1","x":0,"y":0,"w":10,"h":99999}`,
		`nope`,
	} {
		if _, err := oniHelperCall(t, d, "region", args); err == nil {
			t.Fatalf("accepted %s", args)
		}
	}
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" || f.Seq != 0 {
		t.Fatalf("a refused region opened something: %+v", f)
	}
}
